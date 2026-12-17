package models

import (
	"encoding/json"
	"time"
)

// 材料解析状态。
const (
	MaterialParsing = "parsing"
	MaterialParsed  = "parsed"
	MaterialFailed  = "failed"
)

// Material 是一次上传或粘贴的报告材料及其解析结果。
// 它独立于学习会话存在：学生上传后可以先看到解析出的证据卡，再确认进入对话。
type Material struct {
	ID        string    `gorm:"primaryKey;size:40" json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	Title        string `gorm:"size:200" json:"title"`
	SourceName   string `gorm:"size:255" json:"sourceName"`
	FileType     string `gorm:"size:20" json:"fileType"`
	Size         int64  `json:"size"`
	Status       string `gorm:"size:20;index" json:"status"`
	Error        string `gorm:"type:text" json:"error"`
	ParseSource  string `gorm:"size:40" json:"parseSource"`
	IsDemo       bool   `json:"isDemo"`
	FilePath     string `gorm:"size:500" json:"-"`
	Markdown     string `gorm:"type:text" json:"markdown"`
	EvidenceJSON string `gorm:"type:text" json:"-"`
	// SubmissionJSON 保存从证据卡映射出的提交结构，供创建会话时复用既有诊断管线。
	SubmissionJSON string `gorm:"type:text" json:"-"`
}

// MaterialDTO 是返回给前端的材料结构，包含解析后的报告正文与证据卡。
type MaterialDTO struct {
	ID          string          `json:"id"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
	Title       string          `json:"title"`
	SourceName  string          `json:"sourceName"`
	FileType    string          `json:"fileType"`
	Size        int64           `json:"size"`
	Status      string          `json:"status"`
	Error       string          `json:"error,omitempty"`
	ParseSource string          `json:"parseSource"`
	IsDemo      bool            `json:"isDemo"`
	Markdown    string          `json:"markdown"`
	Evidence    json.RawMessage `json:"evidence,omitempty"`
	SessionID   string          `json:"sessionId,omitempty"`
}
