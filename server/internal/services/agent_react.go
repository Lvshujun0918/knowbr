package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
	einoTemplate "github.com/cloudwego/eino/utils/callbacks"

	"knowbr/server/internal/content"
)

// reactMaxSteps 限制 ReAct 循环步数：一次决策最多两轮工具调用加一次收尾。
const reactMaxSteps = 5

const (
	reactPromptID      = PromptDecisionReAct
	reactPromptVersion = PromptVersionV1
)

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
	Purpose    string `json:"purpose,omitempty"`
	Permission string `json:"permission,omitempty"`
	Result     string `json:"result,omitempty"`
	Args       string `json:"args,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Message    string `json:"message,omitempty"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// ReActOptions 是一次 ReAct 决策的可配置项：步数上限、工具结果预算与进度回调。
type ReActOptions struct {
	MaxSteps           int
	ToolResultMaxRunes int
	OnEvent            func(AgentEvent)
}

// DecideWithReAct 用 eino 的 ReAct 代理做一次工具调用式决策：
// 模型先调只读工具核对事实，再从规则引擎允许的动作集合里选一个并写理由。
// 最终动作仍要在 PermittedActions 之内，数字仍要能在材料或程序结果里找到。
func (c *LLMClient) DecideWithReAct(ctx context.Context, in AgentInput, base AgentStep) (AgentStep, error) {
	return c.DecideWithReActOptions(ctx, in, base, ReActOptions{})
}

// DecideWithReActWithProgress 与 DecideWithReAct 相同，额外把工具调用过程回调出去，
// 让接口层能边执行边推送；onEvent 为 nil 时行为与 DecideWithReAct 一致。
func (c *LLMClient) DecideWithReActWithProgress(ctx context.Context, in AgentInput, base AgentStep, onEvent func(AgentEvent)) (AgentStep, error) {
	return c.DecideWithReActOptions(ctx, in, base, ReActOptions{OnEvent: onEvent})
}

// DecideWithReActOptions 支持配置最大步数与工具预算，供引擎链与评测调用。
func (c *LLMClient) DecideWithReActOptions(ctx context.Context, in AgentInput, base AgentStep, opts ReActOptions) (AgentStep, error) {
	if !c.Available() {
		return base, errors.New("未配置大模型 API Key")
	}
	candidates := PermittedActions(in, base)
	if len(candidates) <= 1 {
		return base, errors.New("当前状态只有一种合规动作")
	}
	onEvent := opts.OnEvent
	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		maxSteps = reactMaxSteps
	}

	started := time.Now()
	tools, trace := reactToolsWithBudget(in, candidates, onEvent, opts.ToolResultMaxRunes)
	cm, err := c.newToolCallingModel(ctx, in.SessionID)
	if err != nil {
		return base, fmt.Errorf("创建工具调用模型失败：%w", err)
	}
	ag, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: cm,
		ToolsConfig:      compose.ToolsNodeConfig{Tools: tools},
		MaxStep:          maxSteps,
	})
	if err != nil {
		return base, fmt.Errorf("构建 ReAct 代理失败：%w", err)
	}

	systemPrompt, userPrompt, err := buildReactPrompt(in, candidates)
	if err != nil {
		return base, fmt.Errorf("渲染 ReAct 提示失败：%w", err)
	}
	if onEvent != nil {
		onEvent(AgentEvent{Type: "thinking", Message: "模型正在安排要核对的信息"})
	}
	generateOpts := make([]agent.AgentOption, 0, 1)
	if collector := UsageCollectorFromContext(ctx); collector != nil {
		handler := &einoTemplate.ModelCallbackHandler{
			OnEnd: func(_ context.Context, _ *callbacks.RunInfo, output *model.CallbackOutput) context.Context {
				if output == nil {
					return ctx
				}
				usage := usageFromModel(output.TokenUsage)
				if usage.TotalTokens == 0 && output.Message != nil && output.Message.ResponseMeta != nil {
					usage = usageFromEino(output.Message.ResponseMeta.Usage)
				}
				if usage.TotalTokens > 0 || usage.PromptTokens > 0 || usage.CompletionTokens > 0 {
					collector.Record(CallUsage{
						Capability: "agent.react", Model: c.cfg.Model,
						PromptID: PromptDecisionReAct, PromptVersion: PromptVersionV1, Usage: usage,
					})
				}
				return ctx
			},
		}
		generateOpts = append(generateOpts, agent.WithComposeOptions(compose.WithCallbacks(react.BuildAgentCallback(handler, nil))))
	}
	out, err := ag.Generate(ctx, []*schema.Message{
		schema.SystemMessage(systemPrompt),
		schema.UserMessage(userPrompt),
	}, generateOpts...)
	if err != nil {
		return base, fmt.Errorf("ReAct 代理执行失败：%w", err)
	}
	step, err := applyLLMDecisionText(out.Content, in, base, candidates, AgentEngineReAct, time.Since(started))
	if err != nil && llmRepairRetries > 0 && ctx.Err() == nil {
		// ReAct 最终 JSON 不合格时用一次轻量修复请求纠正，仍失败才交给上层引擎链。
		repairPrompt := buildCapabilityRepairPrompt(userPrompt, out.Content, err)
		if raw, chatErr := c.Chat(ctx, systemPrompt, repairPrompt, in.SessionID); chatErr == nil {
			if repaired, repairErr := applyLLMDecisionText(raw, in, base, candidates, AgentEngineReAct, time.Since(started)); repairErr == nil {
				step = repaired
				err = nil
			}
		}
	}
	if err != nil {
		return base, err
	}
	step.ModelTools = *trace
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
func reactToolsWithBudget(in AgentInput, candidates []string, onEvent func(AgentEvent), maxResultRunes int) ([]tool.BaseTool, *[]AgentToolCall) {
	trace := &[]AgentToolCall{}
	mem := BuildAgentMemory(in.History)
	attachSimilarCasesWithRetriever(mem, in.Diagnosis, in)
	env := newToolEnv(in, candidates, mem)
	if maxResultRunes > 0 {
		env.MaxResultRunes = maxResultRunes
	}
	registered := filterToolsByTask(taskTypeOfInput(in), AllTools())
	tools := make([]tool.BaseTool, 0, len(registered))
	for _, inner := range registered {
		tools = append(tools, &reactTool{inner: inner, env: env, trace: trace, onEvent: onEvent})
	}
	return tools, trace
}

// buildReactPrompt 从版本化提示模板生成 ReAct 的系统与用户提示。
func buildReactPrompt(in AgentInput, candidates []string) (system, user string, err error) {
	taskType := in.TaskType
	if taskType == "" {
		taskType = in.Diagnosis.TaskType
	}
	unresolved := unresolvedClaims(in.Diagnosis)
	points := make([]string, 0, len(unresolved))
	for _, c := range unresolved {
		points = append(points, c.KnowledgePoint)
	}
	vars := map[string]any{
		"Tools":      toolsForPrompt(),
		"TaskType":   content.TaskTypeLabel(taskType),
		"Status":     in.Status,
		"MainIssue":  in.Diagnosis.MainIssue,
		"Points":     strings.Join(points, "、"),
		"Candidates": strings.Join(candidates, "、"),
		"TaskNote":   taskPromptNote(taskType),
	}
	return renderPrompt(PromptDecisionReAct, PromptVersionV1, vars)
}
