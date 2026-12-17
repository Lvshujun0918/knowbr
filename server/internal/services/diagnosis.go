package services

import (
	"fmt"
	"regexp"
	"strings"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// CategoryRef 是诊断类别引用。
type CategoryRef struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// ArchetypeRef 是命中的典型误区引用。
type ArchetypeRef struct {
	Code           string `json:"code"`
	Name           string `json:"name"`
	KnowledgePoint string `json:"knowledgePoint"`
}

// Contradiction 描述学生陈述与提交证据相互矛盾的情况。
type Contradiction struct {
	Detected bool   `json:"detected"`
	Claim    string `json:"claim"`
	Detail   string `json:"detail"`
}

// Completeness 是材料完整性检查结果（需求文档功能 C）。
type Completeness struct {
	Sufficient          bool     `json:"sufficient"`
	HaveExplanation     bool     `json:"haveExplanation"`
	HaveMatrix          bool     `json:"haveMatrix"`
	HavePerClassMetrics bool     `json:"havePerClassMetrics"`
	HaveDistribution    bool     `json:"haveDistribution"`
	HaveTaskGoal        bool     `json:"haveTaskGoal"`
	HaveRunEvidence     bool     `json:"haveRunEvidence"`
	Missing             []string `json:"missing"`
	Limitations         []string `json:"limitations"`
}

// Diagnosis 是诊断结果（需求文档功能 D）。
type Diagnosis struct {
	TaskType            string          `json:"taskType"`
	TaskTypeLabel       string          `json:"taskTypeLabel"`
	TaskFocus           []string        `json:"taskFocus"`
	TaskOffTopic        []string        `json:"taskOffTopic"`
	Categories          []CategoryRef   `json:"categories"`
	PrimaryCategory     string          `json:"primaryCategory"`
	PrimaryCategoryName string          `json:"primaryCategoryName"`
	MainIssue           string          `json:"mainIssue"`
	Evidence            []string        `json:"evidence"`
	EvidenceSource      []string        `json:"evidenceSource"` // 每条证据来自哪里：学生输入 / 混淆矩阵计算 / 运行日志
	EvidenceNeeds       []EvidenceNeed  `json:"evidenceNeeds"`  // 必需与可选材料的区分
	Claims              []Claim         `json:"claims"`         // 逐个学生主张的诊断对象
	Knowledge           []KnowledgeItem `json:"knowledge"`      // 知识点状态（含未涉及/不适用）
	PrimaryClaimID      string          `json:"primaryClaimId"`
	Reasoning           string          `json:"reasoning"`
	MasteryStatus       string          `json:"masteryStatus"`
	MasteryLabel        string          `json:"masteryLabel"`
	NextStep            string          `json:"nextStep"`
	MatchedArchetypes   []ArchetypeRef  `json:"matchedArchetypes"`
	PrimaryArchetype    string          `json:"primaryArchetype"`
	Contradiction       Contradiction   `json:"contradiction"`
	TeacherIntervention bool            `json:"teacherIntervention"`
	TeacherReason       string          `json:"teacherReason"`
	Completeness        Completeness    `json:"completeness"`
	MatrixFacts         []string        `json:"matrixFacts"`
	GeneratedAt         string          `json:"generatedAt"`
	LLMUsed             bool            `json:"llmUsed"`
	LLMNote             string          `json:"llmNote"`
	Source              string          `json:"source"` // rule | llm（若大模型可用则标注其实际参与情况）
}

// DiagnoseInput 是诊断所需的学生材料。
// HaveMaterial / Evidence / TaskTypeOverride 供上传报告的新对话流程使用：
// 报告解析出的证据卡参与完整度检查与通用项目诊断，旧的手动填表流程保持这三项为空。
type DiagnoseInput struct {
	ExperimentTitle    string
	ExperimentGoal     string
	ModelName          string
	Explanation        string
	Question           string
	DatasetDescription string
	MetricsText        string
	ExecutionLog       string
	CodeSnippet        string
	HaveMatrix         bool
	Labels             []string
	Metrics            *MatrixMetrics
	DemoCaseID         string
	HaveMaterial       bool
	Evidence           *EvidenceCard
	TaskTypeOverride   string
}

// Mastery 常量对应需求文档中的掌握情况枚举。
const (
	MasteryDemonstrated = "demonstrated"
	MasteryPartial      = "partial"
	MasteryNotShown     = "not_demonstrated"
	MasteryInsufficient = "insufficient_evidence"
)

var masteryLabels = map[string]string{
	MasteryDemonstrated: "已体现理解",
	MasteryPartial:      "部分理解",
	MasteryNotShown:     "尚未体现",
	MasteryInsufficient: "证据不足",
}

// MasteryLabel 返回掌握情况的中文标签。
func MasteryLabel(status string) string {
	if l, ok := masteryLabels[status]; ok {
		return l
	}
	return status
}

// Diagnose 依据学生材料与计算结果生成诊断（规则引擎，不依赖外部模型）。
func Diagnose(in DiagnoseInput) Diagnosis {
	taskType := in.TaskTypeOverride
	if taskType == "" {
		taskType = DetectTaskType(in)
	}
	tt := content.TaskTypeOrDefault(taskType)
	taskTypeLabel := tt.Label
	if taskType == content.TaskGeneric && in.HaveMaterial {
		taskTypeLabel = "通用项目（未匹配既有任务画像）"
	}
	completeness := CheckCompleteness(in, taskType)
	text := in.Explanation + " " + in.Question

	matches := matchArchetypes(text, in.Metrics, in.DatasetDescription, taskType)
	contra := detectContradiction(text, in.Metrics)
	// 矛盾场景会插入「混淆矩阵读数」规则，后续统一使用 matched。
	matched := matches
	diag := Diagnosis{
		GeneratedAt:       nowISO(),
		Source:            "rule",
		Completeness:      completeness,
		Evidence:          []string{},
		EvidenceSource:    []string{},
		Categories:        []CategoryRef{},
		MatchedArchetypes: []ArchetypeRef{},
		MatrixFacts:       MatrixFacts(in.Metrics),
		TaskType:          taskType,
		TaskTypeLabel:     taskTypeLabel,
		TaskFocus:         nonNil(tt.FocusKnowledge),
		TaskOffTopic:      nonNil(tt.OffTopic),
		EvidenceNeeds:     BuildEvidenceNeeds(in, taskType),
		Claims:            []Claim{},
		Knowledge:         []KnowledgeItem{},
		Contradiction:     contra,
	}

	if in.Metrics != nil {
		diag.Evidence = append(diag.Evidence, MatrixFacts(in.Metrics)...)
		for range MatrixFacts(in.Metrics) {
			diag.EvidenceSource = append(diag.EvidenceSource, "混淆矩阵计算")
		}
	}
	if in.HaveMaterial && in.Evidence != nil {
		lines := EvidenceSummaryLines(*in.Evidence)
		diag.Evidence = append(diag.Evidence, lines...)
		for range lines {
			diag.EvidenceSource = append(diag.EvidenceSource, "报告解析")
		}
	}
	quotes, quoteSources := explanationQuotes(in.Explanation)
	diag.Evidence = append(diag.Evidence, quotes...)
	diag.EvidenceSource = append(diag.EvidenceSource, quoteSources...)
	// 训练稳定性任务只引用日志中真实出现的数值行，不引用任何未提交的数据。
	if taskType == content.TaskTraining {
		facts := logFacts(in.ExecutionLog)
		diag.Evidence = append(diag.Evidence, facts...)
		for range facts {
			diag.EvidenceSource = append(diag.EvidenceSource, "运行日志")
		}
	}
	if in.MetricsText != "" {
		diag.Evidence = append(diag.Evidence, fmt.Sprintf("学生填写的评价指标：%s", firstLine(in.MetricsText)))
		diag.EvidenceSource = append(diag.EvidenceSource, "学生输入")
	}

	// 0) 环境/代码异常优先处理：直接给出可执行的排障步骤，不用苏格拉底式提问。
	if env, ok := matchArchetypeByCode(text, in.Metrics, in.DatasetDescription, taskType, "E0"); ok {
		diag.Categories = []CategoryRef{{content.CategoryEnvironment, content.CategoryLabel(content.CategoryEnvironment)}}
		diag.PrimaryCategory = content.CategoryEnvironment
		diag.PrimaryCategoryName = content.CategoryLabel(content.CategoryEnvironment)
		diag.MatchedArchetypes = []ArchetypeRef{{Code: env.Code, Name: env.Name, KnowledgePoint: env.KnowledgePoint}}
		diag.PrimaryArchetype = env.Code
		diag.MainIssue = buildMainIssue(in, taskType, &env, Contradiction{}, nil)
		diag.Reasoning = env.DiagnosisReason
		diag.MasteryStatus = MasteryInsufficient
		diag.MasteryLabel = "证据不足（本次为环境排障，未评估概念掌握）"
		diag.NextStep = env.NextStep
		if log := lastLine(in.ExecutionLog); log != "" {
			diag.Evidence = append(diag.Evidence, "运行日志末行："+log)
			diag.EvidenceSource = append(diag.EvidenceSource, "学生输入")
		}
		return diag
	}

	// 1) 证据不足优先：不能凭一句准确率下结论。
	if !completeness.Sufficient {
		diag.Categories = []CategoryRef{{content.CategoryInsufficient, content.CategoryLabel(content.CategoryInsufficient)}}
		diag.PrimaryCategory = content.CategoryInsufficient
		diag.PrimaryCategoryName = content.CategoryLabel(content.CategoryInsufficient)
		diag.MainIssue = insufficientMainIssue(in, completeness, taskType)
		diag.Reasoning = insufficientReasoning(in, completeness, taskType)
		diag.MasteryStatus = MasteryInsufficient
		diag.NextStep = insufficientNextStep(completeness, taskType)
		diag.PrimaryArchetype = "NONE"
		diag.MasteryLabel = MasteryLabel(diag.MasteryStatus)
		claims := AnalyzeClaims(in, taskType, Contradiction{})
		diag.Claims = claims
		diag.Knowledge = BuildKnowledge(taskType, claims)
		diag.PrimaryClaimID = primaryClaimID(claims)
		return diag
	}

	// 陈述与证据矛盾：即使没有命中其它规则，也按“混淆矩阵读数”归类，才能给出针对性的提示与迁移题。
	diag.Contradiction = contra
	if taskType == content.TaskGeneric && in.HaveMaterial {
		// 通用项目画像：不走七类任务的误区规则，只依据学生主张与报告证据的对应关系。
		diag.Contradiction = contra
		claims := AnalyzeClaims(in, taskType, diag.Contradiction)
		diag.Claims = claims
		diag.Knowledge = BuildKnowledge(taskType, claims)
		diag.PrimaryClaimID = primaryClaimID(claims)
		diag.MainIssue = buildMainIssue(in, taskType, nil, diag.Contradiction, claims)
		diag.Reasoning = genericReasoning(in, taskType, diag.Contradiction)
		diag.MasteryStatus = judgeMasteryFromClaims(claims)
		diag.MasteryLabel = MasteryLabel(diag.MasteryStatus)
		diag.NextStep = buildNextStep(in, taskType, nil, diag.Contradiction, claims)
		if len(diag.Categories) == 0 {
			diag.Categories = []CategoryRef{{content.CategoryBoundary, content.CategoryLabel(content.CategoryBoundary)}}
		}
		diag.PrimaryCategory = diag.Categories[0].Code
		diag.PrimaryCategoryName = diag.Categories[0].Label
		return diag
	}

	if diag.Contradiction.Detected {
		if e2, ok := archetypeByCode("E2"); ok {
			already := false
			for _, m := range matched {
				if m.Code == "E2" {
					already = true
				}
			}
			if !already {
				matched = append([]content.Archetype{e2}, matched...)
			}
		}
	}
	for _, a := range matched {
		diag.MatchedArchetypes = append(diag.MatchedArchetypes, ArchetypeRef{Code: a.Code, Name: a.Name, KnowledgePoint: a.KnowledgePoint})
	}
	for _, a := range matched {
		for _, c := range a.Categories {
			if !hasCategory(diag.Categories, c) {
				diag.Categories = append(diag.Categories, CategoryRef{Code: c, Label: content.CategoryLabel(c)})
			}
		}
	}

	// 逐个学生主张拆分：每个主张单独给出判断、理由、证据边界与下一步追问。
	claims := AnalyzeClaims(in, taskType, diag.Contradiction)
	diag.Claims = claims
	diag.Knowledge = BuildKnowledge(taskType, claims)
	diag.PrimaryClaimID = primaryClaimID(claims)

	var primary *content.Archetype
	if len(matched) > 0 {
		primary = &matched[0]
		diag.PrimaryArchetype = primary.Code
	}

	diag.MainIssue = buildMainIssue(in, taskType, primary, diag.Contradiction, claims)
	if primary != nil {
		diag.Reasoning = primary.DiagnosisReason
		if diag.Contradiction.Detected {
			diag.Reasoning = diag.Contradiction.Detail + " " + diag.Reasoning
		}
	} else {
		diag.Reasoning = genericReasoning(in, taskType, diag.Contradiction)
	}
	diag.MasteryStatus = judgeMasteryFromClaims(claims)
	if diag.Contradiction.Detected {
		diag.MasteryStatus = MasteryNotShown
	}
	diag.MasteryLabel = MasteryLabel(diag.MasteryStatus)
	diag.NextStep = buildNextStep(in, taskType, primary, diag.Contradiction, claims)

	// 教师介入：陈述与证据矛盾、或存在零召回类别却完全没有被提及，需要教师关注。
	if diag.Contradiction.Detected {
		diag.TeacherIntervention = true
		diag.TeacherReason = "学生陈述与提交的混淆矩阵明显矛盾，建议教师确认其是否理解矩阵行列含义。"
	} else if primary != nil && in.Metrics != nil && len(in.Metrics.ZeroRecallClass) > 0 {
		diag.TeacherReason = primary.TeacherCondition
	}

	if len(diag.Categories) == 0 {
		diag.Categories = []CategoryRef{{content.CategoryBoundary, content.CategoryLabel(content.CategoryBoundary)}}
	}
	if diag.PrimaryCategory == "" {
		diag.PrimaryCategory = diag.Categories[0].Code
		diag.PrimaryCategoryName = diag.Categories[0].Label
	}
	if diag.PrimaryCategory == "" || diag.PrimaryCategoryName == "" {
		diag.PrimaryCategory = diag.Categories[0].Code
		diag.PrimaryCategoryName = diag.Categories[0].Label
	}
	return diag
}

// CheckCompleteness 检查材料是否足以开展诊断（需求文档功能 C）。
func CheckCompleteness(in DiagnoseInput, taskType string) Completeness {
	c := Completeness{
		HaveExplanation: strings.TrimSpace(in.Explanation) != "",
		HaveMatrix:      in.HaveMatrix,
		HaveTaskGoal:    strings.TrimSpace(in.ExperimentGoal) != "",
		HaveRunEvidence: strings.TrimSpace(in.ExecutionLog) != "" || strings.TrimSpace(in.CodeSnippet) != "",
		Missing:         []string{},
		Limitations:     []string{},
	}
	c.HavePerClassMetrics = in.HaveMatrix || containsAny(in.MetricsText, []string{"召回", "recall", "精确", "precision", "f1", "F1", "每类", "逐类", "各类", "混淆矩阵"})
	c.HaveDistribution = in.HaveMatrix || containsAny(in.DatasetDescription, []string{"类", "样本", "条", "占比", "分布", "比例"})
	if !c.HaveExplanation {
		c.Missing = append(c.Missing, "学生自己的实验解释（必填）")
	}
	// 通用项目画像不套用分类指标/类别分布要求：只要有学生自己的解释，且报告里抽到了
	// 结论或结果证据，就可以开展通用核对；缺什么由对话追问。
	if taskType == content.TaskGeneric && in.HaveMaterial {
		haveReport := in.Evidence != nil && (in.Evidence.CoreClaim != "" || len(in.Evidence.KeyResults) > 0 || in.ExperimentGoal != "")
		if !haveReport {
			c.Missing = append(c.Missing, "报告中的核心结论或结果证据")
			c.Limitations = append(c.Limitations, "报告解析结果里没有找到明确的结论或结果数值，只能先就你的表述提问，不能核对证据。")
		}
		if !c.HaveTaskGoal {
			c.Missing = append(c.Missing, "实验目标或研究问题")
			c.Limitations = append(c.Limitations, "未抽取到实验目标或研究问题，系统只能按通用项目核对证据引用，不能判断结论是否回答了研究问题。")
		}
		if !c.HaveExplanation {
			c.Limitations = append(c.Limitations, "还没有收集到学生自己的判断；系统不会替学生下结论。")
		}
		c.Sufficient = c.HaveExplanation && haveReport
		return c
	}
	// 混淆矩阵与类别分布属于分类类任务的必需材料，对训练稳定性/结构比较任务则不是。
	needsMatrix := taskType == content.TaskClassification || taskType == content.TaskGeneric
	if !c.HaveMatrix && needsMatrix {
		c.Missing = append(c.Missing, "混淆矩阵或按类别的指标")
		c.Limitations = append(c.Limitations, "本次未提供混淆矩阵，系统无法逐类计算召回率与精确率，以下判断只能基于你填写的文字信息。")
	} else if !c.HaveMatrix {
		c.Limitations = append(c.Limitations, "本任务不需要混淆矩阵或按类别的指标，缺失这些材料不构成本次诊断的缺口。")
	}
	if !c.HaveDistribution && needsMatrix {
		c.Missing = append(c.Missing, "数据集或类别分布")
	}
	if !c.HaveTaskGoal {
		c.Missing = append(c.Missing, "实验目标（判断结论是否成立需要任务目标）")
		c.Limitations = append(c.Limitations, "未提供任务目标，只能结合常见任务类型讨论，不能断言你的判断一定正确或错误。")
	}
	if !c.HaveRunEvidence {
		c.Limitations = append(c.Limitations, "未提供运行日志或代码片段，系统没有运行你的代码，也不对你的代码质量作判断。")
	}
	// 材料是否“必需”按当前任务类型判断：不同任务关注的证据不同。
	switch taskType {
	case content.TaskTraining:
		c.Sufficient = c.HaveExplanation && c.HaveRunEvidence
	case content.TaskArchitecture:
		c.Sufficient = c.HaveExplanation && (c.HaveTaskGoal || c.HaveDistribution) && (c.HaveRunEvidence || c.HavePerClassMetrics)
	case content.TaskEvaluation:
		c.Sufficient = c.HaveExplanation &&
			evidencePresent("数据划分与验证方式说明", in) &&
			evidencePresent("评估结果（训练/验证/测试或交叉验证）", in)
		if !evidencePresent("数据划分与验证方式说明", in) {
			c.Missing = appendMissingOnce(c.Missing, "数据划分与验证方式说明")
		}
		if !evidencePresent("评估结果（训练/验证/测试或交叉验证）", in) {
			c.Missing = appendMissingOnce(c.Missing, "评估结果（训练/验证/测试或交叉验证）")
		}
	case content.TaskOptimization:
		c.Sufficient = c.HaveExplanation &&
			evidencePresent("训练集与验证集表现对比", in) &&
			evidencePresent("模型复杂度或正则化设置", in)
		if !evidencePresent("训练集与验证集表现对比", in) {
			c.Missing = appendMissingOnce(c.Missing, "训练集与验证集表现对比")
		}
		if !evidencePresent("模型复杂度或正则化设置", in) {
			c.Missing = appendMissingOnce(c.Missing, "模型复杂度或正则化设置")
		}
	case content.TaskDimReduction:
		c.Sufficient = c.HaveExplanation &&
			evidencePresent("降维方法与维度/参数说明", in) &&
			evidencePresent("方差解释率或下游评估结果", in)
		if !evidencePresent("降维方法与维度/参数说明", in) {
			c.Missing = appendMissingOnce(c.Missing, "降维方法与维度/参数说明")
		}
		if !evidencePresent("方差解释率或下游评估结果", in) {
			c.Missing = appendMissingOnce(c.Missing, "方差解释率或下游评估结果")
		}
	case content.TaskSequence:
		c.Sufficient = c.HaveExplanation &&
			evidencePresent("序列输入与补齐/padding 处理说明", in) &&
			evidencePresent("序列任务评估结果（含 mask 或长度说明）", in)
		if !evidencePresent("序列输入与补齐/padding 处理说明", in) {
			c.Missing = appendMissingOnce(c.Missing, "序列输入与补齐/padding 处理说明")
		}
		if !evidencePresent("序列任务评估结果（含 mask 或长度说明）", in) {
			c.Missing = appendMissingOnce(c.Missing, "序列任务评估结果（含 mask 或长度说明）")
		}
	default:
		// 能讨论结果解释的前提：有解释，且有矩阵，或者既有数据分布又有任务背景/运行证据。
		// 只有一句准确率、连数据分布都没有时，仍然判定为证据不足（需求文档测试 2）。
		c.Sufficient = c.HaveExplanation && (c.HaveMatrix || (c.HaveDistribution && (c.HavePerClassMetrics || c.HaveTaskGoal || c.HaveRunEvidence)))
	}
	if !c.HaveMatrix && c.Sufficient && taskType == content.TaskClassification {
		c.Limitations = append(c.Limitations, "本次诊断不含混淆矩阵，无法逐类计算召回率与精确率，只针对解释的完整性与推理依据给出反馈。")
	}
	return c
}

func appendMissingOnce(list []string, name string) []string {
	for _, x := range list {
		if x == name {
			return list
		}
	}
	return append(list, name)
}

func insufficientMainIssue(in DiagnoseInput, c Completeness, taskType string) string {
	if !c.HaveExplanation {
		if taskType == content.TaskGeneric && in.HaveMaterial {
			return "还没有你的判断：请先说说你怎么看这份报告的结果，以及依据是什么。"
		}
		return "缺少你自己的实验解释，暂时无法判断你的理解情况。"
	}
	if taskType == content.TaskGeneric && in.HaveMaterial {
		return "报告里还没有抽取到明确的结论或结果证据，暂时无法核对你的判断。"
	}
	switch taskType {
	case content.TaskTraining:
		return "本任务的必需证据还没到位：没有逐轮训练日志或实验设置，无法判断损失与梯度是否异常、异常从哪一轮开始。"
	case content.TaskArchitecture:
		return "本任务的必需证据还没到位：只有单一结果，没有两个模型的结构说明，也没有训练集与测试集上的表现，无法比较结构差异带来的影响。"
	case content.TaskEvaluation:
		return "本任务的必需证据还没到位：缺少数据划分与验证方式说明，或缺少评估结果，无法判断评估协议是否可信。"
	case content.TaskOptimization:
		return "本任务的必需证据还没到位：缺少训练集与验证集表现对比，或缺少模型复杂度/正则化设置，无法判断是否过拟合。"
	case content.TaskDimReduction:
		return "本任务的必需证据还没到位：缺少降维方法与维数说明，或缺少方差解释率/下游评估结果，无法判断降维是否合适。"
	case content.TaskSequence:
		return "本任务的必需证据还没到位：缺少序列补齐与 padding 处理说明，或缺少含 mask/长度口径的评估结果。"
	}
	metrics := strings.TrimSpace(in.MetricsText)
	if metrics == "" {
		metrics = "（未填写指标）"
	}
	return fmt.Sprintf("目前只有“%s”这一条结果，信息不足以判断模型好坏：既没有类别分布，也没有按类别分解的指标。", firstLine(metrics))
}

// insufficientReasoning 说明当前缺什么、它限制了什么结论。
func insufficientReasoning(in DiagnoseInput, c Completeness, taskType string) string {
	if taskType == content.TaskGeneric && in.HaveMaterial {
		return "系统按通用项目画像处理，不套用分类、训练等专项规则，只核对你的判断与报告证据是否对应；缺少你的判断或报告结论时不会下结论。"
	}
	switch taskType {
	case content.TaskTraining:
		return "本任务需要的是训练过程中的证据（逐轮损失、梯度范数等），不需要混淆矩阵或分类指标。现有材料不足以判断训练是否真正异常，也不能确定异常的原因，因此不做任何根因结论。"
	case content.TaskArchitecture:
		return "本任务需要的是结构说明与训练/测试集上的对照结果。现有材料缺少必要证据，因此不能判断准确率差异是否来自结构差异，也不把分类别指标当作本任务的缺口。"
	case content.TaskEvaluation:
		return "评估协议任务需要知道数据如何划分、使用验证集还是交叉验证，以及最终的评估结果。缺少这些证据时无法判断分数是否被测试集调参或单次划分波动影响。"
	case content.TaskOptimization:
		return "过拟合与泛化任务需要同时看到训练集与验证集的表现，以及模型复杂度或正则化设置。缺少这些证据时不能判断模型是在拟合不足还是过拟合。"
	case content.TaskDimReduction:
		return "降维任务需要知道使用了什么降维方法、保留多少维或什么参数，以及方差解释率或下游评估结果。缺少这些证据时不能判断降维是否保留了任务相关信息。"
	case content.TaskSequence:
		return "序列建模任务需要知道序列如何补齐、是否使用 padding mask，以及损失和指标的计算口径。缺少这些证据时无法判断结果是否被填充位置污染。"
	}
	return "现有材料缺少判断模型是否可用的关键证据：只有整体结果，没有类别分布、任务目标或按类别的指标。整体准确率在不平衡数据上具有误导性，因此在信息补齐之前不能对模型好坏作结论。"
}

func insufficientNextStep(c Completeness, taskType string) string {
	var steps []string
	if taskType == content.TaskGeneric {
		steps = []string{"请用自己的话说明：这份报告得出了什么结论？你依据报告里的哪一项结果？"}
		if len(c.Missing) > 0 {
			steps = append(steps, "当前缺失："+strings.Join(c.Missing, "、")+"。")
		}
		return strings.Join(steps, "")
	}
	switch taskType {
	case content.TaskTraining:
		steps = []string{"请补充：1) 逐轮训练日志（至少包含损失与梯度范数等数值）；2) 本次实验的任务目标与模型/数据的基本设置。"}
	case content.TaskArchitecture:
		steps = []string{"请补充：1) 两个待比较模型的具体结构；2) 它们在训练集与测试集上的结果。"}
	case content.TaskEvaluation:
		steps = []string{"请补充：1) 训练集/验证集/测试集如何划分，是否使用交叉验证；2) 模型选择过程与最终评估结果。"}
	case content.TaskOptimization:
		steps = []string{"请补充：1) 训练集与验证集的指标对比；2) 模型复杂度、训练轮数及正则化/早停设置。"}
	case content.TaskDimReduction:
		steps = []string{"请补充：1) 降维方法、是否标准化与保留维数；2) 方差解释率或下游验证集上的评估结果。"}
	case content.TaskSequence:
		steps = []string{"请补充：1) 序列补齐方式与是否使用 padding mask；2) 按序列级/词元级口径计算的评估结果与长度分布。"}
	default:
		steps = []string{"请补充：1) 各类别的样本数量（或类别分布）；2) 本次实验的任务目标（更怕漏报还是更怕误报）；3) 混淆矩阵或按类别的召回率/精确率。"}
	}
	if len(c.Missing) > 0 {
		steps = append(steps, "当前缺失："+strings.Join(c.Missing, "、")+"。")
	}
	return strings.Join(steps, "")
}

// matchArchetypeByCode 判断指定规则是否命中。
func matchArchetypeByCode(text string, metrics *MatrixMetrics, dataset, taskType, code string) (content.Archetype, bool) {
	for _, a := range matchArchetypes(text, metrics, dataset, taskType) {
		if a.Code == code {
			return a, true
		}
	}
	return content.Archetype{}, false
}

// matchArchetypes 按内置规则匹配典型误区，可能命中多个。
func matchArchetypes(text string, metrics *MatrixMetrics, dataset, taskType string) []content.Archetype {
	low := strings.ToLower(text)
	datasetLow := strings.ToLower(dataset)
	var out []content.Archetype
	for _, a := range content.Archetypes {
		if !archetypeAppliesToTask(a, taskType) {
			continue
		}
		if len(a.Exclude) > 0 && containsAny(low, a.Exclude) {
			continue
		}
		if !matchAllGroups(low, a.Groups) {
			continue
		}
		if a.RequiresImbalance && !imbalanceEvidence(metrics, datasetLow) {
			continue
		}
		if a.RequiresZeroRecall && (metrics == nil || len(metrics.ZeroRecallClass) == 0) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func matchAllGroups(low string, groups []content.KeywordGroup) bool {
	for _, g := range groups {
		if !containsAny(low, g) {
			return false
		}
	}
	return true
}

func imbalanceEvidence(metrics *MatrixMetrics, datasetLow string) bool {
	if metrics != nil && metrics.Imbalanced {
		return true
	}
	return containsAny(datasetLow, []string{"不平衡", "失衡", "多数类", "少数类", "极不均衡", "长尾", "罕见"})
}

// detectContradiction 检查学生对矩阵的陈述与矩阵本身是否冲突。
func detectContradiction(text string, metrics *MatrixMetrics) Contradiction {
	claimsAllCorrect := containsAny(text, []string{"所有类别", "每类", "每一类", "各个类别", "三个类别", "三类", "都预测", "全部预测"}) &&
		containsAny(text, []string{"都能正确分类", "都正确", "全部正确", "识别得很好", "都能识别", "都能被正确分类", "没有错误", "都很准", "没有错分", "都识别"})
	claimsDiagonalEnough := containsAny(text, []string{"对角线都对", "对角线正确", "对角线都对就", "对角线没问题"})
	if metrics == nil || (!claimsAllCorrect && !claimsDiagonalEnough) {
		return Contradiction{}
	}
	offDiagonal := 0.0
	for i, row := range metrics.Values {
		for j, v := range row {
			if i != j {
				offDiagonal += v
			}
		}
	}
	if offDiagonal == 0 {
		return Contradiction{}
	}
	claim := "所有类别都能被正确分类"
	if !claimsAllCorrect {
		claim = "只要对角线正确，模型就没有问题"
	}
	detail := fmt.Sprintf("你在解释中提到“%s”，但混淆矩阵中共有 %.0f 个样本不在对角线上，即被错误分类。", claim, offDiagonal)
	if len(metrics.ZeroRecallClass) > 0 {
		parts := make([]string, 0, len(metrics.ZeroRecallClass))
		for _, name := range metrics.ZeroRecallClass {
			parts = append(parts, name)
		}
		detail += fmt.Sprintf("其中 %s 的召回率为 0%%，这些类别的样本没有任何一个被正确识别。", strings.Join(parts, "、"))
	}
	detail += "你的陈述与提交的证据不一致，建议先确认矩阵的行（真实类别）与列（预测类别）的含义。"
	return Contradiction{Detected: true, Claim: claim, Detail: detail}
}

func buildMainIssue(in DiagnoseInput, taskType string, primary *content.Archetype, contra Contradiction, claims []Claim) string {
	if contra.Detected {
		return ensureSentenceEnd(fmt.Sprintf("解释中的结论与混淆矩阵证据矛盾：%s", contra.Claim))
	}
	if taskType == content.TaskGeneric && in.HaveMaterial {
		if id := primaryClaimID(claims); id != "" {
			for _, c := range claims {
				if c.ID == id {
					return ensureSentenceEnd(fmt.Sprintf("通用项目核对：「%s」这一点还需要补充：%s", c.KnowledgePoint, c.Judgment))
				}
			}
		}
		if len(claims) > 0 {
			return "你的表述已经把报告结果与结论联系起来，下一步要核对推理是否成立、结论边界在哪里。"
		}
		return "还没有收集到你的判断，暂时无法核对结论与报告证据的对应关系。"
	}
	if primary != nil {
		switch primary.Code {
		case "E1":
			if in.Metrics != nil && len(in.Metrics.ZeroRecallClass) > 0 {
				return fmt.Sprintf("只用整体准确率（%.0f%%）评价模型，忽略了 %s 的召回率为 0%%。",
					in.Metrics.Accuracy*100, strings.Join(in.Metrics.ZeroRecallClass, "、"))
			}
			return "只用整体准确率评价模型，没有结合类别分布与各类别指标。"
		case "E2":
			return "把混淆矩阵简化为对角线上的正确数，未分析错误具体发生在哪些类别之间。"
		case "E3":
			return "在未逐类计算的情况下假定各类别召回率接近，未验证模型是否存在多数类偏向。"
		case "E4":
			return "把“继续提高准确率”当作唯一改进方向，没有把指标选择与任务目标、错误代价联系起来。"
		case "E5":
			return "把程序运行成功当作已经掌握知识，未解释结果含义与结论的适用边界。"
		case "E0":
			return "提交内容为环境或代码异常，需要先完成工程排障，再讨论模型结论。"
		case "E6":
			return "把训练异常的原因当成了已证实的结论，没有把日志中的事实、推断与未知信息分开，也没有提出能区分各种原因的检查。"
		case "E8":
			return "把模型复杂度当成了准确率更高的必然原因，没有回到局部连接、权重共享等结构差异上。"
		case "E9":
			return "认为增加模型容量就必然提升性能，没有考虑数据规模、正则化与训练集/测试集表现的差异。"
		case "E10":
			return "只用单一测试结果下结论，没有比较训练集与测试集的表现，无法区分拟合能力差异与泛化差异。"
		case "E11":
			return "用 R² 代替误差量级判断模型可用性，没有把误差换算到目标变量的单位并对照任务允许范围。"
		case "E12":
			return "只在训练过的同一批数据上评估误差，并用它推断模型在新数据上的表现，缺少留出验证集或交叉验证。"
		case "E13":
			return "用需要真实标签的指标评价聚类结果，混淆了有监督与无监督任务的评价方式。"
		case "E14":
			return "只看轮廓系数或惯性的数值就断定分群可用，没有结合簇数、特征处理与业务解释。"
		case "E15":
			return "先用全部数据估计标准化与填充参数、再划分训练集与测试集，测试集信息因此进入了训练过程（数据泄漏）。"
		case "E16":
			return "把目标变量或只在结果发生之后才能观测到的信息当作特征，导致离线指标虚高。"
		case "E17":
			return "在测试集上反复调参或用最高测试分数评估模型，测试集已经参与模型选择，结果会偏乐观。"
		case "E18":
			return "只依据一次留出划分的分数就断言模型稳定，没有检查划分方式与随机种子带来的波动。"
		case "E19":
			return "只看训练集高分评价模型，忽略了验证集明显更低所反映的过拟合。"
		case "E20":
			return "把增加层数或训练轮数当作泛化必然提升，没有在验证集上做单变量对照。"
		case "E21":
			return "用 t-SNE/UMAP 可视化图上的分离程度推断真实类别距离或分类效果，把可视化当成了定量证据。"
		case "E22":
			return "把累计方差解释率当作任务信息未丢失或模型效果不变的保证，忽略了标准化与下游验证。"
		case "E23":
			return "把注意力权重直接当作预测的因果原因，混淆了注意力与因果证据。"
		case "E24":
			return "把 padding 位置一起算进损失或准确率，评估口径被填充位置污染。"
		}
		return ensureSentenceEnd(primary.Name)
	}
	if in.Metrics != nil {
		if in.Metrics.Imbalanced && !containsAny(strings.ToLower(in.Explanation), []string{"不平衡", "多数类", "少数类", "召回率", "recall", "非对角"}) {
			return fmt.Sprintf("解释没有结合这份矩阵的特点展开：%s 类占比最高（%.0f%%），需要按类别分析而不是停留在整体结论。",
				in.Metrics.Labels[0], in.Metrics.MaxClassRatio*100)
		}
		return "解释已涉及部分结果，但还没有把结论与具体指标证据、适用条件完整对应起来。"
	}
	// 没有命中内置规则时，直接引用尚未解决的最优先主张，避免给出笼统结论。
	if id := primaryClaimID(claims); id != "" {
		for _, c := range claims {
			if c.ID == id {
				return ensureSentenceEnd(fmt.Sprintf("你的解释中「%s」这一点尚未解决：%s", c.KnowledgePoint, c.Judgment))
			}
		}
	}
	switch taskType {
	case content.TaskTraining:
		return "解释已引用训练过程，但还没有把日志中的事实、推断与未知信息分开，也没有提出可区分的检查方案。"
	case content.TaskArchitecture:
		return "解释已涉及模型表现，但还没有把结构差异、容量与训练/测试集表现对应起来。"
	case content.TaskEvaluation:
		return "解释已涉及评估结果，但还没有说明数据划分、模型选择与最终评估是否分开。"
	case content.TaskOptimization:
		return "解释已涉及模型表现，但还没有用训练集与验证集的对比判断过拟合与泛化。"
	case content.TaskDimReduction:
		return "解释已涉及降维，但还没有说明标准化、方差解释率的含义与下游验证结果。"
	case content.TaskSequence:
		return "解释已涉及序列处理，但还没有说明 padding mask、评估口径与注意力的边界。"
	}
	return "解释停留在过程描述，缺少可核查的结果证据与判断依据。"
}

func genericReasoning(in DiagnoseInput, taskType string, contra Contradiction) string {
	if contra.Detected {
		return contra.Detail
	}
	base := "诊断依据为你提交的文字解释与（若提供的）程序计算结果，未引用任何你未提供的信息。"
	if taskType == content.TaskGeneric && in.HaveMaterial {
		return base + "本次报告未命中既有任务画像，系统按通用项目处理：只核对你的表述是否引用了报告中的结果、数值是否有出处、是否说明了理由，不套用分类或训练等专项指标规则。"
	}
	switch taskType {
	case content.TaskEvaluation:
		return base + "请重点核对数据划分、验证方式与评估结果是否支持当前结论。"
	case content.TaskOptimization:
		return base + "请同时比较训练集与验证集表现，并说明模型复杂度或正则化设置。"
	case content.TaskDimReduction:
		return base + "请核对降维方法、是否标准化、保留维数以及下游验证结果。"
	case content.TaskSequence:
		return base + "请核对 padding/mask 处理与损失、指标的计算口径。"
	}
	if in.Metrics != nil {
		return base + fmt.Sprintf("本次矩阵总样本 %.0f 个、正确分类 %.0f 个，整体准确率 %.0f%%；判断模型是否可用还需要按类别查看召回率与错误去向。",
			in.Metrics.Total, in.Metrics.Correct, in.Metrics.Accuracy*100)
	}
	return base + "由于未提供混淆矩阵，系统无法逐类计算指标，因此这里不对具体类别的表现作判断。"
}

// primaryClaimID 选出最需要优先处理的主张：错误优先，其次部分掌握，再次证据不足。
func primaryClaimID(claims []Claim) string {
	for _, want := range []string{ClaimError, ClaimPartial, ClaimInsufficient} {
		for _, c := range claims {
			if c.Status == want {
				return c.ID
			}
		}
	}
	return ""
}

// judgeMasteryFromClaims 依据逐个主张的状态推导整体掌握情况，
// 不再用关键词覆盖数量代替真实回答（需求文档 2.4 / 2.8）。
func judgeMasteryFromClaims(claims []Claim) string {
	hasError, hasPartial, hasMastered := false, false, false
	for _, c := range claims {
		switch c.Status {
		case ClaimError:
			hasError = true
		case ClaimPartial:
			hasPartial = true
		case ClaimMastered:
			hasMastered = true
		}
	}
	switch {
	case hasError && hasMastered:
		return MasteryPartial
	case hasError:
		return MasteryNotShown
	case hasPartial:
		return MasteryPartial
	case hasMastered:
		return MasteryDemonstrated
	default:
		return MasteryInsufficient
	}
}

// ensureSentenceEnd 让“主要问题”始终以句末标点结尾，避免这一行读起来像半句话。
func ensureSentenceEnd(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	switch s[len(s)-3:] {
	case "。", "！", "？":
		return s
	}
	return s + "。"
}

func buildNextStep(in DiagnoseInput, taskType string, primary *content.Archetype, contra Contradiction, claims []Claim) string {
	if taskType == content.TaskGeneric && in.HaveMaterial {
		if id := primaryClaimID(claims); id != "" {
			for _, c := range claims {
				if c.ID == id {
					return c.NextQuestion
				}
			}
		}
		if len(claims) > 0 {
			return "请补充一句：你的结论在什么条件下可能不成立？报告里有没有写到这个边界？"
		}
		return "请用自己的话说明：这份报告得出了什么结论？你依据报告里的哪一项结果？"
	}
	if contra.Detected {
		return "请先重新读一遍混淆矩阵：第 i 行第 j 列表示“真实是类别 i、却被预测为类别 j”的样本数。请指出你的解释与矩阵中哪几个数字不符，并写出正确读法。"
	}
	if primary != nil {
		return primary.NextStep
	}
	if id := primaryClaimID(claims); id != "" {
		for _, c := range claims {
			if c.ID == id {
				return c.NextQuestion
			}
		}
	}
	switch taskType {
	case content.TaskTraining:
		return "请从日志中分别写出：已经发生的事实、你的推断、以及仍然未知的信息，并给出一个能把这些原因区分开的检查方案。"
	case content.TaskArchitecture:
		return "请说明两个模型在结构上的具体差异，并列出你会记录哪些对照数据来判断性能差异的来源。"
	case content.TaskEvaluation:
		return "请说明训练集/验证集/测试集的分工与调参过程，并报告重复评估的均值或波动。"
	case content.TaskOptimization:
		return "请同时报告训练集与验证集指标，设计一个只改变单一因素的对照实验来验证改进。"
	case content.TaskDimReduction:
		return "请说明是否标准化、保留维数的依据，并用下游验证集结果验证降维效果。"
	case content.TaskSequence:
		return "请说明 padding mask、损失与指标的计算口径，并检查长度分布与截断的影响。"
	}
	if in.Metrics != nil {
		return "请挑一个召回率最低的类别，说明它被误判成了哪个类别，以及这种误判在实际任务中意味着什么。"
	}
	return "请补充一段说明：本次实验的结论是什么，它依据哪一个指标，在什么情况下该结论会不成立。"
}

// explanationQuotes 从学生解释中抽取可作为证据的原句。
func explanationQuotes(explanation string) ([]string, []string) {
	text := strings.TrimSpace(explanation)
	if text == "" {
		return nil, nil
	}
	splitter := regexp.MustCompile(`[。！？；\n!?;]+`)
	parts := splitter.Split(text, -1)
	var quotes, sources []string
	priority := []string{"准确率", "accuracy", "召回", "精确", "f1", "F1", "混淆矩阵", "对角线", "类别", "跑通", "报错", "error", "学会", "掌握"}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if containsAny(strings.ToLower(p), priority) || strings.ContainsAny(p, "0123456789") {
			quotes = append(quotes, "学生原话："+p)
			sources = append(sources, "学生输入")
		}
		if len(quotes) >= 4 {
			break
		}
	}
	if len(quotes) == 0 {
		q := []rune(text)
		if len(q) > 60 {
			q = q[:60]
		}
		quotes = append(quotes, "学生原话："+string(q))
		sources = append(sources, "学生输入")
	}
	return quotes, sources
}

// MatrixFacts 生成基于混淆矩阵的具体证据（全部来自程序计算）。
func MatrixFacts(m *MatrixMetrics) []string {
	if m == nil {
		return []string{}
	}
	facts := []string{fmt.Sprintf("由你提交的矩阵计算：总样本 %.0f 个，正确分类 %.0f 个，整体准确率 %.1f%%，宏平均 F1 %.3f，加权平均 F1 %.3f。",
		m.Total, m.Correct, m.Accuracy*100, m.MacroF1, m.WeightedF1)}
	for _, c := range m.Classes {
		if c.Support == 0 {
			continue
		}
		if c.Recall == 0 {
			dominant := dominantPrediction(m, c.Index)
			if dominant != "" {
				facts = append(facts, fmt.Sprintf("真实%s：%s 个样本，全部被预测为%s，召回率 0%%。", c.Label, trimNum(c.Support), dominant))
			} else {
				facts = append(facts, fmt.Sprintf("真实%s：%s 个样本，正确识别 0 个，召回率 0%%。", c.Label, trimNum(c.Support)))
			}
			continue
		}
		if c.Recall < 1 {
			facts = append(facts, fmt.Sprintf("真实%s：%s 个样本，正确识别 %s 个，召回率 %.1f%%。", c.Label, trimNum(c.Support), trimNum(c.TruePositive), c.Recall*100))
		}
	}
	if len(m.ZeroRecallClass) > 0 {
		facts = append(facts, fmt.Sprintf("召回率为 0 的类别：%s，即这些类别的样本没有被任何一次正确识别。", strings.Join(m.ZeroRecallClass, "、")))
	}
	return facts
}

func dominantPrediction(m *MatrixMetrics, row int) string {
	best, bestIdx := 0.0, -1
	for j, v := range m.Values[row] {
		if j == row {
			continue
		}
		if v > best {
			best, bestIdx = v, j
		}
	}
	if bestIdx < 0 {
		return ""
	}
	return m.Labels[bestIdx]
}

func containsAny(low string, words []string) bool {
	for _, w := range words {
		if w == "" {
			continue
		}
		if strings.Contains(low, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

func hasCategory(list []CategoryRef, code string) bool {
	for _, c := range list {
		if c.Code == code {
			return true
		}
	}
	return false
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return truncate(l, 120)
		}
	}
	return ""
}

// logFacts 从学生提交的运行日志中抽取带数值的行，作为可直接核查的证据。
// 只引用学生自己提交的内容，不补全、不推测任何数值。
func logFacts(log string) []string {
	out := []string{}
	for _, line := range strings.Split(log, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || !strings.ContainsAny(l, "0123456789") {
			continue
		}
		out = append(out, "运行日志："+truncate(l, 120))
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	head := strings.TrimSpace(lines[0])
	if len([]rune(head)) > 60 {
		head = string([]rune(head)[:60]) + "…"
	}
	return head
}

func trimNum(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

func nowISO() string { return timeNowISO() }

// NewHint 构造一条提示记录。
func NewHint(level int, content string, archetypeCode string, socratic, requested bool) models.Hint {
	return models.Hint{
		Level:              level,
		Content:            content,
		CreatedAt:          nowISO(),
		ArchetypeCode:      archetypeCode,
		Socratic:           socratic,
		RequestedByStudent: requested,
	}
}
