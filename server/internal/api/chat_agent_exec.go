package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// registerDefaultExecutors 把内置动作绑定到对话流程的副作用实现：新增动作只需注册执行器。
func (s *Server) registerDefaultExecutors() {
	s.executors = map[string]services.Executor{
		services.AgentGiveHint:        giveHintExecutor{s: s},
		services.AgentEscalate:        escalateExecutor{s: s},
		services.AgentAskEvidence:     askEvidenceExecutor{s: s},
		services.AgentVerifyRevision:  noteExecutor{note: "等待学生提交修正解释。"},
		services.AgentAdvanceTransfer: transferExecutor{s: s},
		services.AgentComplete:        completeExecutor{s: s},
	}
}

// executeAgentAction 通过注册表执行一个动作；未注册执行器时返回无副作用的结果。
func (s *Server) executeAgentAction(ctx context.Context, sess *models.Session, step services.AgentStep, requestedByStudent bool) (services.ExecResult, error) {
	executor, ok := s.executors[step.Action]
	if !ok {
		return services.ExecResult{Executed: false, Note: "当前状态没有需要系统自动执行的动作，请按建议的下一步继续。"}, nil
	}
	return executor.Execute(ctx, services.ExecRequest{Session: sess, Step: step, RequestedByStudent: requestedByStudent})
}

type noteExecutor struct{ note string }

func (e noteExecutor) Execute(context.Context, services.ExecRequest) (services.ExecResult, error) {
	return services.ExecResult{Executed: false, Note: e.note}, nil
}

func hasHintLevel(hints []models.Hint, level int) bool {
	for _, h := range hints {
		if h.Level == level {
			return true
		}
	}
	return false
}

func firstUnusedHintLevel(hints []models.Hint) int {
	for level := 1; level <= 3; level++ {
		if !hasHintLevel(hints, level) {
			return level
		}
	}
	return 0
}

type giveHintExecutor struct{ s *Server }

// Execute 生成下一级提示并作为卡片消息写入对话。等级优先采用智能体决策的建议，
// 若该等级已经给过则改用第一个未使用的等级；全部用完时返回错误而不重复堆叠提示。
func (e giveHintExecutor) Execute(ctx context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	if len(hints) >= 3 {
		return services.ExecResult{}, errors.New("三级提示已经全部给出")
	}
	level := req.Step.SuggestHintLevel
	if level < 1 || level > 3 || hasHintLevel(hints, level) {
		level = firstUnusedHintLevel(hints)
	}
	if level == 0 {
		return services.ExecResult{}, errors.New("三级提示已经全部给出")
	}
	hint, newState, err := e.s.buildHint(ctx, sess, level, req.RequestedByStudent)
	if err != nil {
		return services.ExecResult{}, err
	}
	if !hasHintLevel(hints, hint.Level) {
		hints = append(hints, hint)
	}
	sess.HintsJSON = encodeJSON(hints)
	sess.HintStateJSON = encodeJSON(newState)
	if sess.Status == models.StatusDiagnosed {
		sess.Status = models.StatusTutoring
	}
	sess.UpdatedAt = time.Now().UTC()
	if _, err := e.s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindHint, hint.Content, hint); err != nil {
		return services.ExecResult{}, err
	}
	return services.ExecResult{
		Executed:  true,
		Note:      fmt.Sprintf("已给出第 %d 级提示。", hint.Level),
		Hint:      &hint,
		Hints:     hints,
		HintState: &newState,
	}, nil
}

type escalateExecutor struct{ s *Server }

// Execute 把会话标记为建议教师介入，并把原因以文本消息告知学生。
func (e escalateExecutor) Execute(_ context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	state, ok := decodeJSON[models.HintState](sess.HintStateJSON)
	if !ok {
		state = models.HintState{NextLevel: 1, MaxLevel: 3}
	}
	if state.TeacherIntervention && sess.TeacherIntervention {
		return services.ExecResult{Executed: false, Note: "此前已经标记为需要教师介入，本次不重复记录。", HintState: &state}, nil
	}
	state.TeacherIntervention = true
	if strings.TrimSpace(state.TeacherReason) == "" {
		state.TeacherReason = req.Step.Reason
	}
	sess.HintStateJSON = encodeJSON(state)
	sess.TeacherIntervention = true
	sess.UpdatedAt = time.Now().UTC()
	msg := "系统已将本次学习标记为建议教师介入，并记录了原因：" + state.TeacherReason
	if _, err := e.s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText, msg, nil); err != nil {
		return services.ExecResult{}, err
	}
	return services.ExecResult{Executed: true, Note: "已标记建议教师介入。", HintState: &state}, nil
}

type askEvidenceExecutor struct{ s *Server }

// Execute 把智能体“先补齐证据”的决定转成一条文本提示，避免点击后没有任何反馈。
func (e askEvidenceExecutor) Execute(_ context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	msg := strings.TrimSpace(req.Step.Reason)
	if len(req.Step.Requires) > 0 {
		msg = strings.TrimSpace(msg + " 需要补充：" + strings.Join(req.Step.Requires, "、") + "。")
	}
	if msg == "" {
		msg = "请先补齐必需证据，再继续下一步。"
	}
	if _, err := e.s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText, msg, nil); err != nil {
		return services.ExecResult{}, err
	}
	sess.UpdatedAt = time.Now().UTC()
	return services.ExecResult{Executed: true, Note: "已请学生先补齐必需证据。"}, nil
}

type transferExecutor struct{ s *Server }

// Execute 生成（或复用）迁移题并写入迁移题卡片；作答前不展示参考答案。
func (e transferExecutor) Execute(_ context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	state, err := e.s.generateOrLoadTransfer(sess)
	if err != nil {
		return services.ExecResult{}, err
	}
	if !state.Answered {
		state.ReferenceAnswer = ""
		state.ExpectedPoints = nil
	}
	if _, err := e.s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindTransferQuestion,
		"现在换一个新情境，先独立作答，提交后才会显示参考答案。", state); err != nil {
		return services.ExecResult{}, err
	}
	sess.UpdatedAt = time.Now().UTC()
	return services.ExecResult{Executed: true, Note: "已生成迁移题，等待学生作答。"}, nil
}

type completeExecutor struct{ s *Server }

// Execute 收束学习闭环：揭示参考答案、标记完成、生成摘要并写入学习反馈卡片。
func (e completeExecutor) Execute(_ context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	state, ok := decodeJSON[services.TransferState](sess.TransferJSON)
	if !ok || state.ItemID == "" || !state.Answered {
		return services.ExecResult{}, errors.New("请先完成迁移题作答，再结束本次学习")
	}
	state = services.RevealReference(state)
	state.Completed = true
	sess.TransferJSON = encodeJSON(state)
	sess.Status = models.StatusCompleted
	sess.UpdatedAt = time.Now().UTC()
	summary, markdown, err := e.s.buildAndStoreSummary(sess)
	if err != nil {
		return services.ExecResult{}, err
	}
	payload := gin.H{"summary": summary, "markdown": markdown}
	if _, err := e.s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindSummary,
		"本次学习反馈已生成，可以复制或导出。", payload); err != nil {
		return services.ExecResult{}, err
	}
	return services.ExecResult{Executed: true, Note: "已生成学习反馈并完成学习。"}, nil
}
