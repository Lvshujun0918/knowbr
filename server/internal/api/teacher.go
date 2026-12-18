package api

import (
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

// teacherVerdicts 是教师复核可选的结论，顺序即界面展示顺序。
var teacherVerdicts = []struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}{
	{Code: "agree", Label: "诊断成立"},
	{Code: "partly", Label: "部分成立"},
	{Code: "disagree", Label: "诊断不成立"},
}

// teacherNoteLimit 是复核备注的字数上限。
const teacherNoteLimit = 500

func teacherVerdictLabel(code string) (string, bool) {
	for _, v := range teacherVerdicts {
		if v.Code == code {
			return v.Label, true
		}
	}
	return "", false
}

// teacherReviewView 返回记录的复核结论；没有复核过时返回 nil，让接口省略该字段。
func teacherReviewView(sess *models.Session) *models.TeacherReviewView {
	review, ok := decodeJSON[models.TeacherReview](sess.TeacherReviewJSON)
	if !ok || review.Verdict == "" {
		return nil
	}
	label, ok := teacherVerdictLabel(review.Verdict)
	if !ok {
		label = review.Verdict
	}
	return &models.TeacherReviewView{
		Verdict:      review.Verdict,
		VerdictLabel: label,
		Note:         review.Note,
		OralChecked:  review.OralChecked,
		OralNote:     review.OralNote,
		UpdatedAt:    review.UpdatedAt,
	}
}

// SaveTeacherReview 处理 POST /api/teacher/records/:id/review。
// 只追加人工结论，不改动机器诊断：学生看到的诊断原样保留，教师的判断单独留痕。
func (s *Server) SaveTeacherReview(c *gin.Context) {
	var body struct {
		Verdict     string `json:"verdict"`
		Note        string `json:"note"`
		OralChecked bool   `json:"oralChecked"`
		OralNote    string `json:"oralNote"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, 400, "BAD_JSON", "请求格式不正确。", err.Error())
		return
	}
	verdict := strings.TrimSpace(body.Verdict)
	if _, ok := teacherVerdictLabel(verdict); !ok {
		fail(c, 400, "VERDICT_INVALID", "复核结论只能是“诊断成立”“部分成立”“诊断不成立”之一。", verdict)
		return
	}
	note := strings.TrimSpace(body.Note)
	if utf8.RuneCountInString(note) > teacherNoteLimit {
		fail(c, 400, "NOTE_TOO_LONG", "复核备注请控制在 500 字以内。", "")
		return
	}
	oralNote := strings.TrimSpace(body.OralNote)
	if utf8.RuneCountInString(oralNote) > teacherNoteLimit {
		fail(c, 400, "ORAL_NOTE_TOO_LONG", "口头复核记录请控制在 500 字以内。", "")
		return
	}
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	sess.TeacherReviewJSON = encodeJSON(models.TeacherReview{
		Verdict:     verdict,
		Note:        note,
		OralChecked: body.OralChecked,
		OralNote:    oralNote,
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	})
	sess.TeacherVerdict = verdict
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "保存复核结论失败："+err.Error(), "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "recordId": sess.ID, "review": teacherReviewView(sess)})
}

// ClearTeacherReview 处理 DELETE /api/teacher/records/:id/review。
func (s *Server) ClearTeacherReview(c *gin.Context) {
	sess, err := s.store.Get(c.Param("id"))
	if err != nil {
		notFound(c)
		return
	}
	sess.TeacherReviewJSON = ""
	sess.TeacherVerdict = ""
	sess.UpdatedAt = time.Now().UTC()
	if err := s.store.Save(sess); err != nil {
		fail(c, 500, "INTERNAL", "清除复核结论失败："+err.Error(), "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "recordId": sess.ID})
}

// transferRationale 读取学生提交迁移题答案时补充的一句话依据，供教师复核。
func transferRationale(raw string) string {
	state, ok := decodeJSON[services.TransferState](raw)
	if !ok {
		return ""
	}
	return strings.TrimSpace(state.Rationale)
}

// transferChecks 列出每条记录的迁移题来源与去重结果，供教师批量核对。
// 相似度阈值取自规则库，达到阈值即为「与示例或历史题目过近」，需要复查。
func transferChecks(list []models.Session) []gin.H {
	out := make([]gin.H, 0, len(list))
	for i := range list {
		ts, ok := decodeJSON[services.TransferState](list[i].TransferJSON)
		if !ok || ts.ItemID == "" {
			continue
		}
		diag, _ := decodeJSON[services.Diagnosis](list[i].DiagnosisJSON)
		taskCode := diag.TaskType
		if taskCode == "" {
			taskCode = content.TaskGeneric
		}
		title := list[i].ExperimentTitle
		if strings.TrimSpace(title) == "" {
			title = "未命名实验"
		}
		out = append(out, gin.H{
			"recordId":        list[i].ID,
			"title":           title,
			"taskType":        taskCode,
			"taskTypeLabel":   content.TaskTypeLabel(taskCode),
			"familyLabel":     ts.FamilyLabel,
			"source":          ts.Source,
			"sourceLabel":     ts.SourceLabel,
			"selectionReason": ts.SelectionReason,
			"dedupNote":       ts.DedupNote,
			"similarityMax":   ts.SimilarityMax,
			"threshold":       content.SimilarityThreshold,
			"duplicate":       ts.SimilarityMax >= content.SimilarityThreshold,
			"answered":        ts.Answered,
		})
	}
	return out
}

// teacherTaskStats 按任务类型汇总本机记录。
// 数字全部来自已有记录：平均最高提示等级按实际用过的等级算，得分率按实际作答算，
// 没有作答或没有用过提示的记录只计入记录数，不参与对应的平均。
func teacherTaskStats(list []models.Session) []gin.H {
	type bucket struct {
		records        int
		demo           int
		hintUsed       int
		hintLevelSum   int
		transferScored int
		scoreSum       int
		maxScoreSum    int
		intervention   int
		reviewed       int
	}
	buckets := map[string]*bucket{}
	order := make([]string, 0, len(list))
	for i := range list {
		diag, _ := decodeJSON[services.Diagnosis](list[i].DiagnosisJSON)
		code := diag.TaskType
		if code == "" {
			code = content.TaskGeneric
		}
		b, ok := buckets[code]
		if !ok {
			b = &bucket{}
			buckets[code] = b
			order = append(order, code)
		}
		b.records++
		if list[i].IsDemo {
			b.demo++
		}
		if list[i].TeacherIntervention {
			b.intervention++
		}
		if list[i].TeacherVerdict != "" {
			b.reviewed++
		}
		if state, ok := decodeJSON[models.HintState](list[i].HintStateJSON); ok {
			if top := topHintLevel(state.UsedLevels); top > 0 {
				b.hintUsed++
				b.hintLevelSum += top
			}
		}
		if transfer, ok := decodeJSON[services.TransferState](list[i].TransferJSON); ok && transfer.Answered && transfer.MaxScore > 0 {
			b.transferScored++
			b.scoreSum += transfer.Score
			b.maxScoreSum += transfer.MaxScore
		}
	}

	out := make([]gin.H, 0, len(order))
	for _, code := range order {
		b := buckets[code]
		item := gin.H{
			"code":            code,
			"label":           content.TaskTypeLabel(code),
			"records":         b.records,
			"demo":            b.demo,
			"hintUsed":        b.hintUsed,
			"avgTopHintLevel": 0.0,
			"transferScored":  b.transferScored,
			"avgTransferRate": 0.0,
			"intervention":    b.intervention,
			"reviewed":        b.reviewed,
		}
		if b.hintUsed > 0 {
			item["avgTopHintLevel"] = round1(float64(b.hintLevelSum) / float64(b.hintUsed))
		}
		if b.maxScoreSum > 0 {
			item["avgTransferRate"] = round1(float64(b.scoreSum) / float64(b.maxScoreSum))
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, _ := out[i]["records"].(int)
		rj, _ := out[j]["records"].(int)
		if ri != rj {
			return ri > rj
		}
		return out[i]["code"].(string) < out[j]["code"].(string)
	})
	return out
}

func topHintLevel(used []int) int {
	top := 0
	for _, l := range used {
		if l > top {
			top = l
		}
	}
	return top
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }
