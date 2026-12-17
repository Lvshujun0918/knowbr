package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 内置只读工具的注册名。规则轨迹与 ReAct 共用这里的实现，新增事实只需注册一次。
const (
	ToolEvidence     = "evidence_check"
	ToolMetrics      = "metrics_compute"
	ToolProgress     = "progress_check"
	ToolHistory      = "history_lookup"
	ToolMemorySearch = "memory_search"
	ToolPermitted    = "permitted_actions"
)

// ruleToolOrder 是规则决策固定执行的工具顺序，保证工具轨迹稳定可核对。
var ruleToolOrder = []string{ToolEvidence, ToolMetrics, ToolHistory, ToolMemorySearch, ToolProgress}

type evidenceToolImpl struct{}

func (evidenceToolImpl) Spec() ToolSpec {
	return ToolSpec{
		Name: ToolEvidence, Purpose: "按当前任务类型核对必需证据是否齐全",
		Desc: "返回当前任务缺少的必需材料与材料完整性限制。", Permission: ActionPermissionRead,
	}
}

func (evidenceToolImpl) Run(env ToolEnv, _ json.RawMessage) (string, error) {
	return evidenceTool(env.Input, requiredMissingEvidence(env.Input.Diagnosis)).Result, nil
}

type metricsToolImpl struct{}

func (metricsToolImpl) Spec() ToolSpec {
	return ToolSpec{
		Name: ToolMetrics, Purpose: "由程序计算混淆矩阵指标（不经过任何模型）",
		Desc: "返回程序根据学生提交的混淆矩阵算出的指标摘要。", Permission: ActionPermissionRead,
	}
}

func (metricsToolImpl) Run(env ToolEnv, _ json.RawMessage) (string, error) {
	if env.Input.Metrics == nil {
		return "未提交混淆矩阵，本次不计算任何指标；智能体不会替学生假设类别分布。", nil
	}
	return metricsTool(env.Input.Metrics).Result, nil
}

type progressToolImpl struct{}

func (progressToolImpl) Spec() ToolSpec {
	return ToolSpec{
		Name: ToolProgress, Purpose: "检查提示与修正记录，判断是否仍在推进",
		Desc: "返回已提供提示等级、修正次数与连续无进展轮数。", Permission: ActionPermissionRead,
	}
}

func (progressToolImpl) Run(env ToolEnv, _ json.RawMessage) (string, error) {
	return progressTool(env.Input).Result, nil
}

type historyToolImpl struct{}

func (historyToolImpl) Spec() ToolSpec {
	return ToolSpec{
		Name: ToolHistory, Purpose: "读取本机历史记录，识别重复误区与已掌握内容",
		Desc: "返回本机历史记录中反复出现的典型误区与已体现掌握的知识点。", Permission: ActionPermissionRead,
	}
}

func (historyToolImpl) Run(env ToolEnv, _ json.RawMessage) (string, error) {
	mem := env.Memory
	if mem == nil {
		mem = BuildAgentMemory(env.Input.History)
	}
	return historyTool(mem).Result, nil
}

type memorySearchToolImpl struct{}

func (memorySearchToolImpl) Spec() ToolSpec {
	return ToolSpec{
		Name: ToolMemorySearch, Purpose: "按当前问题检索本机历史中相近的记录",
		Desc:       "按问题文本检索本机历史记录，返回最相近的若干条及相似度；可传 query 与 k（1-5 条，默认 3）。",
		Permission: ActionPermissionRead,
		Params: []ToolParam{
			{Name: "query", Desc: "检索文本，缺省使用当前诊断的主要问题与知识点", Type: "string"},
			{Name: "k", Desc: "返回条数，1-5，默认 3", Type: "integer"},
		},
	}
}

func (memorySearchToolImpl) Run(env ToolEnv, args json.RawMessage) (string, error) {
	var req struct {
		Query string `json:"query"`
		K     int    `json:"k"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &req); err != nil {
			return "", fmt.Errorf("参数不是有效 JSON：%w", err)
		}
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		query = diagnosisText(env.Input.Diagnosis)
	}
	if strings.TrimSpace(query) == "" {
		return "当前没有可用于检索的诊断文本，未检索历史记录。", nil
	}
	k := req.K
	if k <= 0 {
		k = 3
	}
	if k > 5 {
		k = 5
	}
	retriever := env.Retriever
	if retriever == nil {
		retriever = BigramRetriever{}
	}
	cases := retriever.Recall(context.Background(), query, env.Input.History, k)
	if len(cases) == 0 {
		return "没有检索到相似度达到阈值的历史记录。", nil
	}
	parts := make([]string, 0, len(cases))
	for _, c := range cases {
		parts = append(parts, fmt.Sprintf("《%s》（相似度 %.2f）：%s", c.Title, c.Similarity, c.MainIssue))
	}
	return fmt.Sprintf("检索到 %d 条相近历史记录：%s", len(cases), strings.Join(parts, "；")), nil
}

type permittedActionsToolImpl struct{}

func (permittedActionsToolImpl) Spec() ToolSpec {
	return ToolSpec{
		Name: ToolPermitted, Purpose: "返回当前状态允许的动作集合",
		Desc: "返回当前允许的动作代码与中文名称，最终决策必须从中选择一个。", Permission: ActionPermissionRead,
	}
}

func (permittedActionsToolImpl) Run(env ToolEnv, _ json.RawMessage) (string, error) {
	if len(env.Candidates) == 0 {
		return "当前状态没有可选择的动作", nil
	}
	parts := make([]string, 0, len(env.Candidates))
	for _, action := range env.Candidates {
		parts = append(parts, action+"（"+agentActionLabel(action)+"）")
	}
	return strings.Join(parts, "；"), nil
}

func init() {
	MustRegisterTool(evidenceToolImpl{})
	MustRegisterTool(metricsToolImpl{})
	MustRegisterTool(progressToolImpl{})
	MustRegisterTool(historyToolImpl{})
	MustRegisterTool(memorySearchToolImpl{})
	MustRegisterTool(permittedActionsToolImpl{})
}

// newToolEnv 构造一次决策内共享只读上下文的工具环境。
func newToolEnv(in AgentInput, candidates []string, memory *AgentMemory) ToolEnv {
	retriever := in.Retriever
	if retriever == nil {
		retriever = BigramRetriever{}
	}
	return ToolEnv{
		Input: in, Candidates: candidates, Memory: memory,
		Retriever: retriever, MaxResultRunes: defaultToolResultRunes,
	}
}

// executeToolCall 执行一个已注册工具，记录耗时并回调事件；规则轨迹与 ReAct 都走这里。
func executeToolCall(t AgentTool, env ToolEnv, args json.RawMessage, onEvent func(AgentEvent)) AgentToolCall {
	spec := t.Spec()
	if len(args) == 0 {
		args = nil
	}
	if onEvent != nil {
		onEvent(AgentEvent{
			Type: "tool_start", Name: spec.Name, Purpose: spec.Purpose, Permission: spec.Permission,
			Message: spec.Desc, Args: string(args),
		})
	}
	started := time.Now()
	result, err := t.Run(env, args)
	if err != nil {
		result = "工具执行失败：" + err.Error()
	}
	took := time.Since(started)
	if env.MaxResultRunes > 0 {
		result = truncate(result, env.MaxResultRunes)
	}
	call := AgentToolCall{
		Name: spec.Name, Purpose: spec.Purpose, Result: result,
		DurationMs: took.Milliseconds(),
	}
	if onEvent != nil {
		onEvent(AgentEvent{
			Type: "tool_end", Name: spec.Name, Purpose: spec.Purpose, Permission: spec.Permission,
			Result: result, DurationMs: took.Milliseconds(),
		})
	}
	return call
}

// runRuleTools 按固定顺序执行规则轨迹需要的工具，结果从注册表自动生成。
func runRuleTools(env ToolEnv) []AgentToolCall {
	out := make([]AgentToolCall, 0, len(ruleToolOrder))
	taskType := taskTypeOfInput(env.Input)
	for _, name := range ruleToolOrder {
		if !ToolsAllowedForTask(taskType, name) {
			continue
		}
		t, ok := ToolByName(name)
		if !ok {
			continue
		}
		out = append(out, executeToolCall(t, env, nil, nil))
	}
	return out
}

// toolsForPrompt 列出已注册工具名与说明，供 ReAct 系统提示动态生成。
func toolsForPrompt() string {
	specs := AllToolSpecs()
	lines := make([]string, 0, len(specs))
	for _, spec := range specs {
		lines = append(lines, fmt.Sprintf("- %s：%s", spec.Name, spec.Desc))
	}
	return strings.Join(lines, "\n")
}
