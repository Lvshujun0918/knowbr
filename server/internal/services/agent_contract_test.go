package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

type fakeTool struct {
	spec ToolSpec
	out  string
}

func (f fakeTool) Spec() ToolSpec { return f.spec }
func (f fakeTool) Run(ToolEnv, json.RawMessage) (string, error) {
	return f.out, nil
}

// 动作与工具注册表拒绝重复注册，并保留内置动作/工具的元数据。
func TestRegistriesRejectDuplicatesAndExposeBuiltins(t *testing.T) {
	if err := RegisterAction(ActionSpec{
		Code: "test_duplicate_action", Label: "测试动作", Title: "测试动作标题",
	}); err != nil {
		t.Fatalf("首次注册应成功：%v", err)
	}
	if err := RegisterAction(ActionSpec{
		Code: "test_duplicate_action", Label: "重复动作", Title: "重复动作标题",
	}); err == nil {
		t.Fatal("重复注册动作应返回错误")
	}

	actions := AllActionSpecs()
	for _, want := range []string{
		AgentAskEvidence, AgentGiveHint, AgentVerifyRevision,
		AgentAdvanceTransfer, AgentEscalate, AgentComplete,
	} {
		if _, ok := ActionSpecByCode(want); !ok {
			t.Errorf("缺少内置动作 %s", want)
		}
	}
	if got := agentActionLabel(AgentGiveHint); got != "给出下一级提示" {
		t.Errorf("内置动作标签应来自注册表，实际 %q", got)
	}
	if len(actions) < 6 {
		t.Fatalf("动作注册表至少应包含 6 个内置动作，实际 %d", len(actions))
	}

	tool := fakeTool{
		spec: ToolSpec{Name: "test_duplicate_tool", Purpose: "测试用途", Desc: "测试工具描述"},
		out:  "ok",
	}
	if err := RegisterTool(tool); err != nil {
		t.Fatalf("首次注册工具应成功：%v", err)
	}
	if err := RegisterTool(tool); err == nil {
		t.Fatal("重复注册工具应返回错误")
	}
	for _, want := range []string{ToolEvidence, ToolMetrics, ToolProgress, ToolHistory, ToolPermitted} {
		if _, ok := ToolByName(want); !ok {
			t.Errorf("缺少内置工具 %s", want)
		}
	}
}

// 规则轨迹与 ReAct 读取同一份工具注册表，工具名称和结果一致。
func TestRuleToolsAndReactToolsShareRegistry(t *testing.T) {
	in := agentInputFromDemo(t)
	step := DecideNextAction(in)
	byName := map[string]AgentToolCall{}
	for _, call := range step.Tools {
		byName[call.Name] = call
	}
	for _, want := range []string{ToolEvidence, ToolMetrics, ToolHistory, ToolProgress} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("规则轨迹缺少注册工具 %s：%+v", want, step.Tools)
		}
		tool, _ := ToolByName(want)
		env := ToolEnv{Input: in, Memory: BuildAgentMemory(in.History)}
		got, err := tool.Run(env, nil)
		if err != nil {
			t.Fatalf("工具 %s 执行失败：%v", want, err)
		}
		if byName[want].Result != got {
			t.Errorf("工具 %s 的规则轨迹结果应与注册表一致\n got=%q\nwant=%q", want, byName[want].Result, got)
		}
	}

	candidates := PermittedActions(in, step)
	tool, ok := ToolByName(ToolPermitted)
	if !ok {
		t.Fatal("缺少 permitted_actions 工具")
	}
	got, err := tool.Run(ToolEnv{Input: in, Candidates: candidates}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, AgentGiveHint+"（"+agentActionLabel(AgentGiveHint)+"）") {
		t.Errorf("permitted_actions 应返回动作代码与中文名：%s", got)
	}
}

// 模型决策统一校验：动作必须在允许集合内，理由不能编造数字。
func TestApplyLLMDecisionTextValidatesUnifiedRules(t *testing.T) {
	in := agentFixture()
	base := DecideNextAction(in)
	candidates := PermittedActions(in, base)

	step, err := applyLLMDecisionText(
		`{"action":"verify_revision","reason":"学生还没有提交修正解释，请先用自己的话重述一次。"}`,
		in, base, candidates, AgentEngineSingleShot, 120*time.Millisecond,
	)
	if err != nil {
		t.Fatalf("合规决策应通过：%v", err)
	}
	if step.Engine != AgentEngineSingleShot || step.DecidedBy != AgentDecidedByLLM {
		t.Errorf("应标记来源与引擎：%+v", step)
	}
	if step.DurationMs != 120 {
		t.Errorf("应保留耗时，实际 %d", step.DurationMs)
	}

	if _, err := applyLLMDecisionText(`{"action":"complete","reason":"直接结束。"}`, in, base, candidates, AgentEngineSingleShot, time.Millisecond); err == nil {
		t.Fatal("不在允许集合里的动作应被拒绝")
	}
	if _, err := applyLLMDecisionText(`{"action":"verify_revision","reason":"准确率 97% 说明可以结束。"}`, in, base, candidates, AgentEngineSingleShot, time.Millisecond); err == nil {
		t.Fatal("理由引入未提供数值应被拒绝")
	}
	longReason := strings.Repeat("理由", 200)
	step, err = applyLLMDecisionText(`{"action":"verify_revision","reason":"`+longReason+`"}`, in, base, candidates, AgentEngineSingleShot, time.Millisecond)
	if err != nil {
		t.Fatalf("超长理由应截断而不是报错：%v", err)
	}
	if r := []rune(step.Reason); len(r) > agentReasonMaxRunes {
		t.Errorf("理由应被截断到 %d 字以内，实际 %d", agentReasonMaxRunes, len(r))
	}
}

type fakeEngine struct {
	name     string
	step     AgentStep
	err      error
	onDecide func(ctx context.Context)
}

func (f fakeEngine) Name() string { return f.name }
func (f fakeEngine) Decide(ctx context.Context, _ AgentInput, _ AgentStep, _ func(AgentEvent)) (AgentStep, error) {
	if f.onDecide != nil {
		f.onDecide(ctx)
	}
	if f.err != nil {
		return AgentStep{}, f.err
	}
	return f.step, nil
}

// 引擎链任一环失败就记录回退并尝试下一个，最终由规则引擎兜底。
func TestAgentRuntimeEngineChainFallbackAndUsage(t *testing.T) {
	llm := NewLLMClient(LLMConfig{Enabled: true, APIKey: "k", Model: "mock"})
	cfg := AgentConfig{EngineOrder: []string{"first", "second", "rule"}}
	engines := map[string]Engine{
		"first": fakeEngine{name: "first", err: errors.New("模拟失败")},
		"second": fakeEngine{name: "second", step: AgentStep{
			Action: AgentVerifyRevision, ActionLabel: "二次引擎选择", Title: "二次引擎结果", Reason: "ok",
		}, onDecide: func(ctx context.Context) {
			if c := UsageCollectorFromContext(ctx); c != nil {
				c.Record(CallUsage{Capability: "test", Usage: TokenUsage{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7}})
			}
		}},
	}
	runtime := NewAgentRuntimeWithEngines(llm, cfg, engines)
	in := agentFixture()
	base := DecideNextAction(in)
	var events []AgentEvent
	result := runtime.Decide(context.Background(), in, func(ev AgentEvent) {
		events = append(events, ev)
	})
	if result.Step.Engine != "second" {
		t.Fatalf("应使用第二个引擎的结果，实际 %s", result.Step.Engine)
	}
	if len(result.Fallbacks) != 1 || result.Fallbacks[0].From != "first" || result.Fallbacks[0].To != "second" {
		t.Errorf("应记录 first→second 回退：%+v", result.Fallbacks)
	}
	if result.Usage.TotalTokens != 7 {
		t.Errorf("应汇总引擎链内的 usage，实际 %+v", result.Usage)
	}
	foundFallback := false
	for _, ev := range events {
		if ev.Type == "fallback" && ev.Name == "first" {
			foundFallback = true
		}
	}
	if !foundFallback {
		t.Errorf("应向 SSE 回调发出 fallback 事件：%+v", events)
	}
	if result.Step.TraceID == "" || result.Step.TraceID != result.TraceID {
		t.Errorf("决策结果应带 traceId：%+v", result)
	}
	if result.Step.Action != AgentVerifyRevision || result.Step.ActionLabel == "" {
		t.Errorf("引擎返回的动作应保留：%+v", result.Step)
	}
	_ = base
}

// 所有模型引擎都失败或模型不可用时，规则引擎兜底且不伪造模型来源。
func TestAgentRuntimeFallsBackToRule(t *testing.T) {
	llm := NewLLMClient(LLMConfig{Enabled: true, APIKey: "k", Model: "mock"})
	cfg := AgentConfig{EngineOrder: []string{"first", "rule"}}
	engines := map[string]Engine{
		"first": fakeEngine{name: "first", err: errors.New("模型不可用")},
	}
	runtime := NewAgentRuntimeWithEngines(llm, cfg, engines)
	in := agentInputFromDemo(t)
	in.Status = models.StatusTutoring
	in.Hints = []models.Hint{{Level: 1}}
	in.HintState = models.HintState{NextLevel: 2, MaxLevel: 3, UsedLevels: []int{1}}
	in.Revisions = []models.Revision{{Content: "我觉得模型没问题。", Progress: "none"}}
	result := runtime.Decide(context.Background(), in, nil)
	if result.Step.Engine != AgentEngineRule || result.Step.DecidedBy != AgentDecidedByRule {
		t.Errorf("最终应回退到规则引擎：%+v", result.Step)
	}
	if result.Step.Action != AgentGiveHint {
		t.Errorf("规则兜底应保持原有动作：%s", result.Step.Action)
	}
	if len(result.Fallbacks) != 1 || result.Fallbacks[0].To != AgentEngineRule {
		t.Errorf("应记录回退到规则引擎：%+v", result.Fallbacks)
	}

	// 未配置模型时直接走规则，不产生回退噪声。
	off := NewAgentRuntime(NewLLMClient(LLMConfig{}), defaultConfig())
	ruleOnly := off.Decide(context.Background(), in, nil)
	if ruleOnly.Step.Engine != AgentEngineRule || len(ruleOnly.Fallbacks) != 0 {
		t.Errorf("未配置模型时应直接使用规则：%+v", ruleOnly)
	}
}

// 只有一种合规动作时直接走规则决策，不调用模型也不记录回退噪声。
func TestAgentRuntimeSingleCandidateSkipsModelWithoutFallback(t *testing.T) {
	llm := NewLLMClient(LLMConfig{Enabled: true, APIKey: "k", Model: "mock"})
	called := 0
	cfg := AgentConfig{EngineOrder: []string{"first", "rule"}}
	engines := map[string]Engine{
		"first": fakeEngine{name: "first", err: errors.New("不应被调用"), onDecide: func(context.Context) { called++ }},
	}
	runtime := NewAgentRuntimeWithEngines(llm, cfg, engines)
	result := runtime.Decide(context.Background(), agentInputFromDemo(t), nil)
	if called != 0 {
		t.Errorf("只有一种合规动作时不应调用模型引擎，实际调用 %d 次", called)
	}
	if result.Step.Engine != AgentEngineRule || len(result.Fallbacks) != 0 {
		t.Errorf("应直接使用规则且无回退：%+v", result)
	}
	if result.Step.Action != AgentGiveHint || result.Step.TraceID == "" {
		t.Errorf("规则决策应保留动作与 traceId：%+v", result.Step)
	}
}

// 学生显式请求动作时只执行该动作，并且不经模型选动作。
func TestAgentRequestedActionOverridesAndSkipsModel(t *testing.T) {
	in := agentInputFromDemo(t)
	in.RequestedAction = AgentAdvanceTransfer
	step := DecideNextAction(in)
	if step.Action != AgentAdvanceTransfer {
		t.Fatalf("显式请求应生效，实际 %s（%s）", step.Action, step.Reason)
	}
	if step.SuggestHintLevel != 0 {
		t.Errorf("进入迁移测试不应带提示等级：%d", step.SuggestHintLevel)
	}
	candidates := PermittedActions(in, step)
	if len(candidates) != 1 || candidates[0] != AgentAdvanceTransfer {
		t.Errorf("显式请求时允许集合应只有该动作：%v", candidates)
	}
	if err := ValidateDecision(in, step, step); err != nil {
		t.Errorf("显式请求的决策应通过校验：%v", err)
	}

	in = agentInputFromDemo(t)
	in.RequestedAction = AgentGiveHint
	step = DecideNextAction(in)
	if step.Action != AgentGiveHint || step.SuggestHintLevel != 1 {
		t.Errorf("显式请求提示应给出一级提示：%+v", step)
	}
}

// 三级提示全部给完后，规则决策不再给提示，改为等待修正解释。
func TestAgentDoesNotGiveHintAfterAllLevelsUsed(t *testing.T) {
	in := agentInputFromDemo(t)
	in.Status = models.StatusTutoring
	in.Hints = []models.Hint{{Level: 1}, {Level: 2}, {Level: 3}}
	in.HintState = models.HintState{NextLevel: 3, MaxLevel: 3, UsedLevels: []int{1, 2, 3}}
	step := DecideNextAction(in)
	if step.Action == AgentGiveHint {
		t.Fatalf("三级提示用完后不应继续给提示：%+v", step)
	}
	if step.Action != AgentVerifyRevision {
		t.Errorf("没有修正记录时应等待修正解释，实际 %s", step.Action)
	}
}

func defaultConfig() AgentConfig {
	return AgentConfig{MaxSteps: reactMaxSteps, ToolResultMaxRunes: defaultToolResultRunes, HistoryLimit: defaultHistoryLimit, RunHistoryLimit: defaultRunHistoryLimit}
}

// 环境变量配置能驱动引擎链、超时与预算，且 rule 始终固定在链尾。
func TestLoadAgentConfigFromEnv(t *testing.T) {
	t.Setenv("ZXQ_AGENT_ENGINES", "eino-react, single-shot")
	t.Setenv("ZXQ_AGENT_MAX_STEPS", "7")
	t.Setenv("ZXQ_AGENT_TOOL_RESULT_MAX_RUNES", "400")
	t.Setenv("ZXQ_AGENT_HISTORY_LIMIT", "25")
	t.Setenv("ZXQ_AGENT_REACT_TIMEOUT_SECONDS", "12")
	t.Setenv("ZXQ_AGENT_SINGLE_SHOT_TIMEOUT_SECONDS", "6")
	cfg := LoadAgentConfig().normalized()
	wantOrder := []string{AgentEngineReAct, AgentEngineSingleShot, AgentEngineRule}
	if strings.Join(cfg.EngineOrder, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("引擎链应为 %v，实际 %v", wantOrder, cfg.EngineOrder)
	}
	if cfg.MaxSteps != 7 || cfg.ToolResultMaxRunes != 400 || cfg.HistoryLimit != 25 {
		t.Errorf("预算配置未生效：%+v", cfg)
	}
	if cfg.timeoutFor(AgentEngineReAct) != 12*time.Second || cfg.timeoutFor(AgentEngineSingleShot) != 6*time.Second {
		t.Errorf("超时配置未生效：%+v", cfg.EngineTimeouts)
	}
	unknown := ValidateEngineOrder([]string{AgentEngineReAct, "not-registered"})
	if len(unknown) != 1 || unknown[0] != "not-registered" {
		t.Errorf("应识别未注册引擎：%v", unknown)
	}
}

// 历史与任务类型扩展不会破坏原有任务类型判断。
func TestBuiltinTaskTypeStillMatchesDemo(t *testing.T) {
	diag := Diagnose(demoInput(t))
	if diag.TaskType != content.TaskClassification {
		t.Fatalf("核心演示案例仍应判为分类任务，实际 %s", diag.TaskType)
	}
	if models.StatusDiagnosed == "" {
		t.Fatal("状态常量不应为空")
	}
}
