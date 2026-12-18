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
		maxSim, similarLabel, compared := transferSimilarity(state, usedTopics, examples, in.ReportContext)
		state.SimilarityMax = maxSim
		state.ComparedItems = compared
		if similarLabel != "" {
			state.DedupNote = fmt.Sprintf("与「%s」的最高字符二元组相似度为 %.2f，低于阈值 %.2f，判定为新题。",
				similarLabel, maxSim, content.SimilarityThreshold)
		} else {
			state.DedupNote = fmt.Sprintf("未发现可对比的历史题或示例情境，相似度检查阈值 %.2f。", content.SimilarityThreshold)
		}
		if maxSim >= content.SimilarityThreshold && attempt == 0 {
			retryHint = fmt.Sprintf("上一版与「%s」相似度达到 %.2f，超过阈值 %.2f；请更换完全不同的问题情境、对象与数据条件后重新生成。",
				similarLabel, maxSim, content.SimilarityThreshold)
			continue
		}
		if maxSim >= content.SimilarityThreshold {
			lastErr = fmt.Errorf("模型生成的迁移题与「%s」相似度过高：%.2f", similarLabel, maxSim)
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

func transferSimilarity(state TransferState, usedTopics, examples []string, reportContext string) (float64, string, []string) {
	fields := []string{state.Topic + " " + state.Scenario, state.Context, state.Question}
	type target struct {
		label string
		text  string
	}
	targets := make([]target, 0, len(usedTopics)+len(examples)+1)
	for i, t := range usedTopics {
		if strings.TrimSpace(t) != "" {
			targets = append(targets, target{label: fmt.Sprintf("历史题目 #%d", i+1), text: t})
		}
	}
	for i, t := range examples {
		if strings.TrimSpace(t) != "" {
			targets = append(targets, target{label: fmt.Sprintf("示例情境 #%d", i+1), text: t})
		}
	}
	if strings.TrimSpace(reportContext) != "" {
		targets = append(targets, target{label: "当前报告", text: truncate(reportContext, 1200)})
	}
	maxSim := 0.0
	maxLabel := ""
	compared := make([]string, 0, len(targets))
	seen := map[string]bool{}
	for _, tg := range targets {
		if seen[tg.label] {
			continue
		}
		seen[tg.label] = true
		compared = append(compared, tg.label)
		for _, field := range fields {
			if sim := content.Similarity(field, tg.text); sim > maxSim {
				maxSim = sim
				maxLabel = tg.label
			}
		}
	}
	if len(compared) > 12 {
		compared = compared[:12]
	}
	return maxSim, maxLabel, compared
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
		return out, nil
	},
	Validate: func(in transferScoreIn, out transferScoreOut) error {
		if len(out.Dimensions) != len(in.State.Rubric) {
			return fmt.Errorf("评分维度数量应为 %d，实际 %d", len(in.State.Rubric), len(out.Dimensions))
		}
		byCode := map[string]RubricDimRef{}
		for _, dim := range in.State.Rubric {
			byCode[dim.Code] = dim
		}
		seen := map[string]bool{}
		allowedNumbers := map[string]bool{}
		addNums := func(text string) {
			for _, n := range numberPatternLLM.FindAllString(text, -1) {
				allowedNumbers[n] = true
			}
		}
		addNums(in.State.Context)
		addNums(in.State.Question)
		addNums(in.State.AnswerRequirement)
		addNums(in.State.ReferenceAnswer)
		for _, s := range in.State.RequiredData {
			addNums(s)
		}
		for _, s := range in.State.ExpectedPoints {
			addNums(s)
		}
		addNums(in.Answer)
		for i := 0; i <= in.State.MaxScore; i++ {
			allowedNumbers[strconv.Itoa(i)] = true
		}
		for _, d := range out.Dimensions {
			code := strings.TrimSpace(d.Code)
			dim, ok := byCode[code]
			if !ok || seen[code] {
				return fmt.Errorf("评分维度代码无效或重复：%q", d.Code)
			}
			seen[code] = true
			if d.Score < 0 || d.Score > dim.MaxScore {
				return fmt.Errorf("维度 %s 分数 %d 超出 0—%d", code, d.Score, dim.MaxScore)
			}
			if strings.TrimSpace(d.Reason) == "" {
				return fmt.Errorf("维度 %s 缺少评分理由", code)
			}
			if bad, _ := ungroundedNumber(d.Reason, allowedNumbers); bad != "" {
				return fmt.Errorf("维度 %s 的评分理由引入了未提供的数值「%s」", code, bad)
			}
			quote := strings.TrimSpace(d.EvidenceQuote)
			if quote != "" && len([]rune(normalizeForMatch(quote))) >= 2 &&
				!strings.Contains(normalizeForMatch(in.Answer), normalizeForMatch(quote)) {
				return errors.New("评分理由引用的学生原话在答案中找不到")
			}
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
		byCode[strings.TrimSpace(d.Code)] = d
	}
	scored := state
	scored.Answer = answer
	scored.Answered = true
	scored.ScoredAt = nowISO()
	scored.Completed = false
	scored.RubricFeedback = make([]RubricFeedback, 0, len(state.Rubric))
	total := 0
	missing := []string{}
	for _, dim := range state.Rubric {
		d := byCode[dim.Code]
		total += d.Score
		if d.Score < dim.MaxScore {
			missing = append(missing, dim.Title)
		}
		scored.RubricFeedback = append(scored.RubricFeedback, RubricFeedback{
			Code: dim.Code, Title: dim.Title, Score: d.Score, MaxScore: dim.MaxScore,
			Reason: strings.TrimSpace(d.Reason), MatchedKeywords: []string{},
		})
	}
	scored.Score = total
	scored.ScoreLabel = fmt.Sprintf("%d / %d", total, state.MaxScore)
	scored.MissingPoints = cleanStrings(out.MissingPoints)
	if len(scored.MissingPoints) == 0 {
		scored.MissingPoints = missing
	}
	scored.ScoreSummary = strings.TrimSpace(out.Summary)
	scored.MatchedKeywords = []string{}
	scored.ScoringSource = "llm"
	scored.Disclaimer = transferLLMScoringDisclaimer
	scored = RevealReference(scored)
	return scored, nil
}
