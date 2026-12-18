package api

import (
	_ "embed"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"knowbr/server/internal/models"
)

// 内置演示报告：随服务端二进制打包的 PDF 与预先解析好的 Markdown。
//
//go:embed demo_assets/demo-report.pdf
var builtinDemoPDF []byte

//go:embed demo_assets/demo-report.md
var builtinDemoMarkdown string

const (
	builtinDemoTitle      = "基于字符级循环神经网络 LSTM 与 Vanilla RNN 的对比研究"
	builtinDemoSourceName = "rnn-lstm-vs-vanilla-rnn.pdf"
	builtinDemoNotice     = "这是系统内置的演示 PDF（RNN 序列建模实验报告样例），仅用于演示解析、证据卡与对话流程，不代表平台对学习成效的测量。"
)

// CreateDemoMaterial 处理 POST /api/demo/materials：
// 用内置演示 PDF 与预解析内容创建一份可直接确认进入对话的演示材料。
func (s *Server) CreateDemoMaterial(c *gin.Context) {
	now := time.Now().UTC()
	m := &models.Material{
		ID:         uuid.NewString(),
		CreatedAt:  now,
		UpdatedAt:  now,
		Title:      builtinDemoTitle,
		SourceName: builtinDemoSourceName,
		FileType:   "pdf",
		Size:       int64(len(builtinDemoPDF)),
		Status:     models.MaterialParsing,
		IsDemo:     true,
	}
	s.finalizeMaterial(s.withCapabilityObserver(c.Request.Context(), m.ID), m, builtinDemoMarkdown, "builtin-demo")
	if err := s.store.CreateMaterial(m); err != nil {
		fail(c, 500, "INTERNAL", "保存演示材料失败："+err.Error(), "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
}

// DemoReportPDF 处理 GET /api/demo/report.pdf：输出内置演示 PDF，供页面打开查看。
func (s *Server) DemoReportPDF(c *gin.Context) {
	c.Header("Content-Disposition", `inline; filename="demo-report.pdf"`)
	c.Data(http.StatusOK, "application/pdf", builtinDemoPDF)
}

// demoDataNotice 返回演示会话的统一数据说明。
func (s *Server) demoDataNotice(sess *models.Session) string {
	if sess != nil && sess.MaterialID != "" {
		if m, err := s.store.GetMaterial(sess.MaterialID); err == nil && m.IsDemo {
			return builtinDemoNotice
		}
	}
	if sess != nil && sess.DemoCaseID != "" {
		return "本记录来自早期版本演示案例，仅作为历史记录保留。"
	}
	return builtinDemoNotice
}
