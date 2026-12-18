package api_test

import (
	"net/http"
	"strings"
	"testing"
)

// createTeacherSession 用新版上传→对话流程创建一条可用于教师视图测试的会话。
func createTeacherSession(t *testing.T, h http.Handler, explanation string) string {
	t.Helper()
	_, sid := createChatSession(t, h, "soil_report.md", testReportMarkdown, explanation)
	return sid
}

// 教师复核：保存结论、留痕到会话与教师视图、可清除。
func TestTeacherReviewSavesAndClears(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	id := createTeacherSession(t, h, "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5。")

	_, before := do(t, h, http.MethodGet, "/api/sessions/"+id+"/chat", nil)
	issueBefore := digStr(t, before, "session", "mainIssue")

	note := "学生只是没有说明采样点较少这个局限，诊断结论成立。"
	rec, saved := do(t, h, http.MethodPost, "/api/teacher/records/"+id+"/review", map[string]any{
		"verdict":     "partly",
		"note":        note,
		"oralChecked": true,
		"oralNote":    "学生能口头说明 38.2 与 31.5 的对比，并承认样本点较少。",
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
	if oral, _ := dig(saved, "review", "oralChecked").(bool); !oral {
		t.Error("应保留已口头复核标记")
	}
	if got := digStr(t, saved, "review", "oralNote"); !strings.Contains(got, "38.2") {
		t.Errorf("应保留口头复核记录，实际 %q", got)
	}

	// 复核只追加人工判断，不改动机器诊断本身。
	_, got := do(t, h, http.MethodGet, "/api/sessions/"+id+"/chat", nil)
	if got := digStr(t, got, "session", "teacherReview", "note"); got != note {
		t.Errorf("会话应带回复核备注，实际 %q", got)
	}
	if issueAfter := digStr(t, got, "session", "mainIssue"); issueAfter != issueBefore {
		t.Errorf("复核不得改动机器诊断：%q → %q", issueBefore, issueAfter)
	}

	_, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	rows := digList(t, overview, "records")
	if len(rows) == 0 {
		t.Fatal("教师视图应有记录")
	}
	var matched map[string]any
	for _, raw := range rows {
		row := raw.(map[string]any)
		if digStr(t, row, "record", "id") == id {
			matched = row
			break
		}
	}
	if matched == nil {
		t.Fatal("教师视图应包含新创建的记录")
	}
	if got := digStr(t, matched, "record", "teacherReview", "verdictLabel"); got != "部分成立" {
		t.Errorf("记录行应带复核结论，实际 %q", got)
	}
	if opts := digList(t, overview, "reviewOptions"); len(opts) != 3 {
		t.Errorf("接口应返回三个复核选项，实际 %d 个", len(opts))
	}
	reviewed := 0.0
	for _, raw := range digList(t, overview, "byTaskType") {
		reviewed += digNum(t, raw.(map[string]any), "reviewed")
	}
	if reviewed != 1 {
		t.Errorf("按任务类型统计应记 1 条已复核，实际 %v", reviewed)
	}

	// 清除复核后，会话与统计都回到未复核状态。
	if rec, _ := do(t, h, http.MethodDelete, "/api/teacher/records/"+id+"/review", nil); rec.Code != http.StatusOK {
		t.Fatalf("清除复核失败：%d %s", rec.Code, rec.Body.String())
	}
	_, cleared := do(t, h, http.MethodGet, "/api/sessions/"+id+"/chat", nil)
	if review := dig(cleared, "session", "teacherReview"); review != nil {
		t.Errorf("清除后不应再返回复核结论：%v", review)
	}
	_, overview = do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	reviewed = 0
	for _, raw := range digList(t, overview, "byTaskType") {
		reviewed += digNum(t, raw.(map[string]any), "reviewed")
	}
	if reviewed != 0 {
		t.Errorf("清除后统计应归零，实际 %v", reviewed)
	}
}

func TestTeacherReviewValidatesInput(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	id := createTeacherSession(t, h, "我认为早晨的土壤湿度更高，因为报告表格里的 38.2 高于 31.5。")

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
	h, _ := newMaterialTestHandler(t)
	firstID := createTeacherSession(t, h, "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5。")
	secondID := createTeacherSession(t, h, "我认为中心草坪的湿度也高于傍晚，因为 45.0 高于 36.8。")

	_, firstChat := do(t, h, http.MethodGet, "/api/sessions/"+firstID+"/chat", nil)
	firstType := digStr(t, firstChat, "session", "diagnosis", "taskType")

	// 第一条记录连续获取两级提示。
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+firstID+"/chat/action", map[string]any{"action": "hint"}); rec.Code != http.StatusOK {
		t.Fatalf("一级提示失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+firstID+"/chat/action", map[string]any{"action": "hint"}); rec.Code != http.StatusOK {
		t.Fatalf("二级提示失败：%d %s", rec.Code, rec.Body.String())
	}

	// 第二条记录进入迁移测试并作答。
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+secondID+"/chat/action", map[string]any{"action": "transfer"}); rec.Code != http.StatusOK {
		t.Fatalf("生成迁移题失败：%d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+secondID+"/chat/action", map[string]any{
		"action": "transfer_answer",
		"answer": "我会先核对采样点数量与测量条件，再说明这个结论只适用于当前调查范围。",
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
	stat, ok := stats[firstType]
	if !ok {
		t.Fatalf("缺少任务类型的统计：%v", stats)
	}
	if got := digNum(t, stat, "records"); got != 2 {
		t.Errorf("该任务类型应有 2 条记录，实际 %v", got)
	}
	if got := digNum(t, stat, "hintUsed"); got != 1 {
		t.Errorf("应记 1 条用过提示，实际 %v", got)
	}
	if got := digNum(t, stat, "avgTopHintLevel"); got != 2 {
		t.Errorf("平均最高提示等级应为 2，实际 %v", got)
	}
	if got := digNum(t, stat, "transferScored"); got != 1 {
		t.Errorf("应记 1 条作答迁移题，实际 %v", got)
	}
	if rate := digNum(t, stat, "avgTransferRate"); rate < 0 || rate > 1 {
		t.Errorf("得分率应落在 0—1 之间，实际 %v", rate)
	}
}

// 迁移题来源与去重核对：教师视图要能看到来源、相似度与阈值判定。
func TestTeacherTransferChecks(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	id := createTeacherSession(t, h, "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5。")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+id+"/chat/action", map[string]any{"action": "transfer"}); rec.Code != http.StatusOK {
		t.Fatalf("生成迁移题失败：%d %s", rec.Code, rec.Body.String())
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
