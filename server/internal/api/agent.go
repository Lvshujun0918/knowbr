package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// agentInput 把会话里的状态整理成策略引擎与模型都能用的输入。
func (s *Server) agentInput(sess *models.Session) services.AgentInput {
	diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
	metrics, _ := decodeJSON[services.MatrixMetrics](sess.MetricsJSON)
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	revisions, _ := decodeJSON[[]models.Revision](sess.RevisionsJSON)
	state, ok := decodeJSON[models.HintState](sess.HintStateJSON)
	if !ok {
		state = models.HintState{NextLevel: 1, MaxLevel: 3}
	}
	transfer, hasTransfer := decodeJSON[services.TransferState](sess.TransferJSON)

	return services.AgentInput{
		SessionID:         sess.ID,
		Status:            sess.Status,
		TaskType:          diag.TaskType,
		Diagnosis:         diag,
		Metrics:           metricsPtr(metrics),
		Hints:             hints,
		Revisions:         revisions,
		HintState:         state,
		HasTransfer:       hasTransfer && transfer.ItemID != "",
		TransferAnswered:  hasTransfer && transfer.Answered,
		TransferCompleted: hasTransfer && transfer.Completed,
		History:           s.agentHistory(sess.ID),
	}
}

// agentHistory 返回除当前会话以外的本机历史记录（智能体的长期记忆来源），条数受配置上限约束。
func (s *Server) agentHistory(excludeID string) []models.Session {
	limit := s.agent.HistoryLimit()
	list, err := s.store.List(limit)
	if err != nil {
		return nil
	}
	out := make([]models.Session, 0, len(list))
	for i := range list {
		if list[i].ID == excludeID {
			continue
		}
		out = append(out, list[i])
	}
	return out
}

// runAgentDecision 是全部接口、SSE 与自动推进共用的唯一决策入口。
func (s *Server) runAgentDecision(ctx context.Context, sess *models.Session, emit func(services.AgentEvent)) services.DecisionResult {
	in := s.agentInput(sess)
	return s.agent.Decide(ctx, in, emit)
}

// GetAgentDecision 处理 GET /api/sessions/:id/agent（只看决策，不产生副作用）。
func (s *Server) GetAgentDecision(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	result := s.runAgentDecision(c.Request.Context(), sess, nil)
	s.recordAgentRun(sess, result, services.ExecResult{})
	c.JSON(200, gin.H{"ok": true, "agent": result.Step})
}

// AgentStepEndpoint 处理 POST /api/sessions/:id/agent/step：
// 先决策，再通过 Executor 注册表执行动作，因此一次调用就是一个完整的“智能体步”。
func (s *Server) AgentStepEndpoint(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	result := s.runAgentDecision(c.Request.Context(), sess, nil)
	decision := result.Step
	// 记录最近一次决策链路与耗时，教师视图可据此核对智能体是否在工作。
	sess.LastEngine = decision.Engine
	sess.LastLatencyMs = int(decision.DurationMs)

	execResult, execErr := s.executeAgentAction(c.Request.Context(), sess, decision)
	if execErr != nil {
		if decision.Action == services.AgentGiveHint {
			fail(c, 500, "AGENT_HINT_FAILED", "智能体无法生成提示："+execErr.Error(), "")
			return
		}
		fail(c, 500, "AGENT_ACTION_FAILED", "执行智能体动作失败："+execErr.Error(), "")
		return
	}
	resp := gin.H{
		"ok":           true,
		"agent":        decision,
		"executed":     execResult.Executed,
		"executedNote": execResult.Note,
	}
	if execResult.Hint != nil {
		resp["hint"] = *execResult.Hint
	}
	if execResult.Hints != nil {
		resp["hints"] = execResult.Hints
	}
	if execResult.HintState != nil {
		resp["hintState"] = *execResult.HintState
	}
	s.recordAgentRun(sess, result, execResult)

	// 不论这一步有没有产生副作用，都把「最近一次决策链路」落到会话上，教师视图可核对。
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存智能体决策记录失败："+err.Error(), "")
		return
	}
	resp["session"] = s.sessionDTO(sess)
	c.JSON(200, resp)
}

// AgentStream 处理 GET /api/sessions/:id/agent/stream。
// 用 SSE 把「开始核对 → 工具调用 → 决策」逐步推给前端，界面不必等一次完整请求再刷新。
func (s *Server) AgentStream(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	w := c.Writer
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	send := func(event string, payload any) {
		raw, err := json.Marshal(payload)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		if flusher != nil {
			flusher.Flush()
		}
	}

	in := s.agentInput(sess)
	base := services.DecideNextAction(in)
	startPayload := gin.H{
		"version": 2, "decidedBy": base.DecidedBy,
		"engine": base.Engine, "engineLabel": services.EngineLabel(base.Engine),
	}
	send("run_start", startPayload)
	// 兼容旧客户端保留 started 事件，内容与 run_start 一致。
	send("started", startPayload)

	execute := c.Query("execute") == "1"

	// 决策放到 goroutine 里跑，事件经 channel 回到本 goroutine 写出：
	// ResponseWriter 只在处理请求的 goroutine 里写，工具回调不会直接碰它。
	events := make(chan services.AgentEvent, 64)
	done := make(chan services.DecisionResult, 1)
	go func() {
		defer close(events)
		ctx := context.WithoutCancel(c.Request.Context())
		result := s.agent.Decide(ctx, in, func(ev services.AgentEvent) {
			select {
			case events <- ev:
			default:
			}
		})
		done <- result
	}()

	for ev := range events {
		send(ev.Type, ev)
	}
	result := <-done
	step := result.Step

	// execute=1 时在决策后执行动作；默认只预览决策，不改会话状态。
	execResult := services.ExecResult{Note: "仅预览决策，未执行动作。"}
	actionErr := ""
	if execute {
		execCtx := context.WithoutCancel(c.Request.Context())
		execRes, err := s.executeAgentAction(execCtx, sess, step)
		if err != nil {
			actionErr = err.Error()
			execResult = services.ExecResult{Executed: false, Note: "执行失败：" + err.Error()}
		} else {
			execResult = execRes
		}
	}

	// SSE 决策也落库并更新会话最近链路，保证每一步都可回放、可观测。
	sess.LastEngine = step.Engine
	sess.LastLatencyMs = int(step.DurationMs)
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		log.Printf("保存 SSE 智能体决策记录失败：%v", err)
	}
	s.recordAgentRun(sess, result, execResult)

	send("decision", step)
	actionPayload := gin.H{
		"executed": execResult.Executed, "note": execResult.Note,
		"action": step.Action, "actionLabel": step.ActionLabel,
	}
	if actionErr != "" {
		actionPayload["error"] = actionErr
	}
	if !execute {
		actionPayload["skipped"] = true
	}
	if execResult.Hint != nil {
		actionPayload["hint"] = *execResult.Hint
	}
	if execResult.Hints != nil {
		actionPayload["hints"] = execResult.Hints
	}
	if execResult.HintState != nil {
		actionPayload["hintState"] = *execResult.HintState
	}
	if execute {
		actionPayload["session"] = s.sessionDTO(sess)
	}
	send("action_executed", actionPayload)

	usagePayload := gin.H{
		"promptTokens": result.Usage.PromptTokens, "completionTokens": result.Usage.CompletionTokens,
		"totalTokens": result.Usage.TotalTokens, "traceId": result.TraceID,
	}
	if result.PromptID != "" {
		usagePayload["promptId"] = result.PromptID
		usagePayload["promptVersion"] = result.PromptVer
	}
	send("usage", usagePayload)

	runEnd := gin.H{
		"engine": step.Engine, "engineLabel": services.EngineLabel(step.Engine),
		"durationMs": step.DurationMs, "traceId": result.TraceID,
		"fallbacks": result.Fallbacks, "actionExecuted": execResult.Executed,
		"usage": result.Usage,
	}
	send("run_end", runEnd)
	// 兼容旧客户端保留 done 事件。
	send("done", gin.H{
		"engine": step.Engine, "engineLabel": services.EngineLabel(step.Engine),
		"durationMs": step.DurationMs, "traceId": result.TraceID,
	})
}
