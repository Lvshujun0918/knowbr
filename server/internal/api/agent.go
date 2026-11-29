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

// agentDecision 汇总当前会话状态，交给策略引擎决定下一步动作；
// 有大模型时，再让它在「规则引擎允许的动作集合」里选一个并写理由。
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

	in := services.AgentInput{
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
	return in
}

func (s *Server) agentDecision(ctx context.Context, sess *models.Session) services.AgentStep {
	in := s.agentInput(sess)
	step := services.DecideNextAction(in)
	if !s.llm.Available() {
		return step
	}

	// 先走 ReAct：模型自己调只读工具核对事实再决定；失败退回单轮决策，再失败用规则决策。
	reactCtx, reactCancel := context.WithTimeout(ctx, agentReActTimeout)
	reactStep, err := s.llm.DecideWithReAct(reactCtx, in, step)
	reactCancel()
	if err == nil {
		return reactStep
	}
	log.Printf("ReAct 决策失败，退回单轮决策：%v", err)

	llmCtx, cancel := context.WithTimeout(ctx, agentLLMTimeout)
	defer cancel()
	if enhanced, err := s.llm.DecideWithLLM(llmCtx, in, step); err == nil {
		return enhanced
	}
	return step
}

// agentReActTimeout 覆盖「模型调用工具再收尾」的两三轮请求；单轮决策上限更短。
const (
	agentReActTimeout = 30 * time.Second
	agentLLMTimeout   = 15 * time.Second
)

// agentHistory 返回除当前会话以外的本机历史记录（智能体的长期记忆来源）。
func (s *Server) agentHistory(excludeID string) []models.Session {
	list, err := s.store.List(0)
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

// GetAgentDecision 处理 GET /api/sessions/:id/agent（只看决策，不产生任何副作用）。
func (s *Server) GetAgentDecision(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	c.JSON(200, gin.H{"ok": true, "agent": s.agentDecision(c.Request.Context(), sess)})
}

// AgentStepEndpoint 处理 POST /api/sessions/:id/agent/step：
// 先决策，再执行可执行的动作（给出建议等级的提示、标记教师介入），因此一次调用就是一个完整的“智能体步”。
func (s *Server) AgentStepEndpoint(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	decision := s.agentDecision(c.Request.Context(), sess)
	// 记录最近一次决策链路与耗时，教师视图可据此核对智能体是否在工作。
	sess.LastEngine = decision.Engine
	sess.LastLatencyMs = int(decision.DurationMs)

	resp := gin.H{"ok": true, "agent": decision, "executed": false, "executedNote": ""}
	switch decision.Action {
	case services.AgentGiveHint:
		hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
		alreadyExists := false
		for _, h := range hints {
			if h.Level == decision.SuggestHintLevel {
				alreadyExists = true
			}
		}
		hint, newState, err := s.buildHint(c.Request.Context(), sess, decision.SuggestHintLevel, false)
		if err != nil {
			fail(c, 500, "AGENT_HINT_FAILED", "智能体无法生成提示："+err.Error(), "")
			return
		}
		if !alreadyExists {
			hints = append(hints, hint)
		}
		sess.HintsJSON = encodeJSON(hints)
		sess.HintStateJSON = encodeJSON(newState)
		if sess.Status == models.StatusDiagnosed {
			sess.Status = models.StatusTutoring
		}
		sess.UpdatedAt = time.Now().UTC()
		if err := s.store.Save(sess); err != nil {
			fail(c, 500, "INTERNAL", "保存智能体提示失败："+err.Error(), "")
			return
		}
		resp["executed"] = true
		resp["executedNote"] = fmt.Sprintf("智能体已自动给出第 %d 级提示（由系统决定，非学生点击）。", decision.SuggestHintLevel)
		resp["hint"] = hint
		resp["hints"] = hints
		resp["hintState"] = newState

	case services.AgentEscalate:
		state, ok := decodeJSON[models.HintState](sess.HintStateJSON)
		if !ok {
			state = models.HintState{NextLevel: 1, MaxLevel: 3}
		}
		if !state.TeacherIntervention {
			state.TeacherIntervention = true
			state.TeacherReason = decision.Reason
			sess.HintStateJSON = encodeJSON(state)
			sess.TeacherIntervention = true
			sess.UpdatedAt = time.Now().UTC()
			if err := s.store.Save(sess); err != nil {
				fail(c, 500, "INTERNAL", "保存教师介入标记失败："+err.Error(), "")
				return
			}
			resp["executed"] = true
			resp["executedNote"] = "智能体已把本次学习标记为「建议教师介入」，并记录了原因。"
		} else {
			resp["executedNote"] = "此前已经标记为需要教师介入，本次不重复记录。"
		}
		resp["hintState"] = state

	case services.AgentAskEvidence:
		resp["executedNote"] = "智能体暂不给出提示：请先补齐必需证据，再决定提示等级。"

	default:
		resp["executedNote"] = "当前状态没有需要系统自动执行的动作，请按建议的下一步继续。"
	}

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
	send("started", gin.H{"decidedBy": base.DecidedBy, "engine": base.Engine})

	// 决策放到 goroutine 里跑，事件经 channel 回到本 goroutine 写出：
	// ResponseWriter 只在处理请求的 goroutine 里写，工具回调不会直接碰它。
	events := make(chan services.AgentEvent, 64)
	done := make(chan services.AgentStep, 1)
	go func() {
		defer close(events)
		step := s.decideWithFallback(c.Request.Context(), in, base, func(ev services.AgentEvent) {
			select {
			case events <- ev:
			default:
			}
		})
		done <- step
	}()

	for ev := range events {
		send(ev.Type, ev)
	}
	step := <-done
	send("decision", step)
	send("done", gin.H{"engine": step.Engine, "durationMs": step.DurationMs})
}

// decideWithFallback 依次尝试 ReAct 与单轮决策，都失败就返回规则决策。
func (s *Server) decideWithFallback(ctx context.Context, in services.AgentInput, base services.AgentStep, onEvent func(services.AgentEvent)) services.AgentStep {
	if !s.llm.Available() {
		return base
	}
	reactCtx, reactCancel := context.WithTimeout(context.WithoutCancel(ctx), agentReActTimeout)
	enhanced, err := s.llm.DecideWithReActWithProgress(reactCtx, in, base, onEvent)
	reactCancel()
	if err == nil {
		return enhanced
	}
	log.Printf("ReAct 决策失败，退回单轮决策：%v", err)

	llmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentLLMTimeout)
	defer cancel()
	if step, err := s.llm.DecideWithLLM(llmCtx, in, base); err == nil {
		return step
	}
	return base
}
