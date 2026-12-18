package api

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// capabilityAction 把能力名映射为运行记录里的动作代码与中文标签。
type capabilityAction struct {
	action string
	label  string
}

var capabilityActionLabels = map[string]capabilityAction{
	"evidence.extract":  {action: "extract_evidence", label: "证据卡抽取"},
	"diagnosis.analyze": {action: "analyze_diagnosis", label: "学习诊断核对"},
	"diagnosis.enhance": {action: "enhance_diagnosis", label: "诊断表达增强"},
	"hint.generate":     {action: "generate_hint", label: "提示生成"},
	"hint.enhance":      {action: "enhance_hint", label: "提示改写"},
	"revision.assess":   {action: "assess_revision", label: "修正解释分析"},
	"transfer.generate": {action: "generate_transfer", label: "迁移题生成"},
	"transfer.score":    {action: "score_transfer", label: "迁移题评分"},
	"ask.answer":        {action: "answer_question", label: "报告问答"},
	"answer_question":   {action: "answer_question", label: "报告问答"},
	"summary.enhance":   {action: "enhance_summary", label: "学习摘要增强"},
}

// withCapabilityObserver 为一次请求附上模型能力观测回调；未配置大模型时原样返回。
func (s *Server) withCapabilityObserver(ctx context.Context, subjectID string) context.Context {
	if s.llm == nil || !s.llm.Available() {
		return ctx
	}
	return services.WithCapabilityObserver(ctx, func(ev services.CapabilityEvent) {
		s.recordCapabilityRun(subjectID, ev)
	})
}

// recordCapabilityRun 把一次模型能力调用（含失败回退）写入 agent_runs，供教师视图观测。
// 智能体决策引擎自身的模型调用已由决策运行记录覆盖，这里跳过 agent.* 避免重复计数。
func (s *Server) recordCapabilityRun(subjectID string, ev services.CapabilityEvent) {
	if strings.HasPrefix(ev.Capability, "agent.") {
		return
	}
	info, ok := capabilityActionLabels[ev.Capability]
	if !ok {
		info = capabilityAction{action: ev.Capability, label: ev.Capability}
	}
	if strings.TrimSpace(info.action) == "" {
		info.action = "capability"
	}
	decision, _ := json.Marshal(map[string]any{
		"capability": ev.Capability,
		"model":      ev.Model,
		"error":      ev.Error,
	})
	fallbackReason := ""
	decidedBy := services.AgentDecidedByLLM
	note := "模型能力调用成功"
	executed := true
	if ev.Error != "" {
		fallbackReason = "大模型能力执行失败，回退规则：" + ev.Error
		decidedBy = services.AgentDecidedByRule
		note = "模型能力调用失败，已回退规则"
		executed = false
	}
	run := &models.AgentRun{
		ID:               uuid.NewString(),
		SessionID:        subjectID,
		Kind:             "capability",
		CreatedAt:        time.Now().UTC(),
		TraceID:          uuid.NewString(),
		Engine:           "llm",
		EngineLabel:      "大模型能力",
		DecidedBy:        decidedBy,
		Action:           info.action,
		ActionLabel:      info.label,
		FallbackReason:   fallbackReason,
		FallbacksJSON:    "[]",
		DurationMs:       ev.DurationMs,
		PromptTokens:     ev.Usage.PromptTokens,
		CompletionTokens: ev.Usage.CompletionTokens,
		TotalTokens:      ev.Usage.TotalTokens,
		DecisionJSON:     string(decision),
		ActionExecuted:   executed,
		ActionNote:       note,
		PromptID:         ev.PromptID,
		PromptVersion:    ev.PromptVersion,
	}
	if err := s.store.CreateAgentRun(run); err != nil {
		log.Printf("保存模型能力运行记录失败：%v", err)
		return
	}
	if s.agent != nil {
		if err := s.store.PruneAgentRuns(s.agent.Config().RunHistoryLimit); err != nil {
			log.Printf("清理模型能力运行记录失败：%v", err)
		}
	}
}
