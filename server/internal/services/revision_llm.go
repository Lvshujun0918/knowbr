package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

type revisionAssessIn struct {
	Req      RevisionRequest
	Base     RevisionResult
	Evidence string
	Facts    string
}

type revisionAssessOut struct {
	Progress            string   `json:"progress"`
	Feedback            string   `json:"feedback"`
	Points              []string `json:"points"`
	AddedPoints         []string `json:"addedPoints"`
	StillMissing        []string `json:"stillMissing"`
	TeacherIntervention bool     `json:"teacherIntervention"`
	TeacherReason       string   `json:"teacherReason"`
}

var revisionAssessCapability = CapabilitySpec[revisionAssessIn, revisionAssessOut]{
	Name: "revision.assess", PromptID: PromptRevisionAssess, PromptVersion: PromptVersionV1, Timeout: 25 * time.Second,
	BuildVars: func(in revisionAssessIn) map[string]any {
		return map[string]any{
			"TaskType":         content.TaskTypeLabel(revisionTaskType(in.Req)),
			"Initial":          truncate(in.Req.InitialExplanation, 900),
			"Revision":         truncate(in.Req.Content, 1200),
			"Previous":         revisionPreviousFacts(in.Req),
			"Diagnosis":        in.Facts,
			"EvidenceCard":     in.Evidence,
			"RuleFeedback":     truncate(in.Base.Revision.Feedback, 500),
			"NoProgressRounds": in.Req.State.NoProgressRounds,
			"MaxPoints":        5,
		}
	},
	Parse: func(raw string) (revisionAssessOut, error) {
		var out revisionAssessOut
		if err := unmarshalJSONBlock(raw, &out); err != nil {
			return revisionAssessOut{}, fmt.Errorf("修正分析结果不是有效 JSON：%w", err)
		}
		out.Progress = strings.ToLower(strings.TrimSpace(out.Progress))
		return out, nil
	},
	Validate: func(in revisionAssessIn, out revisionAssessOut) error {
		switch out.Progress {
		case "improved", "partial", "none":
		default:
			return fmt.Errorf("修正进度只能是 improved、partial 或 none，实际 %q", out.Progress)
		}
		feedback := strings.TrimSpace(out.Feedback)
		if feedback == "" {
			return errors.New("修正反馈不能为空")
		}
		if len([]rune(feedback)) > 700 {
			return errors.New("修正反馈过长，请控制在 700 字以内")
		}
		allowed := revisionAllowedNumbers(in.Req)
		for _, text := range append([]string{feedback, out.TeacherReason}, append(out.Points, append(out.AddedPoints, out.StillMissing...)...)...) {
			if bad, _ := ungroundedNumber(text, allowed); bad != "" {
				return fmt.Errorf("修正反馈引入了未提供的数值「%s」", bad)
			}
		}
		if out.Progress == "improved" && len(cleanStrings(out.AddedPoints)) == 0 && len(cleanStrings(out.Points)) == 0 {
			return errors.New("标记为有进展时必须说明新增证据要点")
		}
		return nil
	},
}

func revisionTaskType(req RevisionRequest) string {
	if req.TaskType != "" {
		return req.TaskType
	}
	return req.Diagnosis.TaskType
}

func revisionPreviousFacts(req RevisionRequest) string {
	if len(req.Previous) == 0 {
		return "（这是学生第一次提交修正解释）"
	}
	var b strings.Builder
	for i, rev := range req.Previous {
		if i >= 3 {
			break
		}
		fmt.Fprintf(&b, "- 第 %d 次修正（%s）：%s\n", i+1, rev.Progress, truncate(rev.Content, 220))
	}
	return strings.TrimSpace(b.String())
}

func revisionAllowedNumbers(req RevisionRequest) map[string]bool {
	allowed := allowedNumbers(req.Diagnosis, DiagnoseInput{Explanation: req.Content})
	texts := []string{
		req.InitialExplanation, req.Content, req.Diagnosis.MainIssue,
		req.Diagnosis.Reasoning, req.Diagnosis.NextStep,
	}
	for _, rev := range req.Previous {
		texts = append(texts, rev.Content, rev.Feedback)
	}
	if req.Evidence != nil {
		texts = append(texts, req.Evidence.Goal, req.Evidence.CoreClaim, req.Evidence.Method, req.Evidence.Data)
		texts = append(texts, req.Evidence.NumericFacts...)
		for _, kr := range req.Evidence.KeyResults {
			texts = append(texts, kr.Label, kr.Value, kr.Quote)
		}
		for _, cl := range req.Evidence.Claims {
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

func cleanStrings(list []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// AnalyzeRevisionWithLLM 让大模型对照初始解释、最新修正、报告证据与规则基线，判断修正进度与缺口。
// 连续无进展计数与教师介入阈值仍由程序维护；失败时调用方回退规则 AnalyzeRevision。
func AnalyzeRevisionWithLLM(ctx context.Context, c *LLMClient, req RevisionRequest, base RevisionResult) (RevisionResult, error) {
	if c == nil || !c.Available() {
		return base, errors.New("未配置大模型 API Key")
	}
	evidence := "（本次材料未提供报告证据卡）"
	if req.Evidence != nil {
		evidence = EvidenceCardPromptText(*req.Evidence)
	}
	facts := strings.Builder{}
	fmt.Fprintf(&facts, "任务类型：%s\n", content.TaskTypeLabel(revisionTaskType(req)))
	fmt.Fprintf(&facts, "诊断主要问题：%s\n", req.Diagnosis.MainIssue)
	if len(req.Diagnosis.Claims) > 0 {
		facts.WriteString("逐条主张基线：\n")
		for i, cl := range req.Diagnosis.Claims {
			if i >= 8 {
				break
			}
			fmt.Fprintf(&facts, "- [%s] %s｜原话：%s｜判断：%s\n",
				cl.KnowledgePoint, ClaimStatusLabel(cl.Status), truncate(cl.Quote, 120), truncate(cl.Judgment, 180))
		}
	}
	if req.Metrics != nil {
		fmt.Fprintf(&facts, "程序计算指标：总样本 %.0f，准确率 %.3f，宏平均 F1 %.3f\n",
			req.Metrics.Total, req.Metrics.Accuracy, req.Metrics.MacroF1)
	}
	out, err := ExecuteCapability(ctx, c, revisionAssessCapability, revisionAssessIn{
		Req: req, Base: base, Evidence: evidence, Facts: strings.TrimSpace(facts.String()),
	})
	if err != nil {
		return base, err
	}
	state := req.State
	if state.MaxLevel == 0 {
		state.MaxLevel = 3
	}
	progress := out.Progress
	if progress == "none" {
		state.NoProgressRounds++
	} else {
		state.NoProgressRounds = 0
	}
	feedback := strings.TrimSpace(out.Feedback)
	points := cleanStrings(out.Points)
	added := cleanStrings(out.AddedPoints)
	missing := cleanStrings(out.StillMissing)
	if len(points) == 0 {
		if len(added) > 0 {
			points = append(points, "新增证据要点："+strings.Join(added, "、"))
		}
		if len(missing) > 0 {
			points = append(points, "仍缺失："+strings.Join(firstN(missing, 2), "；"))
		}
	}
	if len(points) == 0 {
		points = append(points, "本次反馈由大模型结合报告证据与评分要点生成")
	}
	feedback += ""
	if state.NoProgressRounds >= 2 && !state.TeacherIntervention {
		state.TeacherIntervention = true
		state.TeacherReason = "连续两轮修正都没有新增可核查的证据点，规则模式的提示难以继续推进，建议教师介入并当面澄清核心概念。"
		feedback += " 已连续两轮没有进展，系统建议请教师介入辅导。"
	} else if out.TeacherIntervention && !state.TeacherIntervention {
		state.TeacherIntervention = true
		state.TeacherReason = strings.TrimSpace(out.TeacherReason)
		if state.TeacherReason == "" {
			state.TeacherReason = "大模型核对修正内容后建议教师进一步关注当前误解。"
		}
	}
	if added == nil {
		added = []string{}
	}
	if missing == nil {
		missing = []string{}
	}
	revision := models.Revision{
		Content:           req.Content,
		CreatedAt:         nowISO(),
		Feedback:          feedback,
		Progress:          progress,
		Points:            points,
		AddressedKeywords: added,
		MissingKeywords:   missing,
		Source:            "llm",
	}
	return RevisionResult{Revision: revision, State: state, Improved: progress == "improved"}, nil
}
