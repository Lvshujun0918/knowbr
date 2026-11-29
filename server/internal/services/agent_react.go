package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"

	"knowbr/server/internal/content"
)

// reactMaxSteps 限制 ReAct 循环步数：一次决策最多两轮工具调用加一次收尾。
const reactMaxSteps = 5

// reactTool 是只读工具：只把已经算好的事实返回给模型，不写库、不改状态。
type reactTool struct {
	info schema.ToolInfo
	run  func() string
}

func (t *reactTool) Info(context.Context) (*schema.ToolInfo, error) {
	info := t.info
	return &info, nil
}

func (t *reactTool) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	return t.run(), nil
}

// AgentEvent 是 ReAct 执行过程中的一条进度事件，供 SSE 推给前端。
type AgentEvent struct {
	Type       string `json:"type"`
	Name       string `json:"name,omitempty"`
	Result     string `json:"result,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Message    string `json:"message,omitempty"`
}

// DecideWithReAct 用 eino 的 ReAct 代理做一次工具调用式决策：
// 模型先调只读工具核对事实，再从规则引擎允许的动作集合里选一个并写理由。
// 最终动作仍要在 PermittedActions 之内，数字仍要能在材料或程序结果里找到。
func (c *LLMClient) DecideWithReAct(ctx context.Context, in AgentInput, base AgentStep) (AgentStep, error) {
	return c.DecideWithReActWithProgress(ctx, in, base, nil)
}

// DecideWithReActWithProgress 与 DecideWithReAct 相同，额外把工具调用过程回调出去，
// 让接口层能边执行边推送；onEvent 为 nil 时行为与 DecideWithReAct 一致。
func (c *LLMClient) DecideWithReActWithProgress(ctx context.Context, in AgentInput, base AgentStep, onEvent func(AgentEvent)) (AgentStep, error) {
	if !c.Available() {
		return base, errors.New("未配置大模型 API Key")
	}
	candidates := PermittedActions(in, base)
	if len(candidates) <= 1 {
		return base, errors.New("当前状态只有一种合规动作")
	}

	started := time.Now()
	tools, trace := reactTools(in, candidates, onEvent)
	cm, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL:   c.cfg.BaseURL,
		APIKey:    c.cfg.APIKey,
		Model:     c.cfg.Model,
		Timeout:   c.cfg.Timeout,
		MaxTokens: maxTokensPtr(c.cfg.MaxTokens),
	})
	if err != nil {
		return base, fmt.Errorf("创建工具调用模型失败：%w", err)
	}
	ag, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: cm,
		ToolsConfig:      compose.ToolsNodeConfig{Tools: tools},
		MaxStep:          reactMaxSteps,
	})
	if err != nil {
		return base, fmt.Errorf("构建 ReAct 代理失败：%w", err)
	}

	if onEvent != nil {
		onEvent(AgentEvent{Type: "thinking", Message: "模型正在安排要核对的信息"})
	}
	out, err := ag.Generate(ctx, []*schema.Message{
		schema.SystemMessage(reactSystemPrompt()),
		schema.UserMessage(reactUserPrompt(in, base, candidates)),
	})
	if err != nil {
		return base, fmt.Errorf("ReAct 代理执行失败：%w", err)
	}
	step, err := parseReActDecision(out.Content, in, base, candidates)
	if err != nil {
		return base, err
	}
	step.ModelTools = *trace
	step.Engine = AgentEngineReAct
	step.DurationMs = time.Since(started).Milliseconds()
	return step, nil
}

// maxTokensPtr 只在配置了上限时才传，0 表示交给服务端默认值。
func maxTokensPtr(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

// reactTools 构造只读工具，并把每次调用记录成可展示的工具轨迹。
// onEvent 非空时，工具的开始与结束也会实时回调出去。
func reactTools(in AgentInput, candidates []string, onEvent func(AgentEvent)) ([]tool.BaseTool, *[]AgentToolCall) {
	trace := &[]AgentToolCall{}
	record := func(name, purpose, result string, took time.Duration) string {
		*trace = append(*trace, AgentToolCall{Name: name, Purpose: purpose, Result: result, DurationMs: took.Milliseconds()})
		return result
	}
	noArgs := &schema.ToolInfo{Name: "", Desc: ""}

	newTool := func(name, desc string, run func() string) tool.BaseTool {
		info := *noArgs
		info.Name = name
		info.Desc = desc
		return &reactTool{info: info, run: func() string {
			if onEvent != nil {
				onEvent(AgentEvent{Type: "tool_start", Name: name, Message: desc})
			}
			t0 := time.Now()
			out := run()
			took := time.Since(t0)
			record(name, desc, out, took)
			if onEvent != nil {
				onEvent(AgentEvent{Type: "tool_end", Name: name, Result: out, DurationMs: took.Milliseconds()})
			}
			return out
		}}
	}

	missing := requiredMissingEvidence(in.Diagnosis)
	ev := "必需材料已齐备"
	if len(missing) > 0 {
		ev = "缺少：" + strings.Join(missing, "、")
	}
	metricsText := "未提交混淆矩阵，没有可计算的指标"
	if in.Metrics != nil {
		metricsText = fmt.Sprintf("总样本 %.0f，正确 %.0f，准确率 %.3f，宏平均 F1 %.3f",
			in.Metrics.Total, in.Metrics.Correct, in.Metrics.Accuracy, in.Metrics.MacroF1)
	}
	levels := make([]string, 0, len(in.Hints))
	for _, h := range in.Hints {
		levels = append(levels, fmt.Sprintf("%d 级", h.Level))
	}
	hintText := "还没有给过提示"
	if len(levels) > 0 {
		hintText = "已给过 " + strings.Join(levels, "、")
	}
	repeatText := "本机历史里没有反复出现的误区"
	if m := BuildAgentMemory(in.History); m != nil {
		if r := repeatedIssueFor(m, in.Diagnosis.PrimaryArchetype); r != nil {
			repeatText = fmt.Sprintf("%s（%d 次）", r.Label, r.Count)
		}
	}

	return []tool.BaseTool{
		newTool("evidence_status", "返回当前任务缺少的必需材料", func() string { return ev }),
		newTool("metrics_snapshot", "返回程序算出的指标摘要", func() string { return metricsText }),
		newTool("hint_progress", "返回已用提示等级与修正次数", func() string {
			return fmt.Sprintf("%s；修正 %d 次；连续无进展 %d 轮", hintText, len(in.Revisions), in.HintState.NoProgressRounds)
		}),
		newTool("permitted_actions", "返回允许的动作代码与中文名", func() string {
			parts := make([]string, 0, len(candidates))
			for _, a := range candidates {
				parts = append(parts, a+"（"+agentActionLabels[a]+"）")
			}
			return strings.Join(parts, "；")
		}),
		newTool("history_repeats", "返回本机历史中反复出现的误区", func() string { return repeatText }),
	}, trace
}

func reactSystemPrompt() string {
	return "你是教学流程的调度器。先用工具核对事实，再从 permitted_actions 返回的动作里选一个作为下一步。" +
		"不得跳过流程：证据不足要先补材料，迁移题未作答不能结束。" +
		"不得引入未提供的数字，不得编造工具之外的事实。" +
		"核对完成后只输出 JSON：{\"action\":\"动作代码\",\"reason\":\"一句理由\"}。"
}

func reactUserPrompt(in AgentInput, base AgentStep, candidates []string) string {
	taskType := in.TaskType
	if taskType == "" {
		taskType = in.Diagnosis.TaskType
	}
	unresolved := unresolvedClaims(in.Diagnosis)
	points := make([]string, 0, len(unresolved))
	for _, c := range unresolved {
		points = append(points, c.KnowledgePoint)
	}
	return fmt.Sprintf("任务类型：%s\n学习状态：%s\n主要问题：%s\n尚未解决的知识点：%s\n可选动作：%s\n请核对后给出决定。",
		content.TaskTypeLabel(taskType), in.Status, in.Diagnosis.MainIssue,
		strings.Join(points, "、"), strings.Join(candidates, "、"))
}

// parseReActDecision 校验模型输出：动作必须在允许集合里，理由不能编造数字。
func parseReActDecision(raw string, in AgentInput, base AgentStep, candidates []string) (AgentStep, error) {
	var parsed struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &parsed); err != nil {
		return base, fmt.Errorf("ReAct 决策不是有效 JSON：%w", err)
	}
	action := strings.TrimSpace(parsed.Action)
	allowed := false
	for _, c := range candidates {
		if c == action {
			allowed = true
			break
		}
	}
	if !allowed {
		return base, fmt.Errorf("ReAct 选择了不在允许集合里的动作「%s」", action)
	}
	reason := strings.TrimSpace(parsed.Reason)
	if reason == "" {
		return base, errors.New("ReAct 没有给出理由")
	}
	if bad, _ := ungroundedNumber(reason, agentAllowedNumbers(in)); bad != "" {
		return base, fmt.Errorf("ReAct 理由引入了未提供的数值「%s」", bad)
	}
	step := base
	step.Action = action
	step.ActionLabel = agentActionLabels[action]
	step.Title = agentActionTitles[action]
	step.Reason = reason
	step.DecidedBy = AgentDecidedByLLM
	if action == AgentGiveHint {
		level := in.HintState.NextLevel
		if level < 1 {
			level = 1
		}
		step.SuggestHintLevel = min(level, 3)
		step.CanAct = true
	} else {
		step.SuggestHintLevel = 0
	}
	return step, nil
}
