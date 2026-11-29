package api

import (
	"context"
	"log"
	"strings"
	"time"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// hintLLMTimeout 是改写一条提示的等待上限；超时就先用模板文本，别让学生干等。
const hintLLMTimeout = 20 * time.Second

// buildHint 生成一条提示：等级、知识点与事实由规则引擎确定，大模型只负责组织语言。
// 大模型不可用、超时或输出不合规时沿用模板原文，来源标为 rule。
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

	llmCtx, cancel := context.WithTimeout(ctx, hintLLMTimeout)
	defer cancel()
	enhanced, err := s.llm.EnhanceHint(llmCtx, req, hint)
	if err != nil {
		log.Printf("大模型改写提示失败，沿用规则模板：%v", err)
		return hint, newState, nil
	}
	return enhanced, newState, nil
}
