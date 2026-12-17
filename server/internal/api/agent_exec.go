package api

import (
	"context"
	"fmt"
	"time"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// executor 注册表把动作副作用从接口 switch 中拆出来：新增动作只需注册 Executor。
func (s *Server) registerExecutor(action string, executor services.Executor) {
	if s.executors == nil {
		s.executors = map[string]services.Executor{}
	}
	s.executors[action] = executor
}

func (s *Server) registerDefaultExecutors() {
	s.registerExecutor(services.AgentGiveHint, giveHintExecutor{s: s})
	s.registerExecutor(services.AgentEscalate, escalateExecutor{})
	s.registerExecutor(services.AgentAskEvidence, noOpExecutor{note: "智能体暂不给出提示：请先补齐必需证据，再决定提示等级。"})
	s.registerExecutor(services.AgentVerifyRevision, noOpExecutor{note: "当前状态没有需要系统自动执行的动作，请按建议的下一步继续。"})
	s.registerExecutor(services.AgentAdvanceTransfer, noOpExecutor{note: "当前状态没有需要系统自动执行的动作，请按建议的下一步继续。"})
	s.registerExecutor(services.AgentComplete, noOpExecutor{note: "当前状态没有需要系统自动执行的动作，请按建议的下一步继续。"})
}

type noOpExecutor struct{ note string }

func (e noOpExecutor) Execute(context.Context, services.ExecRequest) (services.ExecResult, error) {
	return services.ExecResult{Executed: false, Note: e.note}, nil
}

type giveHintExecutor struct{ s *Server }

func (e giveHintExecutor) Execute(ctx context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	level := req.Step.SuggestHintLevel
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	alreadyExists := false
	for _, h := range hints {
		if h.Level == level {
			alreadyExists = true
		}
	}
	hint, newState, err := e.s.buildHint(ctx, sess, level, false)
	if err != nil {
		return services.ExecResult{}, err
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
	return services.ExecResult{
		Executed:  true,
		Note:      fmt.Sprintf("智能体已自动给出第 %d 级提示（由系统决定，非学生点击）。", level),
		Hint:      &hint,
		Hints:     hints,
		HintState: &newState,
	}, nil
}

type escalateExecutor struct{}

func (escalateExecutor) Execute(_ context.Context, req services.ExecRequest) (services.ExecResult, error) {
	sess := req.Session
	state, ok := decodeJSON[models.HintState](sess.HintStateJSON)
	if !ok {
		state = models.HintState{NextLevel: 1, MaxLevel: 3}
	}
	if state.TeacherIntervention {
		return services.ExecResult{
			Executed: false, Note: "此前已经标记为需要教师介入，本次不重复记录。", HintState: &state,
		}, nil
	}
	state.TeacherIntervention = true
	state.TeacherReason = req.Step.Reason
	sess.HintStateJSON = encodeJSON(state)
	sess.TeacherIntervention = true
	sess.UpdatedAt = time.Now().UTC()
	return services.ExecResult{
		Executed: true, Note: "智能体已把本次学习标记为「建议教师介入」，并记录了原因。", HintState: &state,
	}, nil
}

// executeAgentAction 通过注册表执行一个动作；未注册执行器时返回通用的无副作用结果。
func (s *Server) executeAgentAction(ctx context.Context, sess *models.Session, step services.AgentStep) (services.ExecResult, error) {
	executor, ok := s.executors[step.Action]
	if !ok {
		return services.ExecResult{Executed: false, Note: "当前状态没有需要系统自动执行的动作，请按建议的下一步继续。"}, nil
	}
	return executor.Execute(ctx, services.ExecRequest{Session: sess, Step: step})
}
