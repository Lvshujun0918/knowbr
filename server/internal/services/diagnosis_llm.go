package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"knowbr/server/internal/content"
)

type diagnosisAnalyzeIn struct {
	Base         Diagnosis
	Input        DiagnoseInput
	EvidenceText string
	Facts        string
}

type diagnosisLLMClaim struct {
	Quote            string   `json:"quote"`
	KnowledgePoint   string   `json:"knowledgePoint"`
	Status           string   `json:"status"`
	Judgment         string   `json:"judgment"`
	Reason           string   `json:"reason"`
	Evidence         string   `json:"evidence"`
	EvidenceBoundary string   `json:"evidenceBoundary"`
	NextQuestion     string   `json:"nextQuestion"`
	Signals          []string `json:"signals"`
}

type diagnosisAnalyzeOut struct {
	MainIssue           string              `json:"mainIssue"`
	Reasoning           string              `json:"reasoning"`
	NextStep            string              `json:"nextStep"`
	TeacherIntervention bool                `json:"teacherIntervention"`
	TeacherReason       string              `json:"teacherReason"`
	Categories          []string            `json:"categories"`
	PrimaryCategory     string              `json:"primaryCategory"`
	Claims              []diagnosisLLMClaim `json:"claims"`
}

var diagnosisAnalyzeCapability = CapabilitySpec[diagnosisAnalyzeIn, diagnosisAnalyzeOut]{
	Name: "diagnosis.analyze", PromptID: PromptDiagnosisAnalyze, PromptVersion: PromptVersionV1, Timeout: 25 * time.Second,
	SessionID: func(in diagnosisAnalyzeIn) string { return in.Base.TaskType },
	BuildVars: func(in diagnosisAnalyzeIn) map[string]any {
		return map[string]any{
			"Facts":        in.Facts,
			"EvidenceCard": in.EvidenceText,
			"Explanation":  truncate(in.Input.Explanation, 1200),
			"TaskType":     content.TaskTypeLabel(in.Base.TaskType),
			"Categories":   diagnosisCategoryOptions(),
		}
	},
	Parse: func(raw string) (diagnosisAnalyzeOut, error) {
		var out diagnosisAnalyzeOut
		if err := unmarshalJSONBlock(raw, &out); err != nil {
			return diagnosisAnalyzeOut{}, fmt.Errorf("诊断核对结果不是有效 JSON：%w", err)
		}
		return out, nil
	},
	Validate: func(in diagnosisAnalyzeIn, out diagnosisAnalyzeOut) error {
		if strings.TrimSpace(out.MainIssue) == "" || strings.TrimSpace(out.Reasoning) == "" || strings.TrimSpace(out.NextStep) == "" {
			return errors.New("诊断缺少主要问题、理由或下一步建议")
		}
		if len(out.Claims) == 0 {
			return errors.New("诊断没有给出逐条学生主张核对")
		}
		allowed := diagnosisAllowedNumbers(in.Base, in.Input)
		for _, text := range []string{out.MainIssue, out.Reasoning, out.NextStep, out.TeacherReason} {
			if bad, _ := ungroundedNumber(text, allowed); bad != "" {
				return fmt.Errorf("诊断输出引入了未提供的数值「%s」", bad)
			}
		}
		for _, cl := range out.Claims {
			if !validClaimStatus(strings.TrimSpace(cl.Status)) {
				return fmt.Errorf("主张状态不在枚举内：%s", cl.Status)
			}
			if strings.TrimSpace(cl.Quote) == "" || strings.TrimSpace(cl.Judgment) == "" || strings.TrimSpace(cl.KnowledgePoint) == "" {
				return errors.New("逐条主张缺少原话、知识点或判断")
			}
			if !quoteInSource(cl.Quote, in.Input.Explanation) && !quoteInSource(cl.Quote, in.Input.Question) {
				return fmt.Errorf("主张原话「%s」不在学生解释中", truncate(cl.Quote, 30))
			}
			for _, text := range []string{cl.Judgment, cl.Reason, cl.Evidence, cl.EvidenceBoundary, cl.NextQuestion} {
				if bad, _ := ungroundedNumber(text, allowed); bad != "" {
					return fmt.Errorf("主张判断引入了未提供的数值「%s」", bad)
				}
			}
		}
		return nil
	},
}

func validClaimStatus(status string) bool {
	switch status {
	case ClaimMastered, ClaimPartial, ClaimError, ClaimInsufficient, ClaimNotMentioned, ClaimNotApplicable:
		return true
	}
	return false
}

func diagnosisCategoryOptions() string {
	parts := make([]string, 0, len(content.Categories))
	for _, c := range content.Categories {
		parts = append(parts, c.Code+"："+c.Label)
	}
	return strings.Join(parts, "；")
}

func validCategoryCode(code string) bool {
	for _, c := range content.Categories {
		if c.Code == code {
			return true
		}
	}
	return false
}

// diagnosisAllowedNumbers 汇总学生材料、报告证据与规则诊断里的全部数字，限制模型引用。
func diagnosisAllowedNumbers(base Diagnosis, in DiagnoseInput) map[string]bool {
	allowed := allowedNumbers(base, in)
	texts := []string{
		in.Explanation, in.Question, in.ExperimentGoal, in.DatasetDescription,
		in.MetricsText, in.ExecutionLog, in.CodeSnippet,
		base.MainIssue, base.Reasoning, base.NextStep, base.TeacherReason,
	}
	for _, line := range base.Evidence {
		texts = append(texts, line)
	}
	for _, cl := range base.Claims {
		texts = append(texts, cl.Quote, cl.Judgment, cl.Reason, cl.Evidence, cl.EvidenceBoundary, cl.NextQuestion)
	}
	if in.Evidence != nil {
		texts = append(texts, in.Evidence.Goal, in.Evidence.CoreClaim, in.Evidence.Method, in.Evidence.Data)
		texts = append(texts, in.Evidence.NumericFacts...)
		for _, kr := range in.Evidence.KeyResults {
			texts = append(texts, kr.Label, kr.Value, kr.Quote)
		}
		for _, cl := range in.Evidence.Claims {
			texts = append(texts, cl.Text, cl.Quote)
		}
	}
	for _, text := range texts {
		for _, n := range numberPatternLLM.FindAllString(text, -1) {
			allowed[n] = true
		}
	}
	return allowed
}

// AnalyzeDiagnosisWithLLM 让大模型基于证据卡锚点重新核对学生主张、主要问题与下一步建议；
// 任务类型、完整性、程序指标与规则命中保留规则基线，输出经过枚举、原话与数字校验。
func AnalyzeDiagnosisWithLLM(ctx context.Context, c *LLMClient, base Diagnosis, in DiagnoseInput) (Diagnosis, error) {
	if c == nil || !c.Available() {
		return base, errors.New("未配置大模型 API Key")
	}
	evidenceText := "（本次材料未提供报告证据卡）"
	if in.Evidence != nil {
		evidenceText = EvidenceCardPromptText(*in.Evidence)
	}
	facts := strings.Builder{}
	fmt.Fprintf(&facts, "规则基线任务类型：%s\n", content.TaskTypeLabel(base.TaskType))
	fmt.Fprintf(&facts, "规则基线主要问题：%s\n", base.MainIssue)
	fmt.Fprintf(&facts, "材料完整性：%s\n", strings.Join(base.Completeness.Missing, "、"))
	if len(base.Claims) > 0 {
		facts.WriteString("规则基线主张（仅作参考）：\n")
		for i, cl := range base.Claims {
			if i >= 6 {
				break
			}
			fmt.Fprintf(&facts, "- [%s] %s｜%s\n", cl.KnowledgePoint, cl.Quote, cl.Judgment)
		}
	}
	if strings.TrimSpace(in.ExecutionLog) != "" {
		fmt.Fprintf(&facts, "学生运行日志摘录：%s\n", truncate(in.ExecutionLog, 800))
	}
	out, err := ExecuteCapability(ctx, c, diagnosisAnalyzeCapability, diagnosisAnalyzeIn{
		Base: base, Input: in, EvidenceText: evidenceText, Facts: strings.TrimSpace(facts.String()),
	})
	if err != nil {
		return base, err
	}
	diag := base
	diag.MainIssue = truncate(strings.TrimSpace(out.MainIssue), 240)
	diag.Reasoning = strings.TrimSpace(out.Reasoning)
	diag.NextStep = strings.TrimSpace(out.NextStep)

	claims := make([]Claim, 0, len(out.Claims))
	for i, cl := range out.Claims {
		status := strings.TrimSpace(cl.Status)
		quote := strings.TrimSpace(cl.Quote)
		if !validClaimStatus(status) || quote == "" || strings.TrimSpace(cl.Judgment) == "" {
			continue
		}
		claim := Claim{
			ID:               fmt.Sprintf("llm-c%d", i+1),
			Quote:            truncate(quote, 240),
			KnowledgePoint:   truncate(strings.TrimSpace(cl.KnowledgePoint), 60),
			TaskType:         base.TaskType,
			Status:           status,
			StatusLabel:      ClaimStatusLabel(status),
			Judgment:         truncate(strings.TrimSpace(cl.Judgment), 240),
			Reason:           truncate(strings.TrimSpace(cl.Reason), 360),
			Evidence:         truncate(strings.TrimSpace(cl.Evidence), 320),
			EvidenceBoundary: truncate(strings.TrimSpace(cl.EvidenceBoundary), 240),
			NextQuestion:     truncate(strings.TrimSpace(cl.NextQuestion), 240),
			Signals:          cl.Signals,
		}
		if claim.KnowledgePoint == "" {
			claim.KnowledgePoint = "当前任务的关键判断"
		}
		if claim.Reason == "" {
			claim.Reason = claim.Judgment
		}
		if claim.EvidenceBoundary == "" {
			claim.EvidenceBoundary = "结论只基于当前提交的材料；补充证据后需要重新核对。"
		}
		claims = append(claims, claim)
	}
	if len(claims) == 0 {
		return base, errors.New("模型给出的主张核对均未通过校验")
	}
	diag.Claims = claims
	diag.PrimaryClaimID = primaryClaimID(claims)
	diag.Knowledge = BuildKnowledge(base.TaskType, claims)
	diag.MasteryStatus = judgeMasteryFromClaims(claims)
	if base.Contradiction.Detected {
		diag.MasteryStatus = MasteryNotShown
	}
	diag.MasteryLabel = MasteryLabel(diag.MasteryStatus)

	if len(out.Categories) > 0 {
		cats := make([]CategoryRef, 0, len(out.Categories))
		seen := map[string]bool{}
		for _, code := range out.Categories {
			code = strings.TrimSpace(code)
			if !validCategoryCode(code) || seen[code] {
				continue
			}
			seen[code] = true
			cats = append(cats, CategoryRef{Code: code, Label: content.CategoryLabel(code)})
		}
		if len(cats) > 0 {
			diag.Categories = cats
			primary := strings.TrimSpace(out.PrimaryCategory)
			if !validCategoryCode(primary) || !seen[primary] {
				primary = cats[0].Code
			}
			diag.PrimaryCategory = primary
			diag.PrimaryCategoryName = content.CategoryLabel(primary)
		}
	}
	if out.TeacherIntervention {
		diag.TeacherIntervention = true
		if reason := strings.TrimSpace(out.TeacherReason); reason != "" {
			diag.TeacherReason = truncate(reason, 240)
		} else if strings.TrimSpace(diag.TeacherReason) == "" {
			diag.TeacherReason = "大模型核对发现学生当前解释存在需要教师关注的误解或证据缺口。"
		}
	}
	diag.LLMUsed = true
	diag.Source = "llm"
	diag.LLMNote = "主要问题、逐条主张、类别与下一步由大模型基于报告证据锚点核对；任务类型、完整性检查与程序指标仍来自规则与程序计算。"
	return diag, nil
}
