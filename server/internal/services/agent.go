package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// 智能体动作：每一步只选择一个动作，并说明为什么。
const (
	AgentAskEvidence     = "ask_evidence"     // 先补齐必需证据，暂不给提示
	AgentGiveHint        = "give_hint"        // 按建议等级给出下一级提示
	AgentVerifyRevision  = "verify_revision"  // 等学生提交修正后的解释
	AgentAdvanceTransfer = "advance_transfer" // 进入迁移测试或完成作答
	AgentEscalate        = "escalate"         // 建议教师介入
	AgentComplete        = "complete"         // 流程已完成
)

// 决策链路标记。
const (
	AgentEngineRule       = "rule"
	AgentEngineSingleShot = "single-shot"
	AgentEngineReAct      = "eino-react"
)

// 决策来源标记。
const (
	AgentDecidedByRule = "rule"
	AgentDecidedByLLM  = "llm"
)

// PermittedActions 返回当前状态下允许的动作集合，规则引擎的选择排第一。
// 模型的自由只在这个集合内部：迁移题待作答、流程结束属于硬约束；
// 材料缺口只作为提示中的提醒，不再阻止给出不依赖缺失数据的引导。
func PermittedActions(in AgentInput, base AgentStep) []string {
	if action := requestedActionOf(in); action != "" {
		return []string{action}
	}
	if in.HasTransfer && !in.TransferAnswered {
		return []string{AgentAdvanceTransfer}
	}
	if base.Action == AgentAskEvidence || base.Action == AgentComplete {
		return []string{base.Action}
	}
	out := []string{base.Action}
	add := func(action string) {
		for _, x := range out {
			if x == action {
				return
			}
		}
		out = append(out, action)
	}
	unresolved := unresolvedClaims(in.Diagnosis)
	if len(unresolved) > 0 && len(in.Hints) < 3 {
		add(AgentGiveHint)
	}
	if len(in.Hints) > 0 {
		add(AgentVerifyRevision)
	}
	if len(unresolved) == 0 || len(in.Hints) >= 2 {
		add(AgentAdvanceTransfer)
	}
	if in.HintState.NoProgressRounds >= 1 {
		add(AgentEscalate)
	}
	taskType := taskTypeOfInput(in)
	filtered := make([]string, 0, len(out))
	for _, action := range out {
		if ActionsAllowedForTask(taskType, action) {
			filtered = append(filtered, action)
		}
	}
	if len(filtered) > 0 {
		return filtered
	}
	return out
}

// AgentToolCall 是一次真实执行的工具调用记录。
// Result 是工具的返回摘要，学生与教师可以据此核对“智能体的判断依据是什么”。
type AgentToolCall struct {
	Name       string `json:"name"`
	Purpose    string `json:"purpose"`
	Result     string `json:"result"`
	DurationMs int64  `json:"durationMs"`
}

// AgentPlanItem 是智能体维护的分步计划。
type AgentPlanItem struct {
	Step   string `json:"step"`
	Title  string `json:"title"`
	Status string `json:"status"` // done | current | pending
	Note   string `json:"note,omitempty"`
}

// AgentRepeatedIssue 是跨会话记忆发现的重复问题。
type AgentRepeatedIssue struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Count  int    `json:"count"`
	Advice string `json:"advice"`
}

// AgentSimilarCase 是历史里与本轮问题相近的一条记录，按文本相似度召回。
type AgentSimilarCase struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	MainIssue  string  `json:"mainIssue"`
	Similarity float64 `json:"similarity"`
}

// AgentMemory 是本机历史记录提供的长期记忆。
// 本项目没有账号体系，历史记录按“本机”归并，不能保证属于同一名学生，因此只在单机演示场景下作为参考。
type AgentMemory struct {
	LookedAt   int                  `json:"lookedAt"`
	Repeated   []AgentRepeatedIssue `json:"repeated"`
	Mastered   []string             `json:"mastered"`
	Milestones []string             `json:"milestones"`
	Similar    []AgentSimilarCase   `json:"similar,omitempty"`
	Note       string               `json:"note"`
}

// AgentStep 是智能体在当前状态下决定的下一步行动。
type AgentStep struct {
	Action           string          `json:"action"`
	ActionLabel      string          `json:"actionLabel"`
	Title            string          `json:"title"`
	Reason           string          `json:"reason"`
	Requires         []string        `json:"requires"`
	SuggestHintLevel int             `json:"suggestHintLevel"`
	Blocked          bool            `json:"blocked"`
	BlockedReason    string          `json:"blockedReason,omitempty"`
	CanAct           bool            `json:"canAct"`
	Plan             []AgentPlanItem `json:"plan"`
	Tools            []AgentToolCall `json:"tools"`
	Memory           *AgentMemory    `json:"memory,omitempty"`
	DecidedAt        string          `json:"decidedAt"`
	PolicyNote       string          `json:"policyNote"`
	// DecidedBy 标注这一步由谁定：rule 是确定性策略，llm 是模型在允许集合里选的。
	DecidedBy string `json:"decidedBy"`
	// ModelTools 是 ReAct 代理在本次决策里真实调用过的只读工具，供界面展示。
	ModelTools []AgentToolCall `json:"modelTools,omitempty"`
	// Engine 说明这一步由哪条链路产出：eino-react、single-shot 或 rule。
	Engine string `json:"engine,omitempty"`
	// DurationMs 是本次决策耗时，界面用来显示「用了多久」。
	DurationMs int64 `json:"durationMs,omitempty"`
	// TraceID 是本次运行的追踪编号，便于回放与日志排查。
	TraceID string `json:"traceId,omitempty"`
	// EngineLabel 是决策链路的中文名，由注册表提供，界面无需硬编码。
	EngineLabel string `json:"engineLabel,omitempty"`
}

// AgentPolicyNote 说明这一步的性质，避免把确定性策略说成自由推理。
const AgentPolicyNote = "本步骤由服务端的确定性策略引擎计算得出：它先运行下方列出的工具，再依据材料完整性、提示与修正记录、以及本机历史记录选择动作；每一项依据都可以在工具轨迹与证据中核对，不是自由生成的判断。"

// AgentInput 是决策所需的全部状态。
type AgentInput struct {
	SessionID         string
	Retriever         MemoryRetriever
	Status            string
	TaskType          string
	Diagnosis         Diagnosis
	Metrics           *MatrixMetrics
	Hints             []models.Hint
	Revisions         []models.Revision
	HintState         models.HintState
	HasTransfer       bool
	TransferAnswered  bool
	TransferCompleted bool
	History           []models.Session
	// RequestedAction 是学生通过界面显式请求的动作（如点击提示、进入迁移测试）。
	// 非空时对话动作层只执行该动作；证据阻塞等硬约束仍优先于请求。
	RequestedAction string
}

// DecideNextAction 依据当前状态选择下一步动作，并给出可核查的工具轨迹与分步计划。
func DecideNextAction(in AgentInput) AgentStep {
	taskType := in.TaskType
	if taskType == "" {
		taskType = in.Diagnosis.TaskType
	}

	missingRequired := requiredMissingEvidence(in.Diagnosis)
	memory := BuildAgentMemory(in.History)
	attachSimilarCasesWithRetriever(memory, in.Diagnosis, in)
	tools := runRuleTools(newToolEnv(in, nil, memory))

	unresolved := unresolvedClaims(in.Diagnosis)
	repeated := repeatedIssueFor(memory, in.Diagnosis.PrimaryArchetype)

	step := AgentStep{
		Requires:   []string{},
		Plan:       buildAgentPlan(in),
		Tools:      tools,
		Memory:     memory,
		DecidedAt:  nowISO(),
		PolicyNote: AgentPolicyNote,
	}

	switch {
	case in.TransferCompleted || in.Status == models.StatusCompleted:
		step.Action = AgentComplete
		step.Reason = "迁移题已作答并完成本次学习，本轮闭环结束；后续可对比历史记录中的共性问题。"

	case in.HasTransfer && !in.TransferAnswered:
		step.Action = AgentAdvanceTransfer
		step.Reason = "迁移题已经生成，但还没有你的作答。系统不会在你作答前给出参考答案与评分。"

	case in.Status == models.StatusTransfer && !in.HasTransfer:
		step.Action = AgentAdvanceTransfer
		step.Reason = "当前已进入迁移测试阶段，需要生成一道与本次任务类型一致的新情境题。"

	case in.HintState.NoProgressRounds >= 2:
		step.Action = AgentEscalate
		step.Reason = fmt.Sprintf("修正记录工具显示连续 %d 轮没有新增可核查的证据点，规则模式的提示已难以继续推进。", in.HintState.NoProgressRounds)

	case len(unresolved) > 0 && len(in.Hints) < 3:
		level := in.HintState.NextLevel
		if level < 1 {
			level = 1
		}
		if level > 3 {
			level = 3
		}
		if len(missingRequired) > 0 {
			// 材料缺口是提醒，不是阻塞：提示只给不依赖缺失数据的引导方向。
			step.Requires = missingRequired
		}
		if repeated != nil {
			// 记忆介入：同一误区此前出现过时，从最基础的观察方向重新开始，不再重复概念解释。
			level = 1
			step.Reason = fmt.Sprintf("历史记忆显示该误区此前出现过 %d 次（%s）；本轮不再重复概念解释，改为从一级提示引导你直接对照证据。", repeated.Count, repeated.Label)
		} else if len(in.Hints) == 0 {
			step.Reason = fmt.Sprintf("诊断识别出尚未解决的知识点「%s」，且你还没有使用过提示；先给一级观察方向，由你自己完成关键判断。", unresolved[0].KnowledgePoint)
		} else {
			step.Reason = fmt.Sprintf("你已使用过 %d 级提示且尚未解决「%s」，按逐级加深的约定给出下一级提示。",
				len(in.Hints), unresolved[0].KnowledgePoint)
		}
		if len(missingRequired) > 0 {
			step.Reason = fmt.Sprintf("%s 材料完整性工具提示还缺少 %s，本轮提示不引用这些缺失的数值，所需材料可以继续补充。",
				step.Reason, strings.Join(missingRequired, "、"))
		}
		step.Action = AgentGiveHint
		step.SuggestHintLevel = level
		step.CanAct = true

	case len(in.Revisions) == 0:
		step.Action = AgentVerifyRevision
		step.Reason = "还没有你的修正解释，系统无法判断提示是否起效；请先用你自己的话重新解释一次。"

	default:
		step.Action = AgentAdvanceTransfer
		step.Reason = "最近一次修正已经提交，且没有未解决的知识点留在辅导环节；用新情境题检验迁移。"
	}

	if step.Reason == "" {
		step.Action = AgentVerifyRevision
		step.Reason = "当前证据状态下没有可执行的推进动作，等待学生继续提交内容。"
	}
	step = applyRequestedAction(in, step)
	step.ActionLabel = agentActionLabel(step.Action)
	step.Title = agentActionTitle(step.Action)
	step.DecidedBy = AgentDecidedByRule
	step.Engine = AgentEngineRule
	step.EngineLabel = EngineLabel(step.Engine)
	step.CanAct = actionAutoCanAct(step.Action)
	return step
}

// applyRequestedAction 把学生显式点击的动作并入规则决策：材料缺口不再阻塞提示，
// 其余约束（迁移题作答状态、提示是否用完）仍优先；动作标签、提示等级与可执行标记由规则引擎计算。
func applyRequestedAction(in AgentInput, step AgentStep) AgentStep {
	req := requestedActionOf(in)
	if req == "" {
		return step
	}
	switch req {
	case AgentGiveHint:
		// 学生明确点击提示时，材料缺口不再阻塞：缺少必需材料只是提醒，
		// 提示本身只给不依赖缺失数值的观察方向或概念解释。
		level := nextHintLevelForState(in)
		if level == 0 {
			return step
		}
		missing := requiredMissingEvidence(in.Diagnosis)
		step.Action = AgentGiveHint
		step.SuggestHintLevel = level
		step.Blocked = false
		step.BlockedReason = ""
		if len(missing) > 0 {
			step.Requires = missing
			step.Reason = fmt.Sprintf("学生主动请求提示；当前材料还缺少 %s，本轮先给第 %d 级引导，不引用缺失的数值，所需材料仍可继续补充。", strings.Join(missing, "、"), level)
		} else {
			step.Requires = []string{}
			step.Reason = "学生主动请求提示；规则引擎按已经用过的提示与尚未解决的知识点，给出下一级引导方向。"
		}
	case AgentAdvanceTransfer:
		step.Action = AgentAdvanceTransfer
		step.SuggestHintLevel = 0
		step.Blocked = false
		step.BlockedReason = ""
		step.Requires = []string{}
		step.Reason = "学生主动请求进入迁移测试；规则引擎按当前任务类型与已解决的知识点生成新情境题。"
	case AgentComplete:
		step.Action = AgentComplete
		step.SuggestHintLevel = 0
		step.Blocked = false
		step.BlockedReason = ""
		step.Requires = []string{}
		step.Reason = "学生请求完成本次学习；迁移题已经作答，规则引擎收束学习闭环并生成学习反馈。"
	default:
		return step
	}
	step.ActionLabel = agentActionLabel(step.Action)
	step.Title = agentActionTitle(step.Action)
	step.CanAct = actionAutoCanAct(step.Action)
	return step
}

// requestedActionOf 返回可被学生显式请求的动作；其他值忽略，避免绕过状态约束。
func requestedActionOf(in AgentInput) string {
	action := strings.TrimSpace(in.RequestedAction)
	switch action {
	case AgentGiveHint, AgentAdvanceTransfer, AgentComplete:
		return action
	}
	return ""
}

// nextHintLevelForState 返回当前状态下第一个尚未使用的提示等级；全部用完返回 0。
func nextHintLevelForState(in AgentInput) int {
	used := map[int]bool{}
	for _, h := range in.Hints {
		used[h.Level] = true
	}
	if lvl := in.HintState.NextLevel; lvl >= 1 && lvl <= 3 && !used[lvl] {
		return lvl
	}
	for i := 1; i <= 3; i++ {
		if !used[i] {
			return i
		}
	}
	return 0
}

// requiredMissingEvidence 返回当前任务中必需但尚未提供的材料名称。
func requiredMissingEvidence(diag Diagnosis) []string {
	out := []string{}
	for _, need := range diag.EvidenceNeeds {
		if need.Required && !need.Present {
			out = append(out, need.Name)
		}
	}
	return out
}

func unresolvedClaims(diag Diagnosis) []Claim {
	out := []Claim{}
	for _, c := range diag.Claims {
		switch c.Status {
		case ClaimError, ClaimPartial, ClaimInsufficient:
			out = append(out, c)
		}
	}
	return out
}

func evidenceTool(in AgentInput, missing []string) AgentToolCall {
	present, required := 0, 0
	for _, need := range in.Diagnosis.EvidenceNeeds {
		if need.Required {
			required++
			if need.Present {
				present++
			}
		}
	}
	result := fmt.Sprintf("必需材料 %d/%d 项已提供；", present, required)
	if len(missing) == 0 {
		result += "没有缺失的必需材料，可以据此判定下一步。"
	} else {
		result += "缺失：" + strings.Join(missing, "、") + "。"
	}
	if len(in.Diagnosis.Completeness.Limitations) > 0 {
		result += "限制：" + strings.Join(firstN(in.Diagnosis.Completeness.Limitations, 2), "；") + "。"
	}
	return AgentToolCall{
		Name:    "evidence_check",
		Purpose: "按当前任务类型核对必需证据是否齐全",
		Result:  result,
	}
}

func metricsTool(m *MatrixMetrics) AgentToolCall {
	result := fmt.Sprintf("总样本 %.0f，正确 %.0f，准确率 %.1f%%，宏平均 F1 %.3f，加权平均 F1 %.3f。",
		m.Total, m.Correct, m.Accuracy*100, m.MacroF1, m.WeightedF1)
	if len(m.ZeroRecallClass) > 0 {
		result += fmt.Sprintf("召回率为 0 的类别：%s。", strings.Join(m.ZeroRecallClass, "、"))
	}
	if m.Imbalanced {
		result += fmt.Sprintf("类别不平衡（最大类占比 %.0f%%，不平衡比 %.1f）。", m.MaxClassRatio*100, m.ImbalanceRatio)
	}
	return AgentToolCall{
		Name:    "metrics_compute",
		Purpose: "由程序计算混淆矩阵指标（不经过任何模型）",
		Result:  result,
	}
}

func progressTool(in AgentInput) AgentToolCall {
	improved, none := 0, 0
	for _, r := range in.Revisions {
		switch r.Progress {
		case "improved":
			improved++
		case "none":
			none++
		}
	}
	result := fmt.Sprintf("已提供提示 %d 条（等级 %v）；学生修正 %d 次，其中明确推进 %d 次、无进展 %d 次；连续无进展 %d 轮。",
		len(in.Hints), in.HintState.UsedLevels, len(in.Revisions), improved, none, in.HintState.NoProgressRounds)
	return AgentToolCall{
		Name:    "progress_check",
		Purpose: "检查提示与修正记录，判断是否仍在推进",
		Result:  result,
	}
}

func historyTool(m *AgentMemory) AgentToolCall {
	result := fmt.Sprintf("读取本机历史记录 %d 条；发现重复出现的典型误区 %d 类，学生已体现掌握的知识点 %d 个。",
		m.LookedAt, len(m.Repeated), len(m.Mastered))
	if len(m.Repeated) > 0 {
		parts := make([]string, 0, len(m.Repeated))
		for _, r := range firstRepeated(m.Repeated, 3) {
			parts = append(parts, fmt.Sprintf("%s（%d 次）", r.Label, r.Count))
		}
		result += "重复误区：" + strings.Join(parts, "、") + "。"
	}
	return AgentToolCall{
		Name:    "history_lookup",
		Purpose: "读取本机历史记录，识别重复误区与已掌握内容",
		Result:  result,
	}
}

func firstRepeated(list []AgentRepeatedIssue, n int) []AgentRepeatedIssue {
	if len(list) <= n {
		return list
	}
	return list[:n]
}

func repeatedIssueFor(m *AgentMemory, archetype string) *AgentRepeatedIssue {
	if m == nil || archetype == "" {
		return nil
	}
	for i := range m.Repeated {
		if m.Repeated[i].Code == archetype {
			return &m.Repeated[i]
		}
	}
	return nil
}

// buildAgentPlan 把流程映射为分步计划，并标注每一步的状态。
func buildAgentPlan(in AgentInput) []AgentPlanItem {
	status := in.Status
	hasDiagnosis := in.Diagnosis.MainIssue != ""
	hintDone := len(in.Hints) > 0
	revisionDone := len(in.Revisions) > 0

	items := []AgentPlanItem{
		{Step: "submit", Title: "提交实验材料", Status: "done"},
		{Step: "diagnosis", Title: "诊断问题类型与证据缺口", Status: "done"},
		{Step: "tutoring", Title: "分层辅导与修正验证", Status: "pending"},
		{Step: "transfer", Title: "迁移测试", Status: "pending"},
		{Step: "report", Title: "学习反馈", Status: "pending"},
	}
	if !hasDiagnosis {
		items[1].Status = "current"
		items[1].Note = "诊断尚未生成"
		return items
	}
	switch status {
	case models.StatusDiagnosed:
		items[2].Status = "current"
		items[2].Note = "尚未使用提示或提交修正"
	case models.StatusTutoring:
		items[2].Status = "done"
		items[3].Status = "current"
		if hintDone {
			items[2].Note = fmt.Sprintf("已提供 %d 条提示", len(in.Hints))
		}
		if revisionDone {
			items[2].Note += fmt.Sprintf("，修正 %d 次", len(in.Revisions))
		}
	case models.StatusTransfer:
		items[2].Status = "done"
		items[3].Status = "current"
		if in.TransferAnswered {
			items[3].Note = "已作答，待完成本次学习"
		} else {
			items[3].Note = "已生成题目，待作答"
		}
	case models.StatusCompleted:
		items[2].Status = "done"
		items[3].Status = "done"
		items[4].Status = "done"
	}
	return items
}

// BuildAgentMemory 从本机历史记录中提取长期记忆：重复出现的误区与已体现掌握的知识点。
func BuildAgentMemory(history []models.Session) *AgentMemory {
	mem := &AgentMemory{
		LookedAt:   len(history),
		Repeated:   []AgentRepeatedIssue{},
		Mastered:   []string{},
		Milestones: []string{},
		Note:       "记忆来自本机保存的历史学习记录；本项目不收集姓名与学号，无法确认这些记录是否属于同一名学生，因此记忆只在单机演示场景下作为参考。",
	}
	counts := map[string]int{}
	for _, sess := range history {
		diag, ok := decodeHistoryDiagnosis(sess.DiagnosisJSON)
		if !ok {
			continue
		}
		if code := sess.PrimaryArchetype; code != "" && code != "NONE" {
			counts[code]++
		}
		for _, k := range diag.Knowledge {
			if k.Status == ClaimMastered {
				mem.Mastered = append(mem.Mastered, k.Name)
			}
		}
		if len(mem.Milestones) < 3 && sess.TransferScore >= 0 {
			mem.Milestones = append(mem.Milestones, fmt.Sprintf("《%s》迁移题 %d/%d 分", sess.ExperimentTitle, sess.TransferScore, transferMaxScore(sess)))
		}
	}
	mem.Mastered = dedupe(mem.Mastered)
	codes := make([]string, 0, len(counts))
	for code := range counts {
		codes = append(codes, code)
	}
	sortStrings(codes)
	for _, code := range codes {
		a, ok := archetypeByCode(code)
		label := code
		if ok {
			label = a.Name
		}
		mem.Repeated = append(mem.Repeated, AgentRepeatedIssue{
			Code:   code,
			Label:  label,
			Count:  counts[code],
			Advice: fmt.Sprintf("这一误区在本机历史记录中共出现 %d 次；本轮从最基础的观察方向重新引导，并优先在迁移题中考查同一知识点。", counts[code]),
		})
	}
	return mem
}

func transferMaxScore(sess models.Session) int {
	t, ok := decodeHistoryTransfer(sess.TransferJSON)
	if !ok || t.MaxScore == 0 {
		if item, found := content.ResolveTransferItem(t.ItemID); found {
			return item.MaxScore
		}
		return 6
	}
	return t.MaxScore
}

func decodeHistoryDiagnosis(raw string) (Diagnosis, bool) {
	if strings.TrimSpace(raw) == "" {
		return Diagnosis{}, false
	}
	var d Diagnosis
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return Diagnosis{}, false
	}
	return d, true
}

func decodeHistoryTransfer(raw string) (TransferState, bool) {
	if strings.TrimSpace(raw) == "" {
		return TransferState{}, false
	}
	var t TransferState
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return TransferState{}, false
	}
	return t, true
}

func sortStrings(list []string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j] < list[j-1]; j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// agentReasonMaxRunes 限制决策理由长度：理由要能一眼读完。
const agentReasonMaxRunes = 220

type decisionOutput struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

// normalizeAgentAction 把动作代码、中文标签或带连字符的变体归一为注册表里的动作代码。
func normalizeAgentAction(raw string) string {
	val := strings.TrimSpace(raw)
	low := strings.ToLower(val)
	low = strings.NewReplacer("-", "_", " ", "_").Replace(low)
	switch low {
	case AgentAskEvidence, AgentGiveHint, AgentVerifyRevision, AgentAdvanceTransfer, AgentEscalate, AgentComplete:
		return low
	}
	for _, spec := range AllActionSpecs() {
		if strings.EqualFold(val, spec.Code) || strings.EqualFold(val, spec.Label) || strings.EqualFold(val, spec.Title) {
			return spec.Code
		}
	}
	switch {
	case strings.Contains(val, "提示") || strings.Contains(low, "hint"):
		return AgentGiveHint
	case strings.Contains(val, "修正") || strings.Contains(low, "revision") || strings.Contains(low, "verify"):
		return AgentVerifyRevision
	case strings.Contains(val, "迁移") || strings.Contains(low, "transfer"):
		return AgentAdvanceTransfer
	case strings.Contains(val, "教师") || strings.Contains(low, "escalate"):
		return AgentEscalate
	case strings.Contains(val, "完成") || strings.Contains(low, "complete"):
		return AgentComplete
	case strings.Contains(val, "证据") || strings.Contains(low, "evidence"):
		return AgentAskEvidence
	}
	return val
}

func parseDecisionOutput(raw string) (decisionOutput, error) {
	var parsed decisionOutput
	if err := unmarshalJSONBlock(raw, &parsed); err != nil {
		return decisionOutput{}, fmt.Errorf("决策不是有效 JSON：%w", err)
	}
	return decisionOutput{
		Action: normalizeAgentAction(parsed.Action),
		Reason: strings.TrimSpace(parsed.Reason),
	}, nil
}

// validateDecisionOutput 是单轮与 ReAct 共用的决策校验：动作必须在允许集合内，数字须有据。
// 理由缺失属于格式性偏差，由 decisionStepFromOutput 沿用规则基线理由，不触发回退。
func validateDecisionOutput(in AgentInput, candidates []string, out decisionOutput) error {
	allowed := false
	for _, candidate := range candidates {
		if candidate == out.Action {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("模型选择了不在允许集合里的动作「%s」", out.Action)
	}
	if strings.TrimSpace(out.Reason) != "" {
		if bad, _ := ungroundedNumber(out.Reason, agentAllowedNumbers(in)); bad != "" {
			return fmt.Errorf("决策理由引入了未提供的数值「%s」", bad)
		}
	}
	return nil
}

func decisionStepFromOutput(out decisionOutput, in AgentInput, base AgentStep, engine string, duration time.Duration) AgentStep {
	reason := strings.TrimSpace(out.Reason)
	if reason == "" {
		reason = strings.TrimSpace(base.Reason)
	}
	if reason == "" {
		reason = "模型在允许的动作集合内选择了当前步骤。"
	}
	if utf8.RuneCountInString(reason) > agentReasonMaxRunes {
		reason = truncate(reason, agentReasonMaxRunes-1)
	}
	step := base
	step.Action = out.Action
	step.ActionLabel = agentActionLabel(out.Action)
	step.Title = agentActionTitle(out.Action)
	step.Reason = reason
	step.DecidedBy = AgentDecidedByLLM
	step.Engine = engine
	step.DurationMs = duration.Milliseconds()
	if out.Action == AgentGiveHint {
		step.SuggestHintLevel = nextHintLevel(in, base)
	} else {
		step.SuggestHintLevel = 0
	}
	step.CanAct = actionAutoCanAct(out.Action)
	return step
}

type singleShotCapIn struct {
	In         AgentInput
	Candidates []string
}

var singleShotCapability = CapabilitySpec[singleShotCapIn, decisionOutput]{
	Name: "agent.single_shot", PromptID: PromptDecisionSingleShot, PromptVersion: PromptVersionV1,
	SessionID: func(in singleShotCapIn) string { return in.In.SessionID },
	BuildVars: func(in singleShotCapIn) map[string]any {
		return map[string]any{
			"Facts":    buildSingleShotFacts(in.In, in.Candidates),
			"MaxRunes": agentReasonMaxRunes,
			"TaskNote": taskPromptNote(taskTypeOfInput(in.In)),
		}
	},
	Parse: parseDecisionOutput,
	Validate: func(in singleShotCapIn, out decisionOutput) error {
		return validateDecisionOutput(in.In, in.Candidates, out)
	},
}

func buildSingleShotFacts(in AgentInput, candidates []string) string {
	taskType := in.TaskType
	if taskType == "" {
		taskType = in.Diagnosis.TaskType
	}
	lines := make([]string, 0, len(candidates))
	for _, action := range candidates {
		lines = append(lines, fmt.Sprintf("- %s：%s", action, agentActionLabel(action)))
	}
	unresolved := unresolvedClaims(in.Diagnosis)
	points := make([]string, 0, len(unresolved))
	for _, c := range unresolved {
		points = append(points, c.KnowledgePoint)
	}
	usedLevels := make([]string, 0, len(in.Hints))
	for _, h := range in.Hints {
		usedLevels = append(usedLevels, fmt.Sprintf("%d 级", h.Level))
	}

	facts := strings.Builder{}
	facts.WriteString("任务类型：" + content.TaskTypeLabel(taskType) + "\n")
	facts.WriteString("学习状态：" + in.Status + "\n")
	facts.WriteString("主要问题：" + in.Diagnosis.MainIssue + "\n")
	if len(points) > 0 {
		facts.WriteString("尚未解决的知识点：" + strings.Join(points, "、") + "\n")
	} else {
		facts.WriteString("尚未解决的知识点：无\n")
	}
	if len(usedLevels) > 0 {
		facts.WriteString("已经给过的提示：" + strings.Join(usedLevels, "、") + "\n")
	} else {
		facts.WriteString("已经给过的提示：无\n")
	}
	facts.WriteString(fmt.Sprintf("已提交修正解释：%d 次\n", len(in.Revisions)))
	facts.WriteString(fmt.Sprintf("连续无进展轮次：%d\n", in.HintState.NoProgressRounds))
	if missing := requiredMissingEvidence(in.Diagnosis); len(missing) > 0 {
		facts.WriteString("缺失的必需材料（提醒，不阻塞提示；不得编造这些材料里的数值或结论）：" + strings.Join(missing, "、") + "\n")
	}
	if in.HasTransfer {
		facts.WriteString(fmt.Sprintf("迁移题：已生成，作答=%t\n", in.TransferAnswered))
	} else {
		facts.WriteString("迁移题：未生成\n")
	}
	if repeated := repeatedIssueFor(BuildAgentMemory(in.History), in.Diagnosis.PrimaryArchetype); repeated != nil {
		facts.WriteString(fmt.Sprintf("历史记录里反复出现的误区：%s（%d 次）\n", repeated.Label, repeated.Count))
	}
	facts.WriteString("可选动作（只能从中选一个）：\n" + strings.Join(lines, "\n") + "\n")
	return facts.String()
}

// DecideWithLLM 让大模型在规则引擎允许的动作集合里选一步，并写清理由。
// 允许集合由 PermittedActions 决定，模型只能在集合内部选择，不能跳过证据与流程约束。
func (c *LLMClient) DecideWithLLM(ctx context.Context, in AgentInput, base AgentStep) (AgentStep, error) {
	started := time.Now()
	if !c.Available() {
		return base, errors.New("未配置大模型 API Key")
	}
	candidates := PermittedActions(in, base)
	if len(candidates) <= 1 {
		return base, errors.New("当前状态只有一种合规动作，保持规则决策")
	}
	out, err := ExecuteCapability(ctx, c, singleShotCapability, singleShotCapIn{In: in, Candidates: candidates})
	if err != nil {
		return base, err
	}
	return decisionStepFromOutput(out, in, base, AgentEngineSingleShot, time.Since(started)), nil
}

// nextHintLevel 按当前状态给出下一级提示等级；模型选 give_hint 时与规则引擎保持一致。
func nextHintLevel(in AgentInput, base AgentStep) int {
	level := in.HintState.NextLevel
	if base.Action == AgentGiveHint && base.SuggestHintLevel >= 1 && base.SuggestHintLevel <= 3 {
		level = base.SuggestHintLevel
	}
	if level < 1 {
		level = 1
	}
	if level > 3 {
		level = 3
	}
	return level
}

// applyLLMDecisionText 统一解析和校验单轮决策与 ReAct 决策的 JSON 输出。
// 两条模型链路共用同一套允许集合、理由长度与数字有据校验，避免规则漂移。
func applyLLMDecisionText(raw string, in AgentInput, base AgentStep, candidates []string, engine string, duration time.Duration) (AgentStep, error) {
	out, err := parseDecisionOutput(raw)
	if err != nil {
		return base, err
	}
	if err := validateDecisionOutput(in, candidates, out); err != nil {
		return base, err
	}
	return decisionStepFromOutput(out, in, base, engine, duration), nil
}

// ValidateDecision 校验一个决策步骤是否遵守硬约束：动作必须在允许集合内、理由非空、数字有据。
// 引擎、评测与扩展插件都复用这一份校验口径，避免各自实现漂移。
func ValidateDecision(in AgentInput, base AgentStep, step AgentStep) error {
	candidates := PermittedActions(in, base)
	allowed := false
	for _, candidate := range candidates {
		if candidate == step.Action {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("动作「%s」不在允许集合内", step.Action)
	}
	reason := strings.TrimSpace(step.Reason)
	if reason == "" {
		return errors.New("决策没有给出理由")
	}
	if bad, _ := ungroundedNumber(reason, agentAllowedNumbers(in)); bad != "" {
		return fmt.Errorf("决策理由引入了未提供的数值「%s」", bad)
	}
	return nil
}

// agentAllowedNumbers 汇总决策理由里允许出现的数字：诊断文本、学生回答、提示/修正记录与工具事实。
func agentAllowedNumbers(in AgentInput) map[string]bool {
	latest := ""
	if len(in.Revisions) > 0 {
		latest = in.Revisions[len(in.Revisions)-1].Content
	}
	allowed := allowedNumbers(in.Diagnosis, DiagnoseInput{Explanation: latest})
	texts := []string{buildSingleShotFacts(in, nil)}
	for _, h := range in.Hints {
		texts = append(texts, h.Content, h.Why)
	}
	for _, r := range in.Revisions {
		texts = append(texts, r.Content, r.Feedback)
		texts = append(texts, r.Points...)
		texts = append(texts, r.AddressedKeywords...)
		texts = append(texts, r.MissingKeywords...)
	}
	for _, s := range in.History {
		texts = append(texts, s.ExperimentTitle, s.MainIssue)
	}
	addTextNumberVariants(allowed, texts...)
	for _, n := range []int{len(in.Hints), len(in.Revisions), in.HintState.NoProgressRounds, len(in.History), len(in.Diagnosis.Claims)} {
		allowed[strconv.Itoa(n)] = true
	}
	if in.Metrics != nil {
		for _, v := range []float64{in.Metrics.Total, in.Metrics.Correct, in.Metrics.Accuracy, in.Metrics.MacroF1} {
			addNumberVariants(allowed, fmt.Sprintf("%g", v))
			allowed[fmt.Sprintf("%.0f", v)] = true
			allowed[fmt.Sprintf("%.3f", v)] = true
		}
	}
	return allowed
}
