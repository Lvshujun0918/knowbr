package api

import (
	_ "embed"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// 内置演示报告：随服务端二进制打包的 PDF 与预先解析好的 Markdown。
//
//go:embed demo_assets/demo-report.pdf
var builtinDemoPDF []byte

//go:embed demo_assets/demo-report.md
var builtinDemoMarkdown string

//go:embed demo_assets/classification-report.pdf
var classificationPDF []byte

//go:embed demo_assets/classification-report.md
var classificationMarkdown string

type demoReport struct {
	title, sourceName, notice, markdown string
	pdf                                 []byte
}

var rnnReport = demoReport{
	title:      "基于字符级循环神经网络 LSTM 与 Vanilla RNN 的对比研究",
	sourceName: "rnn-lstm-vs-vanilla-rnn.pdf",
	notice:     "这是系统内置的演示 PDF（RNN 序列建模实验报告样例），仅用于演示解析、证据卡与对话流程，不代表平台对学习成效的测量。",
	markdown:   builtinDemoMarkdown,
	pdf:        builtinDemoPDF,
}

var classificationReport = demoReport{
	title:      "校园报修工单优先级三分类实验报告",
	sourceName: "classification-report.pdf",
	notice:     "这是内置的校园报修三分类演示报告。工单和样本均为教学模拟数据，不计作真实学生记录。",
	markdown:   classificationMarkdown,
	pdf:        classificationPDF,
}

// 预览和创建材料使用同一个选择器；默认使用三分类报告，RNN 报告通过 ?case=rnn 显式选择。
func selectDemoReport(c *gin.Context) *demoReport {
	switch c.Query("case") {
	case "", "classification":
		return &classificationReport
	case "rnn":
		return &rnnReport
	default:
		fail(c, http.StatusBadRequest, "UNKNOWN_DEMO", "演示报告不存在。", "")
		return nil
	}
}

// CreateDemoMaterial 处理 POST /api/demo/materials：
// 用内置演示 PDF 与预解析内容创建一份可直接确认进入对话的演示材料。
func (s *Server) CreateDemoMaterial(c *gin.Context) {
	report := selectDemoReport(c)
	if report == nil {
		return
	}
	now := time.Now().UTC()
	m := &models.Material{
		ID:         uuid.NewString(),
		CreatedAt:  now,
		UpdatedAt:  now,
		Title:      report.title,
		SourceName: report.sourceName,
		FileType:   "pdf",
		Size:       int64(len(report.pdf)),
		Status:     models.MaterialParsing,
		IsDemo:     true,
		Markdown:   services.NormalizeReportMarkdown(report.markdown),
	}
	if err := s.store.CreateMaterial(m); err != nil {
		fail(c, 500, "INTERNAL", "保存演示材料失败："+err.Error(), "")
		return
	}
	go s.finalizeMaterialAsync(m.ID, report.markdown, "builtin-demo")
	c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
}

// DemoReportPDF 处理 GET /api/demo/report.pdf：输出内置演示 PDF，供页面打开查看。
func (s *Server) DemoReportPDF(c *gin.Context) {
	report := selectDemoReport(c)
	if report == nil {
		return
	}
	name := "demo-report.pdf"
	if report == &classificationReport {
		name = report.sourceName
	}
	c.Header("Content-Disposition", `inline; filename="`+name+`"`)
	c.Data(http.StatusOK, "application/pdf", report.pdf)
}

// demoDataNotice 返回演示会话的统一数据说明。
func (s *Server) demoDataNotice(sess *models.Session) string {
	if sess != nil && sess.MaterialID != "" {
		if m, err := s.store.GetMaterial(sess.MaterialID); err == nil && m.IsDemo {
			if m.SourceName == classificationReport.sourceName {
				return classificationReport.notice
			}
			return rnnReport.notice
		}
	}
	if sess != nil && sess.DemoCaseID != "" {
		return "本记录来自早期版本演示案例，仅作为历史记录保留。"
	}
	return "这是内置演示报告，仅用于教学演示。"
}
