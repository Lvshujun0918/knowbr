package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// ErrHintLevelOutOfRange 表示请求的提示等级不在 1—3 之间。
var ErrHintLevelOutOfRange = errors.New("提示等级必须是 1、2 或 3")

// ErrUnknownArchetype 表示诊断结果没有可用的提示模板。
var ErrUnknownArchetype = errors.New("未找到对应的提示模板")

// HintRequest 描述一次提示生成请求。
// LatestClaims 是学生最新一次回答的主张分析结果，用于避免重复追问已经掌握的内容。
type HintRequest struct {
	Level              int
	Diagnosis          Diagnosis
	Metrics            *MatrixMetrics
	Existing           []models.Hint
	State              models.HintState
	RequestedByStudent bool
	TaskType           string
	LatestAnswer       string
	LatestClaims       []Claim
	LogTail            string
	// Evidence 是当前报告的证据卡，供模型基于原文锚点生成提示。
	Evidence *EvidenceCard
	// Report 是按诊断与学生回答从报告中检索出的相关原文片段（轻量 RAG），
	// 让提示可以落在学生自己的材料上，而不是因为缺少某些必需材料就拒绝给出。
	Report string
}

// BuildHint 生成指定等级的提示，并推进提示状态。
// 环境类问题（E0）不使用苏格拉底式提问，直接给出可执行的排查步骤。
// 每一级提示都会说明它针对哪个知识点、为什么这样选择，并与学生最新回答绑定。
func BuildHint(req HintRequest) (models.Hint, models.HintState, error) {
	if req.Level < 1 || req.Level > 3 {
		return models.Hint{}, req.State, ErrHintLevelOutOfRange
	}
	state := req.State
	if state.MaxLevel == 0 {
		state.MaxLevel = 3
	}
	// 同一等级已提供过则直接返回原提示，避免重复记录。
	for _, h := range req.Existing {
		if h.Level == req.Level {
			return h, state, nil
		}
	}
	if req.TaskType == "" {
		req.TaskType = req.Diagnosis.TaskType
	}

	body, socratic, matched := hintBodyFor(req)

	// 依据学生回答调整：已掌握的部分不再重复追问，只处理仍未解决的一点。
	// 有修正记录时以最新回答为准，否则回到诊断阶段的主张分析。
	lead, target, claimID, targetQuestion := latestAnswerContext(req)
	if lead != "" {
		body = lead + "\n" + body
	}
	// 没有命中内置规则时，一级提示直接抛出针对该知识点的问题，而不是通用引导。
	if !matched && req.Level == 1 && targetQuestion != "" {
		body = lead + "\n" + targetQuestion + "\n" + fallbackHint(req.Level, req.Metrics, req.TaskType)
	}
	if note := personalNote(req); note != "" {
		body = body + "\n" + note
	}
	if note := missingEvidenceNote(req.Level, req.Diagnosis); note != "" {
		body = body + "\n" + note
	}

	hint := NewHint(req.Level, body, req.Diagnosis.PrimaryArchetype, socratic, req.RequestedByStudent)
	hint.TargetKnowledge = target
	hint.AddressesClaim = claimID
	hint.Why = hintReason(req, target)
	state.UsedLevels = appendUniqueInt(state.UsedLevels, req.Level)
	state.NextLevel = min(req.Level+1, state.MaxLevel)
	return hint, state, nil
}

// latestAnswerContext 依据学生回答说明“已经解决了什么、本轮只处理什么”，
// 并返回本轮需要处理的知识点、对应主张与针对该知识点的追问。
func latestAnswerContext(req HintRequest) (lead, target, claimID, targetQuestion string) {
	claims := req.LatestClaims
	if len(claims) == 0 {
		claims = req.Diagnosis.Claims
	}
	if len(claims) == 0 {
		return "", "", "", ""
	}
	var mastered, unresolved []Claim
	for _, c := range claims {
		switch c.Status {
		case ClaimMastered:
			mastered = append(mastered, c)
		case ClaimError, ClaimPartial, ClaimInsufficient:
			unresolved = append(unresolved, c)
		}
	}
	if len(mastered) > 0 {
		names := make([]string, 0, len(mastered))
		for _, c := range mastered {
			names = append(names, c.KnowledgePoint)
		}
		lead = fmt.Sprintf("先确认：你已经解决了「%s」，这部分不再重复追问。", strings.Join(dedupe(names), "、"))
	}
	if len(unresolved) == 0 {
		if lead != "" {
			lead += " 当前学习目标已经达到，可以直接进入修正验证或迁移测试。"
		}
		return lead, "", "", ""
	}
	target = unresolved[0].KnowledgePoint
	if lead != "" {
		lead += fmt.Sprintf(" 本轮只处理剩下的一点：「%s」。", target)
	} else {
		lead = fmt.Sprintf("本轮只处理一点：「%s」。", target)
	}
	return lead, target, unresolved[0].ID, unresolved[0].NextQuestion
}

func hintReason(req HintRequest, target string) string {
	var parts []string
	switch req.Level {
	case 1:
		parts = append(parts, "一级提示用启发性问题定位你推理中的缺口")
	case 2:
		parts = append(parts, "二级提示解释你还没接上的概念联系")
	default:
		parts = append(parts, "三级提示给出与当前实验直接相关的局部示例")
	}
	if target != "" {
		parts = append(parts, "本轮针对的知识点："+target)
	}
	if len(req.LatestClaims) > 0 {
		parts = append(parts, "本提示依据你最新一次回答的内容生成")
	}
	if req.TaskType != "" {
		parts = append(parts, "任务类型："+content.TaskTypeLabel(req.TaskType))
	}
	return strings.Join(parts, "；") + "。"
}

// hintBodyFor 选择提示底稿：命中典型误区时用其分层模板，否则退回任务级引导。
// 模板提到混淆矩阵但材料里并没有矩阵时，改用不带矩阵前提的任务级引导，
// 避免提示要求学生观察一份不存在的矩阵。
func hintBodyFor(req HintRequest) (body string, socratic, matched bool) {
	archetype, ok := archetypeByCode(req.Diagnosis.PrimaryArchetype)
	switch {
	case ok && archetype.DirectTroubleshooting:
		return pickHint(archetype.Hints, req.Level), false, true
	case ok:
		body = pickHint(archetype.Hints, req.Level)
		if req.Metrics == nil && !req.Diagnosis.Completeness.HaveMatrix && strings.Contains(body, "混淆矩阵") {
			return fallbackHint(req.Level, req.Metrics, req.TaskType), true, true
		}
		return body, true, true
	default:
		return fallbackHint(req.Level, req.Metrics, req.TaskType), true, false
	}
}

func pickHint(h content.HintSet, level int) string {
	switch level {
	case 1:
		return h.Level1
	case 2:
		return h.Level2
	default:
		return h.Level3
	}
}

// fallbackHint 用于诊断结论为“证据不足”或未命中内置规则时的提示。
// 提示内容按当前任务类型生成，不会把其它任务的知识点搬进来。
func fallbackHint(level int, m *MatrixMetrics, taskType string) string {
	switch taskType {
	case content.TaskTraining:
		switch level {
		case 1:
			return "先从日志里挑出异常出现的那一轮：这一轮相比上一轮发生了什么变化？请分别写出三行：日志记录的事实、你的推断、日志里查不到的信息。"
		case 2:
			return "梯度裁剪限制单步更新的幅度上限，学习率决定每次更新的基准尺度：两者都可能抑制发散，但改变的不是同一件事。要判断是哪一个在起作用，需要单变量对照：固定其它设置，分别只调学习率、只加裁剪，再比较损失与梯度范数的曲线；同时确认损失与输入中是否出现非有限值。"
		default:
			return "局部示例（训练稳定性）：若某轮梯度范数从 18.9 涨到 95.3、下一轮损失变成 NaN，能确定的事实是“该轮出现了数值异常”，不能确定的是它由梯度爆炸、损失或数据中的非有限值、还是实现错误引起。最小验证：把学习率降为原来的十分之一再跑一次。若仍然出现 NaN，说明问题不只是学习率偏大；在训练循环里加一行断言检查数值是否为有限值，可以排除数据或实现问题。"
		}
	case content.TaskArchitecture:
		switch level {
		case 1:
			return "先把“谁更准”和“为什么更准”分开：你观察到的是两个模型在测试集上的差距，还是它们结构上的差异？请分别写出一句。"
		case 2:
			return "MLP 需要把图像展平成一维向量，相邻像素的空间关系不再被结构显式利用；CNN 通过局部连接与权重共享提取局部特征，参数随通道数增长。容量更大只说明拟合能力上限更高，是否真的更好要看训练集与测试集上的表现和参数量。"
		default:
			return "局部示例（结构比较）：若 CNN 用 3 万个参数达到 92%，而 MLP 用 61 万个参数只有 72%，那么“更复杂所以更准”无法解释这个结果。请用你实验里的参数量与准确率填入同样的对照，再说明结构差异在其中起什么作用。"
		}
	case content.TaskEvaluation:
		switch level {
		case 1:
			return "先把训练集、验证集与测试集分别用来做什么写清楚：你现在用来调参的是哪一份，用来报告最终结果的是哪一份？"
		case 2:
			return "评估协议要求训练集负责拟合模型，验证集或交叉验证负责调参与模型选择，测试集只在最后评估一次。若反复根据测试集结果调参，测试分数就会偏乐观；只做一次留出划分也无法判断稳定性，需要多次重复划分或 K 折交叉验证并报告均值与波动。"
		default:
			return "局部示例（评估协议）：某团队在测试集上比较了三种模型并挑最高分，测试集分数因此偏乐观。可改为：用 5 折交叉验证在训练数据上选择模型并调参，记录各折均值与标准差，最后用留出的测试集评估一次，同时与简单基线在同一口径下对照。"
		}
	case content.TaskOptimization:
		switch level {
		case 1:
			return "请把训练集和验证集的指标放在一起比较：两者差距有多大？这个差距更像是拟合不足还是过拟合？"
		case 2:
			return "训练集表现只说明模型对已见样本的拟合，泛化能力要看验证集或测试集。训练集很高、验证集明显更低通常是过拟合信号，需要检查模型容量、训练轮数、数据量与正则化设置；可以尝试权重衰减、Dropout、早停或数据增强，但每次只改变一个因素并在固定验证集上比较。"
		default:
			return "局部示例（泛化对照）：若训练集准确率 99%、验证集 73%，差距 27 个百分点说明存在过拟合。固定其它设置，只加入早停或只加入 L2 正则化，记录训练集与验证集指标前后变化，再决定是否保留这项改动。"
		}
	case content.TaskDimReduction:
		switch level {
		case 1:
			return "你用的是什么降维方法、保留了多少维？在降维之前，各特征的量纲一致吗？"
		case 2:
			return "PCA 基于方差，特征量纲不同时需要先标准化，否则数值大的特征会主导主成分方向；累计方差解释率只描述总方差占比，不保证与任务相关的信息被保留。t-SNE/UMAP 主要用于可视化，会扭曲全局距离并受参数影响，不能把图上的分离直接当作定量证据。"
		default:
			return "局部示例（降维验证）：对 64 维像素特征先标准化再做 PCA，分别在验证集上比较保留 2 维、8 维与原始特征的模型指标；只有下游任务指标不下降且满足需求时，才能说明该维数合适，而不是只看累计方差解释率 95%。"
		}
	case content.TaskSequence:
		switch level {
		case 1:
			return "序列补齐到统一长度后，那些 padding 位置在真实输入里存在吗？它们有没有被 mask 排除在损失、准确率和注意力计算之外？"
		case 2:
			return "padding 不是真实词元，若一起算进损失或准确率会放大分母、并让不同 batch 的结果不可比，应使用 mask 只对真实词元计算，并区分序列级与词元级口径。注意力权重反映内部表示的混合强度，不是因果效应，也受层、头与上下文影响，不能直接当作预测原因。"
		default:
			return "局部示例（mask 与长度）：一个 batch 中 2 条长度为 5 的句子和 1 条长度为 20 的句子补齐到 20 后有 35 个 padding 位置；用 mask 只在 30 个真实位置计算损失与指标，并报告长度分布与截断影响，再比较不同方案。"
		}
	}
	switch level {
	case 1:
		return "先把模型给出的结论拆开：这个结论依据的是哪一条证据？请指出你提交材料中最能支持或推翻它的一项数据。"
	case 2:
		return "判断分类模型是否可用，需要三样东西：类别分布（各类别样本数）、按类别分解的指标（各类别召回率/精确率）、以及任务目标（哪种错误代价更高）。请对照你提交的材料，看看这三样里缺了哪一样。"
	default:
		if m != nil {
			return fmt.Sprintf("局部示例：你提交的矩阵总样本 %.0f 个、正确 %.0f 个，整体准确率 %.1f%%。请任选一个类别，用它所在行的正确数除以该行总数得到召回率，写出计算过程，并说明这个数值是否支持你的结论。", m.Total, m.Correct, m.Accuracy*100)
		}
		return "先不要引入任何你没有提供的数据。请回到你填写的实验结果：它是在哪个数据集上得到的、衡量的是哪一件事？再说明它无法回答哪个问题。"
	}
}

// personalNote 追加一条引用本次提交数据的说明，使提示与学生证据绑定。
// 没有矩阵时不会编造任何数值。
func personalNote(req HintRequest) string {
	parts := []string{}
	if req.Metrics != nil {
		m := req.Metrics
		if len(m.ZeroRecallClass) > 0 {
			parts = append(parts, fmt.Sprintf("本次矩阵中召回率为 0 的类别是：%s", strings.Join(m.ZeroRecallClass, "、")))
		}
		parts = append(parts, fmt.Sprintf("整体准确率 %.1f%%，宏平均 F1 %.3f（均由你提交的矩阵计算得到）", m.Accuracy*100, m.MacroF1))
	}
	if req.TaskType == content.TaskTraining && strings.TrimSpace(req.LogTail) != "" {
		parts = append(parts, fmt.Sprintf("你提交的日志末行：%s（仅引用你提供的内容，未做任何补全）", req.LogTail))
	}
	if req.Diagnosis.Contradiction.Detected {
		parts = append(parts, "提示：你之前的结论与矩阵数据存在矛盾，请先核对行列含义。")
	}
	if len(parts) == 0 {
		return ""
	}
	return "（引用你提交的数据：" + strings.Join(parts, "；") + "）"
}

// missingEvidenceNote 说明当前材料还缺什么，并强调提示没有引用缺失的数值。
// 材料缺口只作提醒，不阻止给出观察方向或概念解释。
func missingEvidenceNote(level int, diag Diagnosis) string {
	missing := requiredMissingEvidence(diag)
	if len(missing) == 0 {
		return ""
	}
	names := strings.Join(missing, "、")
	switch level {
	case 1:
		return fmt.Sprintf("（当前材料还缺少「%s」，这条提示只给不依赖这些数据的观察方向。）", names)
	case 2:
		return fmt.Sprintf("（当前材料还缺少「%s」，先理清概念联系；补齐后可以再用你的数据核对。）", names)
	default:
		return fmt.Sprintf("（当前材料还缺少「%s」，下面的局部示例只是同类例子，不是你的实验结果；补齐后再替换成你的数据。）", names)
	}
}

func archetypeByCode(code string) (content.Archetype, bool) {
	for _, a := range content.Archetypes {
		if a.Code == code {
			return a, true
		}
	}
	return content.Archetype{}, false
}

// ArchetypeByCode 供接口层展示规则库信息。
func ArchetypeByCode(code string) (content.Archetype, bool) { return archetypeByCode(code) }

func appendUniqueInt(list []int, v int) []int {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// 提示正文的来源标记，界面据此标注是模型组织还是模板。
const (
	HintSourceLLM  = "llm"
	HintSourceRule = "rule"
)

// hintLLMMaxRunes 限制模型重写后的提示长度：提示要短，长了就变成讲义。
const hintLLMMaxRunes = 320

type hintCapIn struct {
	Req  HintRequest
	Base models.Hint
}

type hintCapOut struct {
	Content string
	Why     string
}

var hintCapability = CapabilitySpec[hintCapIn, hintCapOut]{
	Name: "hint.enhance", PromptID: PromptHintEnhance, PromptVersion: PromptVersionV1,
	BuildVars: func(in hintCapIn) map[string]any {
		return map[string]any{"Facts": buildHintFacts(in.Req, in.Base), "MaxRunes": hintLLMMaxRunes}
	},
	Parse: func(raw string) (hintCapOut, error) {
		var parsed struct {
			Content string `json:"content"`
			Why     string `json:"why"`
			Hint    string `json:"提示"`
			Text    string `json:"text"`
		}
		if err := unmarshalJSONBlock(raw, &parsed); err != nil {
			return hintCapOut{}, fmt.Errorf("提示不是有效 JSON：%w", err)
		}
		text := strings.TrimSpace(firstNonEmpty(parsed.Content, parsed.Hint, parsed.Text))
		if text == "" {
			return hintCapOut{}, errors.New("模型没有给出提示正文")
		}
		return hintCapOut{Content: text, Why: strings.TrimSpace(parsed.Why)}, nil
	},
	Validate: func(in hintCapIn, out hintCapOut) error {
		req := in.Req
		taskType := req.TaskType
		if taskType == "" {
			taskType = req.Diagnosis.TaskType
		}
		for _, bad := range content.ForbiddenConcepts(taskType) {
			if strings.Contains(out.Content, bad) {
				return fmt.Errorf("提示越界到其它任务概念「%s」", bad)
			}
		}
		allowed := hintAllowedNumbers(req, in.Base.Content)
		if bad, _ := ungroundedNumber(out.Content, allowed); bad != "" {
			return fmt.Errorf("提示引入了未提供的数值「%s」", bad)
		}
		return nil
	},
}

func buildHintFacts(req HintRequest, base models.Hint) string {
	taskType := req.TaskType
	if taskType == "" {
		taskType = req.Diagnosis.TaskType
	}
	archetype, _ := archetypeByCode(req.Diagnosis.PrimaryArchetype)
	facts := strings.Builder{}
	fmt.Fprintf(&facts, "任务类型：%s\n", content.TaskTypeLabel(taskType))
	fmt.Fprintf(&facts, "提示等级：%d（1 只给观察方向，2 解释概念联系，3 给与当前任务同类的局部示例）\n", req.Level)
	if archetype.KnowledgePoint != "" {
		fmt.Fprintf(&facts, "针对的知识点：%s\n", archetype.KnowledgePoint)
	}
	if archetype.Name != "" {
		fmt.Fprintf(&facts, "命中的典型误区：%s\n", archetype.Name)
	}
	fmt.Fprintf(&facts, "规则引擎给出的结论：%s\n", req.Diagnosis.MainIssue)
	if missing := requiredMissingEvidence(req.Diagnosis); len(missing) > 0 {
		fmt.Fprintf(&facts, "当前缺少的必需材料（只作提醒，不因此拒绝提示；不得编造这些材料里的数值或结论）：%s\n", strings.Join(missing, "、"))
	}
	if req.Metrics != nil {
		fmt.Fprintf(&facts, "程序算出的指标：总样本 %.0f，正确 %.0f，整体准确率 %.3f，宏平均 F1 %.3f\n",
			req.Metrics.Total, req.Metrics.Correct, req.Metrics.Accuracy, req.Metrics.MacroF1)
	}
	if strings.TrimSpace(req.LatestAnswer) != "" {
		fmt.Fprintf(&facts, "学生最新一次解释：%s\n", truncate(req.LatestAnswer, 400))
	}
	if len(req.Existing) > 0 {
		levels := make([]string, 0, len(req.Existing))
		for _, h := range req.Existing {
			levels = append(levels, fmt.Sprintf("%d 级", h.Level))
		}
		fmt.Fprintf(&facts, "已经给过的提示：%s\n", strings.Join(levels, "、"))
	}
	if req.Evidence != nil {
		fmt.Fprintf(&facts, "报告证据卡：\n%s\n", truncate(EvidenceCardPromptText(*req.Evidence), 1400))
	}
	if strings.TrimSpace(req.Report) != "" {
		fmt.Fprintf(&facts, "从学生报告中检索到的相关片段（可据此把提示落到学生自己的材料上）：\n%s\n", truncate(req.Report, 1600))
	}
	fmt.Fprintf(&facts, "规则模板当前文本（内容底稿，不要新增结论）：\n%s\n", base.Content)
	return facts.String()
}

// ---- LLM 主导的提示生成 ----

type hintGenerateOut struct {
	TargetClaimID   string `json:"targetClaimId"`
	TargetKnowledge string `json:"targetKnowledge"`
	Content         string `json:"content"`
	Why             string `json:"why"`
}

var hintGenerateCapability = CapabilitySpec[hintCapIn, hintGenerateOut]{
	Name: "hint.generate", PromptID: PromptHintGenerate, PromptVersion: PromptVersionV1, Timeout: 25 * time.Second,
	StreamFields: hintGenerateStreamField,
	BuildVars: func(in hintCapIn) map[string]any {
		return map[string]any{
			"Facts":           buildHintFacts(in.Req, in.Base),
			"EvidenceCard":    hintEvidenceFacts(in.Req),
			"Claims":          hintClaimsFacts(in.Req),
			"Level":           in.Req.Level,
			"MaxRunes":        hintLLMMaxRunes,
			"RequireQuestion": in.Req.Level == 1 && in.Base.Socratic,
			"TaskType":        content.TaskTypeLabel(hintTaskType(in.Req)),
		}
	},
	Parse: func(raw string) (hintGenerateOut, error) {
		var out hintGenerateOut
		if err := unmarshalJSONBlock(raw, &out); err != nil {
			return hintGenerateOut{}, fmt.Errorf("提示生成结果不是有效 JSON：%w", err)
		}
		return out, nil
	},
	Validate: func(in hintCapIn, out hintGenerateOut) error {
		out.Content = strings.TrimSpace(out.Content)
		if out.Content == "" {
			return errors.New("模型没有给出提示正文")
		}
		taskType := hintTaskType(in.Req)
		for _, bad := range content.ForbiddenConcepts(taskType) {
			if strings.Contains(out.Content, bad) {
				return fmt.Errorf("提示越界到其它任务概念「%s」", bad)
			}
		}
		if bad, _ := ungroundedNumber(out.Content, hintAllowedNumbers(in.Req, in.Base.Content)); bad != "" {
			return fmt.Errorf("提示引入了未提供的数值「%s」", bad)
		}
		return nil
	},
}

func hintTaskType(req HintRequest) string {
	if req.TaskType != "" {
		return req.TaskType
	}
	return req.Diagnosis.TaskType
}

func hintEvidenceFacts(req HintRequest) string {
	if req.Evidence == nil {
		return "（本次材料未提供报告证据卡）"
	}
	return truncate(EvidenceCardPromptText(*req.Evidence), 1800)
}

func hintClaimsFacts(req HintRequest) string {
	claims := req.LatestClaims
	if len(claims) == 0 {
		claims = req.Diagnosis.Claims
	}
	if len(claims) == 0 {
		return "（暂无逐条主张）"
	}
	var b strings.Builder
	for i, c := range claims {
		if i >= 8 {
			break
		}
		status := c.StatusLabel
		if status == "" {
			status = ClaimStatusLabel(c.Status)
		}
		fmt.Fprintf(&b, "- id=%s｜知识点=%s｜状态=%s｜原话=%s｜追问=%s\n",
			c.ID, c.KnowledgePoint, status, truncate(c.Quote, 120), truncate(c.NextQuestion, 120))
	}
	return strings.TrimSpace(b.String())
}

// normalizeHintContent 确定性收敛提示长度并补齐一级提示的问句收尾，
// 这些属于格式性偏差，不触发整条回退到规则模板。
func normalizeHintContent(content string, level int, socratic bool) string {
	content = strings.TrimSpace(content)
	if level == 1 && socratic && !strings.ContainsAny(content, "？?") {
		content += " 你会怎么用材料里的证据验证这一点？"
	}
	if utf8.RuneCountInString(content) <= hintLLMMaxRunes {
		return content
	}
	runes := []rune(content)
	cut := runes[:hintLLMMaxRunes]
	idx := -1
	for i := len(cut) - 1; i >= hintLLMMaxRunes/2; i-- {
		switch cut[i] {
		case '。', '！', '？', '!', '?', '\n':
			idx = i
		}
		if idx >= 0 {
			break
		}
	}
	var out string
	if idx >= 0 {
		out = strings.TrimSpace(string(cut[:idx+1]))
	} else {
		out = strings.TrimSpace(string(cut[:hintLLMMaxRunes-1])) + "…"
	}
	if level == 1 && socratic && !strings.ContainsAny(out, "？?") {
		for i := len(splitHintSentences(content)) - 1; i >= 0; i-- {
			sentence := splitHintSentences(content)[i]
			if strings.ContainsAny(sentence, "？?") && utf8.RuneCountInString(sentence) <= 100 {
				budget := hintLLMMaxRunes - utf8.RuneCountInString(sentence) - 1
				if budget > 40 {
					out = strings.TrimSpace(truncateHintAtSentence(content, budget) + " " + sentence)
				}
				break
			}
		}
		if !strings.ContainsAny(out, "？?") {
			out = strings.TrimSpace(out + " 你怎么验证？")
		}
	}
	return out
}

func splitHintSentences(text string) []string {
	out := []string{}
	var b strings.Builder
	for _, r := range text {
		b.WriteRune(r)
		if strings.ContainsRune("。！？!?\n", r) {
			if s := strings.TrimSpace(b.String()); s != "" {
				out = append(out, s)
			}
			b.Reset()
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func truncateHintAtSentence(text string, budget int) string {
	var b strings.Builder
	used := 0
	for _, sentence := range splitHintSentences(text) {
		n := utf8.RuneCountInString(sentence)
		if used+n > budget {
			break
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(sentence)
		used += n
	}
	if b.Len() == 0 {
		r := []rune(text)
		if len(r) > budget {
			r = r[:budget]
		}
		return strings.TrimSpace(string(r)) + "…"
	}
	return strings.TrimSpace(b.String())
}

// GenerateHintWithLLM 让大模型在三级提示策略约束下，自主选择本轮目标主张与知识点并生成提示。
// 禁止越界概念与编造数字仍由程序校验（失败先修复重试），长度与问句格式由程序收敛，
// 不再因格式性偏差回退规则模板。
func GenerateHintWithLLM(ctx context.Context, c *LLMClient, req HintRequest, base models.Hint) (models.Hint, error) {
	if c == nil || !c.Available() {
		return base, errors.New("未配置大模型 API Key")
	}
	out, err := ExecuteCapability(ctx, c, hintGenerateCapability, hintCapIn{Req: req, Base: base})
	if err != nil {
		return base, err
	}
	result := base
	result.Content = normalizeHintContent(strings.TrimSpace(out.Content), req.Level, base.Socratic)
	if note := missingEvidenceNote(req.Level, req.Diagnosis); note != "" && !strings.Contains(result.Content, "缺少") {
		result.Content += "\n" + note
	}
	if why := strings.TrimSpace(out.Why); why != "" {
		result.Why = truncate(why, 180)
	}
	if target := strings.TrimSpace(out.TargetKnowledge); target != "" {
		result.TargetKnowledge = truncate(target, 60)
	}
	if id := strings.TrimSpace(out.TargetClaimID); id != "" && hintClaimExists(req, id) {
		result.AddressesClaim = id
	}
	result.Source = HintSourceLLM
	return result, nil
}

func hintClaimExists(req HintRequest, id string) bool {
	for _, list := range [][]Claim{req.LatestClaims, req.Diagnosis.Claims} {
		for _, c := range list {
			if c.ID == id {
				return true
			}
		}
	}
	return false
}

// EnhanceHint 用大模型重写提示正文，事实、等级与针对的知识点仍由规则引擎确定。
// 禁止越界概念与编造数字仍由程序校验（失败先修复重试），长度与问句格式由程序收敛。
func (c *LLMClient) EnhanceHint(ctx context.Context, req HintRequest, base models.Hint) (models.Hint, error) {
	out, err := ExecuteCapability(ctx, c, hintCapability, hintCapIn{Req: req, Base: base})
	if err != nil {
		return base, err
	}
	result := base
	result.Content = normalizeHintContent(out.Content, req.Level, base.Socratic)
	if out.Why != "" {
		result.Why = truncate(out.Why, 180)
	}
	result.Source = HintSourceLLM
	return result, nil
}

// hintAllowedNumbers 汇总提示里允许出现的数字：指标、诊断文本、学生原话、检索片段与规则模板本身。
func hintAllowedNumbers(req HintRequest, baseContent string) map[string]bool {
	in := DiagnoseInput{Explanation: req.LatestAnswer, Question: req.Diagnosis.MainIssue}
	allowed := allowedNumbers(req.Diagnosis, in)
	texts := []string{baseContent, req.Report, req.LatestAnswer, req.Diagnosis.NextStep, req.Diagnosis.Reasoning}
	if req.Evidence != nil {
		texts = append(texts, EvidenceSummaryLines(*req.Evidence)...)
		texts = append(texts, req.Evidence.Goal, req.Evidence.CoreClaim, req.Evidence.Method, req.Evidence.Data)
		texts = append(texts, req.Evidence.NumericFacts...)
		for _, kr := range req.Evidence.KeyResults {
			texts = append(texts, kr.Label, kr.Value, kr.Quote)
		}
		for _, cl := range req.Evidence.Claims {
			texts = append(texts, cl.Text, cl.Quote)
		}
	}
	for _, cl := range append(append([]Claim{}, req.LatestClaims...), req.Diagnosis.Claims...) {
		texts = append(texts, cl.Quote, cl.KnowledgePoint, cl.Judgment, cl.Reason, cl.Evidence, cl.NextQuestion)
	}
	for _, h := range req.Existing {
		texts = append(texts, h.Content, h.Why)
	}
	if req.Metrics != nil {
		add := func(v float64) {
			addNumberVariants(allowed, fmt.Sprintf("%g", v))
			for _, f := range []string{"%g", "%.0f", "%.1f", "%.2f", "%.3f"} {
				allowed[fmt.Sprintf(f, v)] = true
			}
			allowed[fmt.Sprintf("%.0f", v*100)] = true
			allowed[fmt.Sprintf("%.1f", v*100)] = true
		}
		add(req.Metrics.Total)
		add(req.Metrics.Correct)
		add(req.Metrics.Accuracy)
		add(req.Metrics.MacroF1)
		add(req.Metrics.WeightedF1)
		for _, c := range req.Metrics.Classes {
			add(c.Support)
			add(c.Recall)
			add(c.Precision)
			add(c.F1)
		}
	}
	addTextNumberVariants(allowed, texts...)
	return allowed
}

// extractJSONObject 容忍模型把 JSON 包在 ```json 代码块里或前后带说明文字。
func extractJSONObject(raw string) string {
	candidates := jsonObjectCandidates(raw)
	if len(candidates) > 0 {
		return candidates[0]
	}
	return strings.TrimSpace(raw)
}
