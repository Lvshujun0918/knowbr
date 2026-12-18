package api

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// recordAgentRun 把一次决策运行（引擎、动作、耗时、token、工具轨迹、回退原因）写入数据库。
// 写入失败只记日志，不影响主流程；同时按配置保留最近若干条，避免数据库无限增长。
func (s *Server) recordAgentRun(sess *models.Session, result services.DecisionResult, execResult services.ExecResult) *models.AgentRun {
	step := result.Step
	tools := step.ModelTools
	if len(tools) == 0 {
		tools = step.Tools
	}
	toolJSON, _ := json.Marshal(tools)
	decisionJSON, _ := json.Marshal(step)
	fallbacks := make([]models.AgentFallback, 0, len(result.Fallbacks))
	reasons := make([]string, 0, len(result.Fallbacks))
	for _, fb := range result.Fallbacks {
		fallbacks = append(fallbacks, models.AgentFallback{From: fb.From, To: fb.To, Reason: fb.Reason})
		reasons = append(reasons, fmt.Sprintf("%s→%s：%s", fb.From, fb.To, fb.Reason))
	}
	fallbackJSON, _ := json.Marshal(fallbacks)
	traceID := result.TraceID
	if traceID == "" {
		traceID = step.TraceID
	}
	if traceID == "" {
		traceID = uuid.NewString()
	}
	engine := step.Engine
	if engine == "" {
		engine = services.AgentEngineRule
	}
	run := &models.AgentRun{
		ID:               uuid.NewString(),
		SessionID:        sess.ID,
		Kind:             "decision",
		CreatedAt:        time.Now().UTC(),
		TraceID:          traceID,
		Engine:           engine,
		EngineLabel:      services.EngineLabel(engine),
		DecidedBy:        step.DecidedBy,
		Action:           step.Action,
		ActionLabel:      step.ActionLabel,
		FallbackReason:   strings.Join(reasons, "；"),
		FallbacksJSON:    string(fallbackJSON),
		DurationMs:       step.DurationMs,
		PromptTokens:     result.Usage.PromptTokens,
		CompletionTokens: result.Usage.CompletionTokens,
		TotalTokens:      result.Usage.TotalTokens,
		ToolCallsJSON:    string(toolJSON),
		DecisionJSON:     string(decisionJSON),
		ActionExecuted:   execResult.Executed,
		ActionNote:       execResult.Note,
		PromptID:         result.PromptID,
		PromptVersion:    result.PromptVer,
	}
	if err := s.store.CreateAgentRun(run); err != nil {
		log.Printf("保存智能体运行记录失败：%v", err)
		return nil
	}
	if err := s.store.PruneAgentRuns(s.agent.Config().RunHistoryLimit); err != nil {
		log.Printf("清理智能体运行记录失败：%v", err)
	}
	return run
}

// AgentRuns 处理 GET /api/sessions/:id/agent/runs：返回该会话最近的决策运行记录。
func (s *Server) AgentRuns(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	limit := 20
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	runs, err := s.store.ListAgentRuns(sess.ID, limit)
	if err != nil {
		fail(c, 500, "INTERNAL", "读取智能体运行记录失败："+err.Error(), "")
		return
	}
	out := make([]models.AgentRunDTO, 0, len(runs))
	for _, run := range runs {
		out = append(out, agentRunDTO(run))
	}
	c.JSON(200, gin.H{"ok": true, "runs": out})
}

func agentRunDTO(run models.AgentRun) models.AgentRunDTO {
	dto := models.AgentRunDTO{
		ID:               run.ID,
		SessionID:        run.SessionID,
		Kind:             run.Kind,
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
