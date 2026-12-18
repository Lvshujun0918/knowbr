package services

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"knowbr/server/internal/content"
)

const (
	transferLLMDisclaimer        = "本题由大模型生成；评分仅代表本次演示任务的反馈，不等同于正式考试成绩。"
	transferLLMScoringDisclaimer = "评分由大模型按评分维度给出；仅代表本次演示任务的反馈，不等同于正式考试成绩或经过验证的心理测量。"
	transferLLMGenerationNote    = "本题由大模型根据当前任务类型、尚未解决的知识点与报告证据生成；参考答案与评分维度保存在服务端，作答后才会显示。"
	transferLLMMaxScore          = 6
)

type transferRubricLLM struct {
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	MaxScore int      `json:"maxScore"`
	Keywords []string `json:"keywords"`
}

type transferGenerateOut struct {
	TaskType          string              `json:"taskType"`
	Topic             string              `json:"topic"`
	Scenario          string              `json:"scenario"`
	KnowledgePoint    string              `json:"knowledgePoint"`
	Context           string              `json:"context"`
	Question          string              `json:"question"`
	RequiredData      []string            `json:"requiredData"`
	AnswerRequirement string              `json:"answerRequirement"`
	MaxScore          int                 `json:"maxScore"`
	Rubric            []transferRubricLLM `json:"rubric"`
	ReferenceAnswer   string              `json:"referenceAnswer"`
	ExpectedPoints    []string            `json:"expectedPoints"`
	SelectionReason   string              `json:"selectionReason"`
	GenerationNote    string              `json:"generationNote"`
}

type transferGenerateIn struct {
	TaskType       string
	TaskTypeLabel  string
	FocusPoints    string
	MasteredPoints string
	UsedTopics     string
	ExampleTexts   string
	ReportContext  string
	RetryHint      string
}

var transferGenerateCapability = CapabilitySpec[transferGenerateIn, transferGenerateOut]{
	Name: "transfer.generate", PromptID: PromptTransferGenerate, PromptVersion: PromptVersionV1, Timeout: 35 * time.Second,
	StreamFields: transferGenerateStreamField,
	BuildVars: func(in transferGenerateIn) map[string]any {
		return map[string]any{
			"TaskTypeCode":   in.TaskType,
			"TaskTypeLabel":  content.TaskTypeLabel(in.TaskType),
			"FocusPoints":    in.FocusPoints,
			"MasteredPoints": in.MasteredPoints,
			"UsedTopics":     in.UsedTopics,
			"ExampleTexts":   in.ExampleTexts,
			"ReportContext":  in.ReportContext,
			"RetryHint":      in.RetryHint,
			"MaxScore":       transferLLMMaxScore,
		}
	},
	Parse: func(raw string) (transferGenerateOut, error) {
		var out transferGenerateOut
		if err := unmarshalJSONBlock(raw, &out); err != nil {
			return transferGenerateOut{}, fmt.Errorf("迁移题生成结果不是有效 JSON：%w", err)
		}
		out.TaskType = normalizeTaskTypeCode(out.TaskType)
		for i := range out.Rubric {
			out.Rubric[i].Code = strings.ToLower(strings.TrimSpace(out.Rubric[i].Code))
		}
		return out, nil
	},
	Validate: func(in transferGenerateIn, out transferGenerateOut) error {
		if strings.TrimSpace(out.TaskType) != in.TaskType {
			return fmt.Errorf("迁移题任务类型应为 %s，实际 %s", in.TaskType, out.TaskType)
		}
		for name, val := range map[string]string{
			"topic": out.Topic, "scenario": out.Scenario, "knowledgePoint": out.KnowledgePoint,
			"context": out.Context, "question": out.Question, "answerRequirement": out.AnswerRequirement,
			"referenceAnswer": out.ReferenceAnswer,
		} {
			if strings.TrimSpace(val) == "" {
				return fmt.Errorf("迁移题缺少 %s", name)
			}
		}
		if len([]rune(out.Context)) > 900 || len([]rune(out.Question)) > 500 || len([]rune(out.ReferenceAnswer)) > 1200 {
			return errors.New("迁移题题干或参考答案过长")
		}
		if len(cleanStrings(out.RequiredData)) == 0 || len(cleanStrings(out.ExpectedPoints)) < 2 {
			return errors.New("迁移题必须给出作答所需数据与至少两条期望要点")
		}
		maxScore := out.MaxScore
		if maxScore == 0 {
			maxScore = transferLLMMaxScore
		}
		if maxScore != transferLLMMaxScore {
			return fmt.Errorf("迁移题总分应为 %d，实际 %d", transferLLMMaxScore, maxScore)
		}
		if len(out.Rubric) < 2 || len(out.Rubric) > 4 {
			return fmt.Errorf("评分维度应为 2—4 个，实际 %d 个", len(out.Rubric))
		}
		seen := map[string]bool{}
		sum := 0
		for _, dim := range out.Rubric {
			code := strings.TrimSpace(dim.Code)
			if !evidenceCodePattern.MatchString(code) || seen[code] {
				return fmt.Errorf("评分维度代码无效或重复：%q", dim.Code)
			}
			seen[code] = true
			if strings.TrimSpace(dim.Title) == "" || dim.MaxScore < 1 || dim.MaxScore > 4 {
				return fmt.Errorf("评分维度 %s 的标题或分值不合法", code)
			}
			if len(cleanStrings(dim.Keywords)) == 0 {
				return fmt.Errorf("评分维度 %s 缺少兜底评分要点词", code)
			}
			sum += dim.MaxScore
		}
		if sum != maxScore {
			return fmt.Errorf("各维度分值之和应为 %d，实际 %d", maxScore, sum)
		}
		if len(out.ReferenceAnswer) > 20 && strings.Contains(out.Question, out.ReferenceAnswer) {
			return errors.New("题干不能直接包含完整参考答案")
		}
		return nil
	},
}

// normalizeTaskTypeCode 容忍模型把任务类型写成中文标签、大小写或连字符变体。
func normalizeTaskTypeCode(raw string) string {
	val := strings.TrimSpace(raw)
	s := strings.ToLower(val)
	s = strings.NewReplacer("-", "_", " ", "_").Replace(s)
	if s == content.TaskGeneric {
		return s
	}
	if _, ok := content.TaskTypeByCode(s); ok {
		return s
	}
	for _, t := range content.TaskTypes {
		if val != "" && (val == t.Label || strings.Contains(val, t.Label)) {
			return t.Code
		}
	}
	if strings.Contains(val, "通用") {
		return content.TaskGeneric
	}
	return val
}

func joinOrNone(list []string) string {
	cleaned := cleanStrings(list)
	if len(cleaned) == 0 {
		return "（无）"
	}
	return strings.Join(cleaned, "；")
}

// GenerateTransferWithLLM 让大模型按任务类型与薄弱点生成迁移题，保留题目去重、分值与
// 维度结构校验；相似度过高时重试一次，仍失败则由调用方回退规则题库。
func GenerateTransferWithLLM(ctx context.Context, c *LLMClient, in GenerateInput) (TransferState, error) {
	if c == nil || !c.Available() {
		return TransferState{}, errors.New("未配置大模型 API Key")
	}
	usedTopics := append([]string{}, in.UsedTopics...)
	if len(usedTopics) == 0 {
		usedTopics = []string{}
	}
	examples := append([]string{}, in.ExampleTexts...)
	var lastErr error
	retryHint := ""
	for attempt := 0; attempt < 2; attempt++ {
		genIn := transferGenerateIn{
			TaskType: in.TaskType, TaskTypeLabel: content.TaskTypeLabel(in.TaskType),
			FocusPoints: joinOrNone(in.FocusPoints), MasteredPoints: joinOrNone(in.MasteredPoints),
			UsedTopics: joinOrNone(usedTopics), ExampleTexts: joinOrNone(examples),
			ReportContext: truncate(in.ReportContext, 1800), RetryHint: retryHint,
		}
		out, err := ExecuteCapability(ctx, c, transferGenerateCapability, genIn)
		if err != nil {
			lastErr = err
			continue
		}
		state := transferStateFromLLM(in.TaskType, out)
		sim := transferSimilarity(state, usedTopics, examples, in.ReportContext)
		state.SimilarityMax = sim.Max
		state.ComparedItems = sim.Compared
		if sim.Label != "" {
			state.DedupNote = fmt.Sprintf("与「%s」的最高字符二元组相似度为 %.2f，未达到判重阈值，判定为新题。", sim.Label, sim.Max)
		} else {
			state.DedupNote = fmt.Sprintf("未发现可对比的历史题或示例情境，相似度检查阈值 %.2f。", content.SimilarityThreshold)
		}
		if sim.Blocking && attempt == 0 {
			retryHint = fmt.Sprintf("上一版与「%s」相似度达到 %.2f，超过判重阈值；请更换完全不同的问题情境、对象与数据条件后重新生成。",
				sim.BlockLabel, sim.BlockSim)
			continue
		}
		if sim.Blocking {
			lastErr = fmt.Errorf("模型生成的迁移题与「%s」相似度过高：%.2f", sim.BlockLabel, sim.BlockSim)
			continue
		}
		return state, nil
	}
	if lastErr == nil {
		lastErr = errors.New("模型未生成可用的迁移题")
	}
	return TransferState{}, lastErr
}

func transferStateFromLLM(taskType string, out transferGenerateOut) TransferState {
	rubric := make([]RubricDimRef, 0, len(out.Rubric))
	for _, dim := range out.Rubric {
		rubric = append(rubric, RubricDimRef{
			Code: strings.TrimSpace(dim.Code), Title: strings.TrimSpace(dim.Title),
			MaxScore: dim.MaxScore, Keywords: cleanStrings(dim.Keywords),
		})
	}
	maxScore := out.MaxScore
	if maxScore == 0 {
		maxScore = transferLLMMaxScore
	}
	generationNote := strings.TrimSpace(out.GenerationNote)
	if generationNote == "" {
		generationNote = transferLLMGenerationNote
	}
	selection := strings.TrimSpace(out.SelectionReason)
	if selection == "" {
		selection = fmt.Sprintf("按任务类型「%s」与当前薄弱点生成新情境题，并避开历史题目与示例情境。", content.TaskTypeLabel(taskType))
	}
	return TransferState{
		ItemID:            "LLM-" + uuid.NewString(),
		Topic:             truncate(strings.TrimSpace(out.Topic), 80),
		Scenario:          truncate(strings.TrimSpace(out.Scenario), 80),
		KnowledgePoint:    truncate(strings.TrimSpace(out.KnowledgePoint), 80),
		TaskType:          taskType,
		TaskTypeLabel:     content.TaskTypeLabel(taskType),
		Context:           strings.TrimSpace(out.Context),
		Question:          strings.TrimSpace(out.Question),
		RequiredData:      nonNil(cleanStrings(out.RequiredData)),
		AnswerRequirement: strings.TrimSpace(out.AnswerRequirement),
		MaxScore:          maxScore,
		Rubric:            rubric,
		ScoreLabel:        fmt.Sprintf("0 / %d", maxScore),
		ReferenceAnswer:   strings.TrimSpace(out.ReferenceAnswer),
		ExpectedPoints:    nonNil(cleanStrings(out.ExpectedPoints)),
		Disclaimer:        transferLLMDisclaimer,
		GenerationNote:    generationNote,
		Source:            content.SourceLLMGenerated,
		SourceLabel:       transferSourceLabel(content.SourceLLMGenerated),
		SelectionReason:   selection,
		RubricFeedback:    []RubricFeedback{},
		MatchedKeywords:   []string{},
		MissingPoints:     []string{},
		ScoringSource:     "",
	}
}

type transferSimilarityResult struct {
	Max        float64
	Label      string
	Compared   []string
	Blocking   bool
	BlockSim   float64
	BlockLabel string
}

func transferSimilarity(state TransferState, usedTopics, examples []string, reportContext string) transferSimilarityResult {
	fields := []string{state.Topic + " " + state.Scenario, state.Context, state.Question}
	type target struct {
		label     string
		text      string
		threshold float64
	}
	targets := make([]target, 0, len(usedTopics)+len(examples)+1)
	for i, t := range usedTopics {
		if strings.TrimSpace(t) != "" {
			targets = append(targets, target{label: fmt.Sprintf("历史题目 #%d", i+1), text: t, threshold: content.SimilarityThreshold})
		}
	}
	for i, t := range examples {
		if strings.TrimSpace(t) != "" {
			targets = append(targets, target{label: fmt.Sprintf("示例情境 #%d", i+1), text: t, threshold: content.SimilarityThreshold})
		}
	}
	if strings.TrimSpace(reportContext) != "" {
		// 报告本身不是历史题目：迁移题本来就围绕同一实验，使用更高的判重阈值避免误杀。
		targets = append(targets, target{label: "当前报告", text: truncate(reportContext, 1200), threshold: content.SimilarityThreshold + 0.2})
	}
	result := transferSimilarityResult{}
	compared := make([]string, 0, len(targets))
	seen := map[string]bool{}
	for _, tg := range targets {
		if seen[tg.label] {
			continue
		}
		seen[tg.label] = true
		compared = append(compared, tg.label)
		for _, field := range fields {
			sim := content.Similarity(field, tg.text)
			if sim > result.Max {
				result.Max = sim
				result.Label = tg.label
			}
			if sim >= tg.threshold && sim > result.BlockSim {
				result.Blocking = true
				result.BlockSim = sim
				result.BlockLabel = tg.label
			}
		}
	}
	if len(compared) > 12 {
		compared = compared[:12]
	}
	result.Compared = compared
	return result
}

type transferScoreDimensionOut struct {
	Code          string `json:"code"`
	Score         int    `json:"score"`
	Reason        string `json:"reason"`
	EvidenceQuote string `json:"evidenceQuote"`
}

type transferScoreOut struct {
	Dimensions    []transferScoreDimensionOut `json:"dimensions"`
	MissingPoints []string                    `json:"missingPoints"`
	Summary       string                      `json:"summary"`
}

type transferScoreIn struct {
	State  TransferState
	Answer string
}

var transferScoreCapability = CapabilitySpec[transferScoreIn, transferScoreOut]{
	Name: "transfer.score", PromptID: PromptTransferScore, PromptVersion: PromptVersionV1, Timeout: 25 * time.Second,
	StreamFields: transferScoreStreamField,
	BuildVars: func(in transferScoreIn) map[string]any {
		return map[string]any{
			"TaskType":          content.TaskTypeLabel(in.State.TaskType),
			"KnowledgePoint":    in.State.KnowledgePoint,
			"Context":           in.State.Context,
			"Question":          in.State.Question,
			"RequiredData":      joinOrNone(in.State.RequiredData),
			"AnswerRequirement": in.State.AnswerRequirement,
			"Rubric":            transferRubricFacts(in.State.Rubric),
			"ReferenceAnswer":   in.State.ReferenceAnswer,
			"ExpectedPoints":    joinOrNone(in.State.ExpectedPoints),
			"StudentAnswer":     truncate(in.Answer, 1800),
			"MaxScore":          in.State.MaxScore,
		}
	},
	Parse: func(raw string) (transferScoreOut, error) {
		var out transferScoreOut
		if err := unmarshalJSONBlock(raw, &out); err != nil {
			return transferScoreOut{}, fmt.Errorf("迁移题评分结果不是有效 JSON：%w", err)
		}
		for i := range out.Dimensions {
			out.Dimensions[i].Code = strings.ToLower(strings.TrimSpace(out.Dimensions[i].Code))
		}
		return out, nil
	},
	Validate: func(in transferScoreIn, out transferScoreOut) error {
		if len(out.Dimensions) == 0 {
			return errors.New("评分结果没有维度得分")
		}
		byCode := map[string]RubricDimRef{}
		for _, dim := range in.State.Rubric {
			byCode[strings.ToLower(strings.TrimSpace(dim.Code))] = dim
		}
		seen := map[string]bool{}
		allowedNumbers := map[string]bool{}
		texts := []string{
			in.State.Topic, in.State.Scenario, in.State.KnowledgePoint, in.State.TaskTypeLabel,
			in.State.Context, in.State.Question, in.State.AnswerRequirement, in.State.ReferenceAnswer, in.Answer,
		}
		texts = append(texts, in.State.RequiredData...)
		texts = append(texts, in.State.ExpectedPoints...)
		for _, dim := range in.State.Rubric {
			texts = append(texts, dim.Title, dim.Code)
			texts = append(texts, dim.Keywords...)
		}
		addTextNumberVariants(allowedNumbers, texts...)
		for i := 0; i <= in.State.MaxScore; i++ {
			allowedNumbers[strconv.Itoa(i)] = true
		}
		validDims := 0
		for _, d := range out.Dimensions {
			code := strings.TrimSpace(d.Code)
			dim, ok := byCode[code]
			if !ok || seen[code] {
				// 忽略模型多写的未知/重复维度，缺失维度由规则要点词兜底补齐。
				continue
			}
			seen[code] = true
			validDims++
			if d.Score < 0 || d.Score > dim.MaxScore {
				return fmt.Errorf("维度 %s 分数 %d 超出 0—%d", code, d.Score, dim.MaxScore)
			}
			if bad, _ := ungroundedNumber(d.Reason, allowedNumbers); bad != "" {
				return fmt.Errorf("维度 %s 的评分理由引入了未提供的数值「%s」", code, bad)
			}
		}
		if validDims == 0 {
			return errors.New("评分结果没有可识别的评分维度")
		}
		if bad, _ := ungroundedNumber(out.Summary, allowedNumbers); bad != "" {
			return fmt.Errorf("评分总结引入了未提供的数值「%s」", bad)
		}
		return nil
	},
}

func transferRubricFacts(rubric []RubricDimRef) string {
	var b strings.Builder
	for _, dim := range rubric {
		fmt.Fprintf(&b, "- code=%s｜%s｜满分 %d\n", dim.Code, dim.Title, dim.MaxScore)
	}
	return strings.TrimSpace(b.String())
}

// ScoreTransferStateWithLLM 让大模型按题目评分维度与学生答案逐维给分，并校验维度、分值、
// 学生原话与数字来源；失败时调用方用 ScoreTransferState 的规则兜底。
func ScoreTransferStateWithLLM(ctx context.Context, c *LLMClient, state TransferState, answer string) (TransferState, error) {
	if c == nil || !c.Available() {
		return state, errors.New("未配置大模型 API Key")
	}
	out, err := ExecuteCapability(ctx, c, transferScoreCapability, transferScoreIn{State: state, Answer: answer})
	if err != nil {
		return state, err
	}
	byCode := map[string]transferScoreDimensionOut{}
	for _, d := range out.Dimensions {
		code := strings.ToLower(strings.TrimSpace(d.Code))
		if _, exists := byCode[code]; !exists {
			byCode[code] = d
		}
	}
	scored := state
	scored.Answer = answer
	scored.Answered = true
	scored.ScoredAt = nowISO()
	scored.Completed = false
	scored.RubricFeedback = make([]RubricFeedback, 0, len(state.Rubric))
	total := 0
	missing := []string{}
	matchedAll := []string{}
	for _, dim := range state.Rubric {
		d, ok := byCode[strings.ToLower(strings.TrimSpace(dim.Code))]
		score := 0
		reason := ""
		matched := []string{}
		if ok {
			score = d.Score
			if score < 0 {
				score = 0
			}
			if score > dim.MaxScore {
				score = dim.MaxScore
			}
			reason = strings.TrimSpace(d.Reason)
		} else {
			// 模型漏掉某个维度时，用该维度的要点词做确定性兜底评分，避免整题回退评分。
			low := strings.ToLower(answer)
			for _, kw := range dim.Keywords {
				kw = strings.TrimSpace(kw)
				if kw != "" && strings.Contains(low, strings.ToLower(kw)) {
					score++
					matched = append(matched, kw)
				}
			}
			if score > dim.MaxScore {
				score = dim.MaxScore
			}
			if score >= dim.MaxScore {
				reason = "覆盖了该维度的全部评分要点。"
			} else if score > 0 {
				reason = "覆盖了部分评分要点：" + strings.Join(dedupe(matched), "、") + "。"
			} else {
				reason = "未覆盖该维度的评分要点。"
			}
		}
		if reason == "" {
			reason = "依据该维度要点给出评分。"
		}
		total += score
		if score < dim.MaxScore {
			missing = append(missing, dim.Title)
		}
		matchedAll = append(matchedAll, matched...)
		scored.RubricFeedback = append(scored.RubricFeedback, RubricFeedback{
			Code: dim.Code, Title: dim.Title, Score: score, MaxScore: dim.MaxScore,
			Reason: reason, MatchedKeywords: nonNil(matched),
		})
	}
	scored.Score = total
	scored.ScoreLabel = fmt.Sprintf("%d / %d", total, state.MaxScore)
	scored.MissingPoints = cleanStrings(out.MissingPoints)
	if len(scored.MissingPoints) == 0 {
		scored.MissingPoints = missing
	}
	scored.ScoreSummary = strings.TrimSpace(out.Summary)
	if scored.ScoreSummary == "" {
		scored.ScoreSummary = fmt.Sprintf("本次得分 %d / %d，具体反馈见各维度。", total, state.MaxScore)
	}
	scored.MatchedKeywords = nonNil(dedupe(matchedAll))
	scored.ScoringSource = "llm"
	scored.Disclaimer = transferLLMScoringDisclaimer
	scored = RevealReference(scored)
	return scored, nil
}
