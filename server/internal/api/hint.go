package api

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// hintLLMTimeout 是改写一条提示的等待上限；超时就先用模板文本，别让学生干等。
const hintLLMTimeout = 20 * time.Second

// buildHint 生成一条提示：先跑规则模板得到等级、状态与兜底文本；
// 配置大模型时由模型在三级策略约束下选择目标主张与知识点并生成提示，
// 不可用、超时或输出不合规时沿用模板原文，来源标为 rule。
func (s *Server) buildHint(ctx context.Context, sess *models.Session, level int, requestedByStudent bool) (models.Hint, models.HintState, error) {
	diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
	metrics, _ := decodeJSON[services.MatrixMetrics](sess.MetricsJSON)
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	state, ok := decodeJSON[models.HintState](sess.HintStateJSON)
	if !ok {
		state = models.HintState{NextLevel: 1, MaxLevel: 3}
	}
	revisions, _ := decodeJSON[[]models.Revision](sess.RevisionsJSON)
	latestAnswer := ""
	if len(revisions) > 0 {
		latestAnswer = revisions[len(revisions)-1].Content
	}
	latestClaims := []services.Claim{}
	if strings.TrimSpace(latestAnswer) != "" {
		latestClaims = services.AnalyzeClaims(services.DiagnoseInput{Explanation: latestAnswer}, diag.TaskType, diag.Contradiction)
	}

	mat, ev := s.sessionMaterialContext(sess)
	report := ""
	if mat != nil {
		report = services.RetrieveReportExcerpt(mat.Markdown, hintSearchQuery(diag, latestAnswer, latestClaims), 3200)
	}
	req := services.HintRequest{
		Level:              level,
		Diagnosis:          diag,
		Metrics:            metricsPtr(metrics),
		Existing:           hints,
		State:              state,
		RequestedByStudent: requestedByStudent,
		TaskType:           diag.TaskType,
		LatestAnswer:       latestAnswer,
		LatestClaims:       latestClaims,
		LogTail:            lastNonEmptyLine(sess.ExecutionLog),
		Evidence:           ev,
		Report:             report,
	}
	hint, newState, err := services.BuildHint(req)
	if err != nil {
		return hint, newState, err
	}
	hint.Source = services.HintSourceRule

	exists := false
	for _, h := range hints {
		if h.Level == level {
			exists = true
			break
		}
	}
	if exists || !s.llm.Available() {
		return hint, newState, nil
	}

	services.ReportProgress(ctx, "hint", "正在生成第 "+strconv.Itoa(level)+" 级提示…")
	llmCtx, cancel := context.WithTimeout(ctx, hintLLMTimeout)
	defer cancel()
	enhanced, err := services.GenerateHintWithLLM(llmCtx, s.llm, req, hint)
	if err != nil {
		log.Printf("大模型生成提示失败，沿用规则模板：%v", err)
		return hint, newState, nil
	}
	return enhanced, newState, nil
}

// hintSearchQuery 把诊断结论、缺失材料与最新主张拼成检索词，用于从报告中召回相关原文片段。
func hintSearchQuery(diag services.Diagnosis, latestAnswer string, claims []services.Claim) string {
	parts := []string{diag.TaskTypeLabel, diag.MainIssue, latestAnswer}
	for _, k := range diag.Knowledge {
		parts = append(parts, k.Name, k.Note)
	}
	for _, c := range claims {
		parts = append(parts, c.KnowledgePoint, c.Quote, c.NextQuestion)
	}
	for _, need := range diag.EvidenceNeeds {
		if !need.Present {
			parts = append(parts, need.Name, need.Impact)
		}
	}
	return strings.Join(parts, " ")
}
