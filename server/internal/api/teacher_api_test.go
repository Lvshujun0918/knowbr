package api_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// 教师复核：保存结论、留痕到会话与教师视图、可清除。
func TestTeacherReviewSavesAndClears(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "review.db"))
	_, created := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
	id := digStr(t, created, "session", "id")
	issueBefore := digStr(t, created, "session", "mainIssue")

	note := "学生只是没算逐类召回率，诊断结论成立，但语气可以再平一点。"
	rec, saved := do(t, h, http.MethodPost, "/api/teacher/records/"+id+"/review", map[string]any{
		"verdict": "partly",
		"note":    note,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("保存复核结论失败：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, saved, "review", "verdict"); got != "partly" {
		t.Errorf("复核结论应为 partly，实际 %s", got)
	}
	if got := digStr(t, saved, "review", "verdictLabel"); got != "部分成立" {
		t.Errorf("复核结论应带中文标签，实际 %q", got)
	}

	// 复核只追加人工判断，不改动机器诊断本身。
	_, got := do(t, h, http.MethodGet, "/api/sessions/"+id, nil)
	if got := digStr(t, got, "session", "teacherReview", "note"); got != note {
		t.Errorf("会话应带回复核备注，实际 %q", got)
	}
	_, reloaded := do(t, h, http.MethodGet, "/api/sessions/"+id, nil)
	if issueAfter := digStr(t, reloaded, "session", "mainIssue"); issueAfter != issueBefore {
		t.Errorf("复核不得改动机器诊断：%q → %q", issueBefore, issueAfter)
	}
	if status := digStr(t, reloaded, "session", "status"); status != "diagnosed" {
		t.Errorf("复核不应推动学习状态，实际 %s", status)
	}

	// 教师视图里的记录行与按任务类型的统计都要反映这次复核。
	_, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	rows := digList(t, overview, "records")
	if len(rows) != 1 {
		t.Fatalf("教师视图应有 1 条记录，实际 %d", len(rows))
	}
	row := rows[0].(map[string]any)
	if got := digStr(t, row, "record", "teacherReview", "verdictLabel"); got != "部分成立" {
		t.Errorf("记录行应带复核结论，实际 %q", got)
	}
	stats := digList(t, overview, "byTaskType")
	if len(stats) == 0 {
		t.Fatalf("教师视图应给出按任务类型的统计")
	}
	if got := digNum(t, stats[0].(map[string]any), "reviewed"); got != 1 {
		t.Errorf("该任务类型应记 1 条已复核，实际 %v", got)
	}
	if opts := digList(t, overview, "reviewOptions"); len(opts) != 3 {
		t.Errorf("接口应返回三个复核选项，实际 %d 个", len(opts))
	}

	// 清除复核后，会话与统计都回到未复核状态。
	if rec, _ := do(t, h, http.MethodDelete, "/api/teacher/records/"+id+"/review", nil); rec.Code != http.StatusOK {
		t.Fatalf("清除复核失败：%d %s", rec.Code, rec.Body.String())
	}
	_, cleared := do(t, h, http.MethodGet, "/api/sessions/"+id, nil)
	if review := dig(cleared, "session", "teacherReview"); review != nil {
		t.Errorf("清除后不应再返回复核结论：%v", review)
	}
	_, overview = do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	if got := digNum(t, digList(t, overview, "byTaskType")[0].(map[string]any), "reviewed"); got != 0 {
		t.Errorf("清除后统计应归零，实际 %v", got)
	}
}

func TestTeacherReviewValidatesInput(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "review-invalid.db"))
	_, created := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
	id := digStr(t, created, "session", "id")

	rec, body := do(t, h, http.MethodPost, "/api/teacher/records/"+id+"/review", map[string]any{
		"verdict": "maybe",
		"note":    "",
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("非法复核结论应被拒绝，实际 %d", rec.Code)
	}
	if code := digStr(t, body, "error", "code"); code != "VERDICT_INVALID" {
		t.Errorf("错误码应为 VERDICT_INVALID，实际 %s", code)
	}

	rec, body = do(t, h, http.MethodPost, "/api/teacher/records/"+id+"/review", map[string]any{
		"verdict": "agree",
		"note":    strings.Repeat("备", 501),
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("超长备注应被拒绝，实际 %d", rec.Code)
	}
	if code := digStr(t, body, "error", "code"); code != "NOTE_TOO_LONG" {
		t.Errorf("错误码应为 NOTE_TOO_LONG，实际 %s", code)
	}

	rec, _ = do(t, h, http.MethodPost, "/api/teacher/records/not-exist/review", map[string]any{"verdict": "agree"})
	if rec.Code != http.StatusNotFound {
		t.Errorf("不存在的记录应返回 404，实际 %d", rec.Code)
	}
}

// 按任务类型统计只算已有记录：用了提示才计入平均提示等级，作答了才计入得分率。
func TestTeacherTaskStatsFollowRealRecords(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "stats.db"))
	_, cls := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
	clsID := digStr(t, cls, "session", "id")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-mlp-cnn")); rec.Code != http.StatusOK {
		t.Fatalf("创建结构任务记录失败：%d %s", rec.Code, rec.Body.String())
	}
	_, env := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-env-error"))
	envID := digStr(t, env, "session", "id")

	// 分类任务用二级提示，环境任务进入迁移测试并作答，结构任务什么都不做。
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+clsID+"/hints", map[string]any{"level": 2}); rec.Code != http.StatusOK {
		t.Fatalf("二级提示失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+envID+"/transfer/question", nil); rec.Code != http.StatusOK {
		t.Fatalf("生成迁移题失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+envID+"/transfer/answer", map[string]any{
		"answer": "先确认报错出现在哪一步，再按提示检查路径、依赖版本与数据形状。",
	}); rec.Code != http.StatusOK {
		t.Fatalf("提交迁移题答案失败：%d %s", rec.Code, rec.Body.String())
	}

	_, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	stats := map[string]map[string]any{}
	for _, item := range digList(t, overview, "byTaskType") {
		m := item.(map[string]any)
		code, _ := m["code"].(string)
		stats[code] = m
	}
	if len(stats) != 3 {
		t.Fatalf("应有三类任务类型，实际 %d：%v", len(stats), stats)
	}
	clsStat, ok := stats["classification_metrics"]
	if !ok {
		t.Fatalf("缺少分类任务的统计：%v", stats)
	}
	if got := digNum(t, clsStat, "hintUsed"); got != 1 {
		t.Errorf("分类任务应记 1 条用过提示，实际 %v", got)
	}
	if got := digNum(t, clsStat, "avgTopHintLevel"); got != 2 {
		t.Errorf("平均最高提示等级应为 2，实际 %v", got)
	}
	if got := digNum(t, clsStat, "transferScored"); got != 0 {
		t.Errorf("分类任务没有作答迁移题，得分统计应为 0，实际 %v", got)
	}
	envStat, ok := stats["code_environment"]
	if !ok {
		t.Fatalf("缺少环境任务的统计：%v", stats)
	}
	if got := digNum(t, envStat, "transferScored"); got != 1 {
		t.Errorf("环境任务应记 1 条已作答，实际 %v", got)
	}
	if rate := digNum(t, envStat, "avgTransferRate"); rate < 0 || rate > 1 {
		t.Errorf("得分率应落在 0—1 之间，实际 %v", rate)
	}
	if got := digStr(t, envStat, "label"); got == "" {
		t.Error("统计项应带任务类型中文名")
	}
	archStat, ok := stats["model_architecture"]
	if !ok {
		t.Fatalf("缺少结构任务的统计：%v", stats)
	}
	if got := digNum(t, archStat, "hintUsed"); got != 0 {
		t.Errorf("结构任务没有用提示，统计应为 0，实际 %v", got)
	}

	// 统计只覆盖本机记录，界面文案需说明口径。
	if note := digStr(t, overview, "note"); !strings.Contains(note, "不是真实班级统计") {
		t.Errorf("教师视图需说明统计口径：%s", note)
	}
}

// 迁移题来源与去重核对：教师视图要能看到来源、相似度与阈值判定。
func TestTeacherTransferChecks(t *testing.T) {
	h := newTestHandler(t, filepath.Join(t.TempDir(), "transfer-checks.db"))
	_, created := do(t, h, http.MethodPost, "/api/sessions", demoSubmission(t, "case-imbalance"))
	id := digStr(t, created, "session", "id")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/transfer/question", nil); rec.Code != http.StatusOK {
		t.Fatalf("生成迁移题失败：%d", rec.Code)
	}
	_, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	checks := digList(t, overview, "transferChecks")
	if len(checks) != 1 {
		t.Fatalf("应有一条迁移题核对记录，实际 %d", len(checks))
	}
	row := checks[0].(map[string]any)
	if got := digStr(t, row, "recordId"); got != id {
		t.Errorf("记录 ID 不对：%s", got)
	}
	if got := digStr(t, row, "sourceLabel"); got == "" {
		t.Error("应给出题目来源标签")
	}
	if got := digNum(t, row, "threshold"); got != 0.45 {
		t.Errorf("相似度阈值应为 0.45，实际 %v", got)
	}
	if dup, ok := row["duplicate"].(bool); !ok || dup {
		t.Errorf("本机首次出题不应判定为重复，实际 %v", row["duplicate"])
	}
	if got := digStr(t, row, "dedupNote"); !strings.Contains(got, "相似度") {
		t.Errorf("应给出重复检查说明：%q", got)
	}
}
