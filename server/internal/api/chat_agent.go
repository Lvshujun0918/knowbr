package api

import (
	"context"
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
		Retriever:         s.agent.Retriever(),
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
	list, err := s.store.ListRecent(s.agent.HistoryLimit(), excludeID)
	if err != nil {
		return nil
	}
	return list
}

// runChatAgentStep 是对话流程的统一智能体入口：先由引擎链做决策，再按需通过执行器落副作用，
// 最后把本次运行写入 agent_runs 并更新会话最近链路。requestedAction 非空表示学生显式请求的动作。
func (s *Server) runChatAgentStep(ctx context.Context, sess *models.Session, requestedAction string, autoExec bool, requestedByStudent bool) (services.DecisionResult, services.ExecResult, error) {
	ctx = s.withCapabilityObserver(ctx, sess.ID)
	in := s.agentInput(sess)
	in.RequestedAction = requestedAction
	services.ReportProgress(ctx, "agent", "正在决定下一步学习动作…")
	result := s.agent.Decide(ctx, in, nil)
	step := result.Step

	execResult := services.ExecResult{Executed: false, Note: "已记录智能体建议的下一步，等待学生操作。"}
	if requestedAction != "" || (autoExec && step.CanAct) {
		exec, err := s.executeAgentAction(ctx, sess, step, requestedByStudent)
		if err != nil {
			s.finishChatAgentRun(sess, result, services.ExecResult{Executed: false, Note: "执行失败：" + err.Error()})
			return result, services.ExecResult{Executed: false, Note: "执行失败：" + err.Error()}, err
		}
		execResult = exec
	}
	s.finishChatAgentRun(sess, result, execResult)
	return result, execResult, nil
}

func (s *Server) finishChatAgentRun(sess *models.Session, result services.DecisionResult, execResult services.ExecResult) {
	step := result.Step
	sess.LastEngine = step.Engine
	sess.LastLatencyMs = int(step.DurationMs)
	sess.UpdatedAt = time.Now().UTC()
	s.recordAgentRun(sess, result, execResult)
}

// chatAgentPayload 构造对话接口附带的最近一次智能体决策信息，缺少时返回 nil。
func chatAgentPayload(result services.DecisionResult, execResult services.ExecResult) gin.H {
	fallbacks := result.Fallbacks
	if fallbacks == nil {
		fallbacks = []services.FallbackRecord{}
	}
	return gin.H{
		"step":      result.Step,
		"executed":  execResult.Executed,
		"note":      execResult.Note,
		"fallbacks": fallbacks,
		"usage":     result.Usage,
	}
}
