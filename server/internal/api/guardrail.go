package api

import (
	"encoding/json"
	"log"
	"time"

	"github.com/google/uuid"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// recordGuardrailRun 记录一次程序校验拦截，供教师端与学习摘要展示“智能体为何与通用大模型不同”。
func (s *Server) recordGuardrailRun(sessionID, action, actionLabel, note string, detail map[string]any) {
	decision, _ := json.Marshal(detail)
	run := &models.AgentRun{
		ID:             uuid.NewString(),
		SessionID:      sessionID,
		Kind:           "guardrail",
		CreatedAt:      time.Now().UTC(),
		TraceID:        uuid.NewString(),
		Engine:         "guardrail",
		EngineLabel:    "程序校验",
		DecidedBy:      services.AgentDecidedByRule,
		Action:         action,
		ActionLabel:    actionLabel,
		FallbacksJSON:  "[]",
		DecisionJSON:   string(decision),
		ActionExecuted: true,
		ActionNote:     note,
	}
	if err := s.store.CreateAgentRun(run); err != nil {
		log.Printf("保存校验拦截记录失败：%v", err)
	}
}
