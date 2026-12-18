package api

import (
	"encoding/csv"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// guardrailDTOs 汇总某会话最近的校验拦截与模型回退记录，供教师端详情展示。
func guardrailDTOs(runs []models.AgentRun) []gin.H {
	out := make([]gin.H, 0, 6)
	for _, run := range runs {
		label := run.ActionLabel
		if label == "" {
			label = run.Action
		}
		switch {
		case run.Kind == "guardrail":
			out = append(out, gin.H{
				"kind":        "guardrail",
				"actionLabel": label,
				"reason":      run.ActionNote,
				"createdAt":   run.CreatedAt.Format(time.RFC3339),
			})
		case strings.TrimSpace(run.FallbackReason) != "":
			out = append(out, gin.H{
				"kind":        "fallback",
				"actionLabel": label,
				"reason":      run.FallbackReason,
				"createdAt":   run.CreatedAt.Format(time.RFC3339),
			})
		default:
			continue
		}
		if len(out) >= 6 {
			break
		}
	}
	return out
}

// reviewConsistency 统计人工复核结论分布，作为教师人工判断与机器诊断的一致性参考。
func reviewConsistency(list []models.Session) gin.H {
	reviewed, agree, partly, disagree, oral := 0, 0, 0, 0, 0
	for i := range list {
		review, ok := decodeJSON[models.TeacherReview](list[i].TeacherReviewJSON)
		if !ok || review.Verdict == "" {
			continue
		}
		reviewed++
		switch review.Verdict {
		case "agree":
			agree++
		case "partly":
			partly++
		case "disagree":
			disagree++
		}
		if review.OralChecked {
			oral++
		}
	}
	acceptedRate := 0.0
	if reviewed > 0 {
		acceptedRate = float64(agree+partly) / float64(reviewed)
	}
	return gin.H{
		"reviewed":              reviewed,
		"agree":                 agree,
		"partly":                partly,
		"disagree":              disagree,
		"oralChecked":           oral,
		"diagnosisAcceptedRate": acceptedRate,
	}
}

// ExportTeacherEval 导出本机记录的教师复核与过程数据，供离线评测、标注与人工一致性统计使用。
func (s *Server) ExportTeacherEval(c *gin.Context) {
	list, err := s.store.List(0)
	if err != nil {
		fail(c, 500, "INTERNAL", "读取记录失败："+err.Error(), "")
		return
	}
	runs, _ := s.store.ListAgentRuns("", 500)
	guardrailCount := map[string]int{}
	for _, run := range runs {
		if run.Kind == "guardrail" || strings.TrimSpace(run.FallbackReason) != "" {
			guardrailCount[run.SessionID]++
		}
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="knowbr-eval-export.csv"`)
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{
		"record_id", "title", "created_at", "is_demo", "task_type", "mode",
		"teacher_verdict", "teacher_note", "oral_checked", "oral_note",
		"main_issue", "revision_count", "revision_improved", "transfer_score", "transfer_max",
		"transfer_rationale", "process_traces", "process_signals", "guardrail_count",
	})
	for i := range list {
		sess := &list[i]
		diag, _ := decodeJSON[services.Diagnosis](sess.DiagnosisJSON)
		review, _ := decodeJSON[models.TeacherReview](sess.TeacherReviewJSON)
		revisions, _ := decodeJSON[[]models.Revision](sess.RevisionsJSON)
		improved := false
		for _, r := range revisions {
			if r.Progress == "improved" {
				improved = true
			}
		}
		transfer, _ := decodeJSON[services.TransferState](sess.TransferJSON)
		traces := answerProcesses(sess.AnswerProcessJSON)
		signalCount := 0
		for _, trace := range traces {
			signalCount += len(trace.Signals)
		}
		_ = w.Write([]string{
			sess.ID,
			sess.ExperimentTitle,
			sess.CreatedAt.Format(time.RFC3339),
			strconv.FormatBool(sess.IsDemo),
			diag.TaskType,
			sess.Mode,
			review.Verdict,
			review.Note,
			strconv.FormatBool(review.OralChecked),
			review.OralNote,
			sess.MainIssue,
			strconv.Itoa(len(revisions)),
			strconv.FormatBool(improved),
			strconv.Itoa(transfer.Score),
			strconv.Itoa(transfer.MaxScore),
			transfer.Rationale,
			strconv.Itoa(len(traces)),
			strconv.Itoa(signalCount),
			strconv.Itoa(guardrailCount[sess.ID]),
		})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		log.Printf("写入评测导出失败：%v", err)
	}
}
