package models

import (
	"encoding/json"
	"time"
)

// 对话消息角色与类型。
const (
	ChatRoleUser      = "user"
	ChatRoleAssistant = "assistant"

	ChatKindText             = "text"
	ChatKindDiagnosis        = "diagnosis"
	ChatKindHint             = "hint"
	ChatKindRevision         = "revision"
	ChatKindTransferQuestion = "transfer_question"
	ChatKindTransferResult   = "transfer_result"
	ChatKindSummary          = "summary"
)

// ChatMessage 是学习会话里的一条对话消息。
// 普通问答用 Content 存储文本；结构化卡片用 Kind 区分，PayloadJSON 保存与 Session 字段同构的快照。
type ChatMessage struct {
	ID          uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionID   string    `gorm:"size:40;index" json:"sessionId"`
	CreatedAt   time.Time `json:"createdAt"`
	Role        string    `gorm:"size:12" json:"role"`
	Kind        string    `gorm:"size:24" json:"kind"`
	Content     string    `gorm:"type:text" json:"content"`
	PayloadJSON string    `gorm:"type:text" json:"-"`
}

// ChatMessageDTO 是返回给前端的消息结构。
type ChatMessageDTO struct {
	ID        uint            `json:"id"`
	CreatedAt string          `json:"createdAt"`
	Role      string          `json:"role"`
	Kind      string          `json:"kind"`
	Content   string          `json:"content"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}
