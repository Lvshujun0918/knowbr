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

// reactTool 把统一注册的只读工具适配成 eino 工具：只把事实返回给模型，不写库、不改状态。
type reactTool struct {
	inner   AgentTool
	env     ToolEnv
	trace   *[]AgentToolCall
	onEvent func(AgentEvent)
}

func (t *reactTool) Info(context.Context) (*schema.ToolInfo, error) {
	spec := t.inner.Spec()
	info := &schema.ToolInfo{Name: spec.Name, Desc: spec.Desc}
	if len(spec.Params) > 0 {
		params := make(map[string]*schema.ParameterInfo, len(spec.Params))
		for _, p := range spec.Params {
			typ := schema.String
			switch p.Type {
			case "integer":
				typ = schema.Integer
			case "number":
				typ = schema.Number
			case "boolean":
				typ = schema.Boolean
			}
			params[p.Name] = &schema.ParameterInfo{Type: typ, Desc: p.Desc, Required: p.Required}
		}
		info.ParamsOneOf = schema.NewParamsOneOfByParams(params)
	}
	return info, nil
}

func (t *reactTool) InvokableRun(_ context.Context, arguments string, _ ...tool.Option) (string, error) {
	var args json.RawMessage
	if s := strings.TrimSpace(arguments); s != "" && s != "null" {
		args = json.RawMessage(s)
	}
	call := executeToolCall(t.inner, t.env, args, t.onEvent)
	*t.trace = append(*t.trace, call)
	return call.Result, nil
}

// AgentEvent 是 ReAct 执行过程中的一条进度事件，供 SSE 推给前端。
type AgentEvent struct {
	Type       string `json:"type"`
	Name       string `json:"name,omitempty"`
	Result     string `json:"result,omitempty"`
	Args       string `json:"args,omitempty"`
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

// reactTools 从统一工具注册表构造 ReAct 工具，并把每次调用记录成可展示的工具轨迹。
// onEvent 非空时，工具的开始与结束也会实时回调出去。
func reactTools(in AgentInput, candidates []string, onEvent func(AgentEvent)) ([]tool.BaseTool, *[]AgentToolCall) {
	trace := &[]AgentToolCall{}
	mem := BuildAgentMemory(in.History)
	attachSimilarCases(mem, in.Diagnosis, in.History)
	env := newToolEnv(in, candidates, mem)
	registered := AllTools()
	tools := make([]tool.BaseTool, 0, len(registered))
	for _, inner := range registered {
		tools = append(tools, &reactTool{inner: inner, env: env, trace: trace, onEvent: onEvent})
	}
	return tools, trace
}

func reactSystemPrompt() string {
	return "你是教学流程的调度器。先用工具核对事实，再从 permitted_actions 返回的动作里选一个作为下一步。" +
		"不得跳过流程：证据不足要先补材料，迁移题未作答不能结束。" +
		"不得引入未提供的数字，不得编造工具之外的事实。\n" +
		"你可以调用的只读工具：\n" + toolsForPrompt() + "\n" +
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
	step.ActionLabel = agentActionLabel(action)
	step.Title = agentActionTitle(action)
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
