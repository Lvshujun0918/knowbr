package api

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// ListSessions 处理 GET /api/sessions。
func (s *Server) ListSessions(c *gin.Context) {
	list, err := s.store.List(0)
	if err != nil {
		fail(c, 500, "INTERNAL", "读取学习记录失败："+err.Error(), "")
		return
	}
	records := make([]models.RecordDTO, 0, len(list))
	for i := range list {
		records = append(records, s.recordDTO(&list[i]))
	}
	real, demo := countDemo(list)
	c.JSON(200, gin.H{
		"ok":      true,
		"records": records,
		"storage": gin.H{
			"location":    "服务端本地 SQLite（data/knowbr.db）",
			"total":       len(list),
			"demoRecords": demo,
			"realRecords": real,
		},
	})
}

// DeleteSession 处理 DELETE /api/sessions/:id。
func (s *Server) DeleteSession(c *gin.Context) {
	if err := s.store.Delete(c.Param("id")); err != nil {
		notFound(c)
		return
	}
	c.JSON(200, gin.H{"ok": true})
}

// ClearSessions 处理 DELETE /api/sessions（清空记录）。
func (s *Server) ClearSessions(c *gin.Context) {
	n, err := s.store.DeleteAll()
	if err != nil {
		fail(c, 500, "INTERNAL", "清空记录失败："+err.Error(), "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "deleted": n})
}

// analyzeMatrix 解析并计算混淆矩阵；未提供矩阵时返回 nil 指标。
func analyzeMatrix(sub models.Submission) ([][]float64, []string, *services.MatrixMetrics, error) {
	values := sub.ConfusionMatrix
	labels := sub.ClassLabels
	if len(values) == 0 && strings.TrimSpace(sub.ConfusionMatrixText) != "" {
		parsed, parsedLabels, err := services.ParseMatrixText(sub.ConfusionMatrixText)
		if err != nil {
			return nil, nil, nil, err
		}
		values = parsed
		if len(labels) == 0 {
			labels = parsedLabels
		}
	}
	if len(values) == 0 {
		return nil, labels, nil, nil
	}
	clean := make([][]float64, len(values))
	for i, row := range values {
		clean[i] = append([]float64(nil), row...)
	}
	metrics, err := services.ComputeMetrics(clean, labels)
	if err != nil {
		return nil, nil, nil, err
	}
	return clean, metrics.Labels, metrics, nil
}

func (s *Server) buildAndStoreSummary(ctx context.Context, sess *models.Session) (services.Summary, string, error) {
	diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
	metrics, _ := decodeJSON[services.MatrixMetrics](sess.MetricsJSON)
	hints, _ := decodeJSON[[]models.Hint](sess.HintsJSON)
	revisions, _ := decodeJSON[[]models.Revision](sess.RevisionsJSON)
	state, _ := decodeJSON[models.HintState](sess.HintStateJSON)
	var transfer *services.TransferState
	if t, ok := decodeJSON[services.TransferState](sess.TransferJSON); ok && t.ItemID != "" {
		transfer = &t
		if transfer.Answered {
			*transfer = services.RevealReference(*transfer)
		}
	}
	label, _ := modeInfo(sess.Mode, sess.LLMUsed, sess.LLMFallbackReason, s.llmModel, s.llm.Available())
	dataNotice := ""
	if sess.IsDemo {
		dataNotice = s.demoDataNotice(sess)
	}
	summary := services.BuildSummary(services.SummaryInput{
		Session:    sess,
		Diagnosis:  diag,
		Metrics:    metricsPtr(metrics),
		Hints:      hints,
		Revisions:  revisions,
		Transfer:   transfer,
		HintState:  state,
		LLMUsed:    sess.LLMUsed,
		ModeLabel:  label,
		DataNotice: dataNotice,
		IsDemo:     sess.IsDemo,
	})
	if runs, err := s.store.ListAgentRuns(sess.ID, 50); err == nil && len(runs) > 0 {
		notes := make([]services.GuardrailNote, 0, 8)
		for _, run := range runs {
			label := run.ActionLabel
			if label == "" {
				label = run.Action
			}
			switch {
			case run.Kind == "guardrail":
				notes = append(notes, services.GuardrailNote{
					CreatedAt: run.CreatedAt.Format(time.RFC3339), Kind: "guardrail", ActionLabel: label, Reason: run.ActionNote,
				})
			case strings.TrimSpace(run.FallbackReason) != "":
				notes = append(notes, services.GuardrailNote{
					CreatedAt: run.CreatedAt.Format(time.RFC3339), Kind: "fallback", ActionLabel: label, Reason: run.FallbackReason,
				})
			default:
				continue
			}
			if len(notes) >= 8 {
				break
			}
		}
		summary.Guardrails = notes
	}
	if s.llm.Available() && sess.LLMUsed {
		services.ReportProgress(ctx, "summary", "正在生成学习反馈摘要…")
		if text, err := s.llm.EnhanceSummary(ctx, summary, sess.ID); err == nil {
			summary.TeacherSummary = text
		}
	}
	sess.SummaryJSON = encodeJSON(summary)
	sess.TeacherSummary = summary.TeacherSummary
	if err := s.store.Save(sess); err != nil {
		return summary, "", err
	}
	return summary, services.SummaryMarkdown(summary), nil
}

// ExportSummary 处理 GET /api/sessions/:id/export?format=md|txt（学习反馈导出）。
func (s *Server) ExportSummary(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	ctx := s.withCapabilityObserver(c.Request.Context(), sess.ID)
	summary, markdown, err := s.buildAndStoreSummary(ctx, sess)
	if err != nil {
		fail(c, 500, "INTERNAL", "生成学习摘要失败："+err.Error(), "")
		return
	}
	format := strings.ToLower(c.DefaultQuery("format", "md"))
	name := safeFileName(sess.ExperimentTitle) + "-学习反馈"
	var content, contentType, filename string
	if format == "txt" {
		content = summary.TeacherSummary + "\n\n" + summary.Disclaimer + "\n"
		contentType = "text/plain; charset=utf-8"
		filename = name + ".txt"
	} else {
		content = markdown
		contentType = "text/markdown; charset=utf-8"
		filename = name + ".md"
	}
	if c.Query("download") == "1" {
		c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filename))
	}
	c.Data(200, contentType, []byte(content))
}

func metricsPtr(m services.MatrixMetrics) *services.MatrixMetrics {
	if m.Total == 0 && len(m.Classes) == 0 {
		return nil
	}
	return &m
}

// previousTransferHistory 汇总已保存记录中用过的迁移题，避免重复出题。
func (s *Server) previousTransferHistory(excludeID string) ([]string, []string) {
	list, err := s.store.List(0)
	if err != nil {
		return nil, nil
	}
	ids := []string{}
	topics := []string{}
	for i := range list {
		if list[i].ID == excludeID {
			continue
		}
		st, ok := decodeJSON[services.TransferState](list[i].TransferJSON)
		if !ok || st.ItemID == "" {
			continue
		}
		ids = append(ids, st.ItemID)
		topics = append(topics, st.Topic)
	}
	return ids, topics
}

func countDemo(list []models.Session) (real, demo int) {
	for _, s := range list {
		if s.IsDemo {
			demo++
		} else {
			real++
		}
	}
	return real, demo
}

// lastNonEmptyLine 返回日志中带数值的最后一行，用于把提示绑定到学生提供的运行日志。
func lastNonEmptyLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	fallback := ""
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		if fallback == "" {
			fallback = l
		}
		if strings.ContainsAny(l, "0123456789") {
			return truncateForColumn(l, 120)
		}
	}
	return truncateForColumn(fallback, 120)
}

func truncateForColumn(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func safeFileName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "知行桥"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return replacer.Replace(s)
}

// commonIssues 统计已保存记录中的共性问题（仅基于真实存在的记录，不做任何推算）。
func commonIssues(list []models.Session) []gin.H {
	type bucket struct {
		Label   string
		Count   int
		Records []string
	}
	buckets := map[string]*bucket{}
	for i := range list {
		for _, code := range csvToList(list[i].CategoriesCSV) {
			b, ok := buckets[code]
			if !ok {
				b = &bucket{Label: categoryLabel(code)}
				buckets[code] = b
			}
			b.Count++
			b.Records = append(b.Records, list[i].ID)
		}
	}
	out := make([]gin.H, 0, len(buckets))
	for code, b := range buckets {
		item := gin.H{"code": code, "label": b.Label, "count": b.Count, "recordIds": b.Records}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return fmt.Sprint(out[i]["label"]) < fmt.Sprint(out[j]["label"])
	})
	return out
}
