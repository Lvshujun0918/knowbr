package api

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

func agentRunDTO(run models.AgentRun) models.AgentRunDTO {
	dto := models.AgentRunDTO{
		ID:               run.ID,
		SessionID:        run.SessionID,
		CreatedAt:        run.CreatedAt.Format(time.RFC3339),
		TraceID:          run.TraceID,
		Engine:           run.Engine,
		EngineLabel:      run.EngineLabel,
		DecidedBy:        run.DecidedBy,
		Action:           run.Action,
		ActionLabel:      run.ActionLabel,
		FallbackReason:   run.FallbackReason,
		DurationMs:       run.DurationMs,
		PromptTokens:     run.PromptTokens,
		CompletionTokens: run.CompletionTokens,
		TotalTokens:      run.TotalTokens,
		ActionExecuted:   run.ActionExecuted,
		ActionNote:       run.ActionNote,
		PromptID:         run.PromptID,
		PromptVersion:    run.PromptVersion,
		Fallbacks:        []models.AgentFallback{},
	}
	if strings.TrimSpace(run.FallbacksJSON) != "" {
		var fallbacks []models.AgentFallback
		if err := json.Unmarshal([]byte(run.FallbacksJSON), &fallbacks); err == nil && fallbacks != nil {
			dto.Fallbacks = fallbacks
		}
	}
	if strings.TrimSpace(run.ToolCallsJSON) != "" {
		dto.ToolCalls = json.RawMessage(run.ToolCallsJSON)
	}
	if strings.TrimSpace(run.DecisionJSON) != "" {
		dto.Decision = json.RawMessage(run.DecisionJSON)
	}
	return dto
}

// agentQualitySummary 基于已保存的历史运行记录汇总观测指标。
func agentQualitySummary(runs []models.AgentRun) gin.H {
	total := len(runs)
	fallbackRuns := 0
	var durationSum int64
	var promptTokens, completionTokens, totalTokens int
	byEngine := map[string]int{}
	recentFallbacks := make([]gin.H, 0, 5)
	for _, run := range runs {
		durationSum += run.DurationMs
		promptTokens += run.PromptTokens
		completionTokens += run.CompletionTokens
		totalTokens += run.TotalTokens
		engine := run.Engine
		if engine == "" {
			engine = services.AgentEngineRule
		}
		byEngine[engine]++
		if strings.TrimSpace(run.FallbackReason) != "" {
			fallbackRuns++
			if len(recentFallbacks) < 5 {
				recentFallbacks = append(recentFallbacks, gin.H{
					"sessionId": run.SessionID, "traceId": run.TraceID, "engine": engine,
					"engineLabel": services.EngineLabel(engine), "action": run.Action,
					"actionLabel": run.ActionLabel, "reason": run.FallbackReason,
					"createdAt": run.CreatedAt.Format(time.RFC3339),
				})
			}
		}
	}
	avgDurationMs := 0.0
	fallbackRate := 0.0
	if total > 0 {
		avgDurationMs = math.Round(float64(durationSum)/float64(total)*10) / 10
		fallbackRate = math.Round(float64(fallbackRuns)/float64(total)*1000) / 1000
	}
	return gin.H{
		"totalRuns":        total,
		"fallbackRuns":     fallbackRuns,
		"fallbackRate":     fallbackRate,
		"avgDurationMs":    avgDurationMs,
		"promptTokens":     promptTokens,
		"completionTokens": completionTokens,
		"totalTokens":      totalTokens,
		"byEngine":         byEngine,
		"recentFallbacks":  recentFallbacks,
	}
}
