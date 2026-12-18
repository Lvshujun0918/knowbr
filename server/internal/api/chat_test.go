package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func createMaterialSession(t *testing.T, h http.Handler) (string, string) {
	t.Helper()
	rec, body := uploadFileBytes(t, h, "soil_report.md", []byte(testReportMarkdown))
	if rec.Code != http.StatusOK {
		t.Fatalf("上传材料失败：%d %s", rec.Code, rec.Body.String())
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	return matID, digStr(t, created, "session", "id")
}

func findMessage(messages []any, kind string) map[string]any {
	for _, m := range messages {
		item, ok := m.(map[string]any)
		if ok && item["kind"] == kind {
			return item
		}
	}
	return nil
}

func TestChatFlowFromMaterialThroughTransfer(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	_, sessionID := createMaterialSession(t, h)

	rec, chat := do(t, h, http.MethodGet, "/api/sessions/"+sessionID+"/chat", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("读取对话失败：%d %s", rec.Code, rec.Body.String())
	}
	msgs := digList(t, chat, "messages")
	if len(msgs) != 1 {
		t.Fatalf("创建会话后应有一条开场消息，实际 %d", len(msgs))
	}
	if role := digStr(t, msgs[0].(map[string]any), "role"); role != "assistant" {
		t.Errorf("开场消息应为 assistant，实际 %s", role)
	}

	// 首条消息：学生自己的判断，触发诊断卡与反问。
	rec, first := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat", map[string]any{
		"message": "我认为早晨的土壤湿度更高，因为报告表格里北门花坛早晨 38.2、傍晚 31.5，说明早晨湿度更高。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("首条对话失败：%d %s", rec.Code, rec.Body.String())
	}
	msgs = digList(t, first, "messages")
	if findMessage(msgs, "diagnosis") == nil {
		t.Fatalf("首条回复后应出现诊断卡：%v", msgs)
	}
	if got := digStr(t, first, "session", "experiment", "studentInitialExplanation"); !strings.Contains(got, "早晨") {
		t.Errorf("首条消息应记入学生解释，实际 %q", got)
	}
	if taskType := digStr(t, first, "session", "diagnosis", "taskType"); taskType != "generic" {
		t.Errorf("通用报告诊断任务类型应为 generic，实际 %s", taskType)
	}
	if claims := digList(t, first, "session", "diagnosis", "claims"); len(claims) == 0 {
		t.Error("通用诊断也应有逐条主张")
	}

	// 后续提问：规则模式下应摘录报告证据，不自由编造。
	rec, asked := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat", map[string]any{
		"message": "报告里北门花坛的湿度是多少？",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提问失败：%d %s", rec.Code, rec.Body.String())
	}
	msgs = digList(t, asked, "messages")
	last := msgs[len(msgs)-1].(map[string]any)
	if !strings.Contains(digStr(t, last, "content"), "规则模式") || !strings.Contains(digStr(t, last, "content"), "38.2") {
		t.Errorf("规则模式回答应说明限制并摘录报告中的数字：%v", last["content"])
	}

	// 提示
	rec, hinted := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "hint"})
	if rec.Code != http.StatusOK {
		t.Fatalf("请求提示失败：%d %s", rec.Code, rec.Body.String())
	}
	if findMessage(digList(t, hinted, "messages"), "hint") == nil {
		t.Error("应出现提示卡")
	}
	if lvl := digNum(t, hinted, "session", "hintState", "nextLevel"); lvl < 2 {
		t.Errorf("提示后下一等级应推进：%v", lvl)
	}

	// 修正解释
	rec, revised := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{
		"action":  "revision",
		"content": "我重新看了报告：早晨测量值整体高于傍晚，例如北门花坛 38.2 高于 31.5，所以我认为早晨湿度更高；但这个结论只基于 6 个采样点。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交修正失败：%d %s", rec.Code, rec.Body.String())
	}
	if findMessage(digList(t, revised, "messages"), "revision") == nil {
		t.Error("应出现修正反馈卡")
	}

	// 迁移题：作答前不泄露参考答案
	rec, transfer := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "transfer"})
	if rec.Code != http.StatusOK {
		t.Fatalf("开始迁移测试失败：%d %s", rec.Code, rec.Body.String())
	}
	tq := findMessage(digList(t, transfer, "messages"), "transfer_question")
	if tq == nil {
		t.Fatal("应出现迁移题卡片")
	}
	if ref, _ := dig(tq, "payload", "referenceAnswer").(string); ref != "" {
		t.Errorf("作答前不应返回参考答案：%q", ref)
	}
	if q := digStr(t, tq, "payload", "question"); q == "" {
		t.Error("迁移题应有题干")
	}

	// 提交答案：评分并给出参考答案，同时记录一句话作答理由
	rationale := "比较早晚测量值与样本量，说明结论适用范围。"
	rec, scored := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{
		"action":    "transfer_answer",
		"answer":    "我会重新核对样本量与测量条件，并说明这个结论只在当前调查范围内成立。",
		"rationale": rationale,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交迁移答案失败：%d %s", rec.Code, rec.Body.String())
	}
	tr := findMessage(digList(t, scored, "messages"), "transfer_result")
	if tr == nil {
		t.Fatal("应出现迁移评分卡")
	}
	if answered, _ := dig(tr, "payload", "answered").(bool); !answered {
		t.Error("评分卡应标记已作答")
	}
	if dig(scored, "session", "transferScore") == nil {
		t.Error("会话应记录迁移得分")
	}
	if got := digStr(t, scored, "session", "transfer", "rationale"); got != rationale {
		t.Errorf("会话应保存迁移题作答理由，实际 %q", got)
	}

	// 完成学习：生成摘要卡
	rec, done := do(t, h, http.MethodPost, "/api/sessions/"+sessionID+"/chat/action", map[string]any{"action": "complete"})
	if rec.Code != http.StatusOK {
		t.Fatalf("完成学习失败：%d %s", rec.Code, rec.Body.String())
	}
	if findMessage(digList(t, done, "messages"), "summary") == nil {
		t.Error("应出现学习摘要卡")
	}
	if status := digStr(t, done, "session", "status"); status != "completed" {
		t.Errorf("完成后状态应为 completed，实际 %s", status)
	}
	// 对话消息持久化：重新读取仍包含全部卡片
	rec, reloaded := do(t, h, http.MethodGet, "/api/sessions/"+sessionID+"/chat", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("重新读取对话失败：%d", rec.Code)
	}
	if n := len(digList(t, reloaded, "messages")); n < 8 {
		t.Errorf("对话消息应完整持久化，实际 %d 条", n)
	}
	// 教师视图仍能读到该记录
	rec, overview := do(t, h, http.MethodGet, "/api/teacher/overview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("教师视图读取失败：%d", rec.Code)
	}
	var matched map[string]any
	for _, item := range digList(t, overview, "records") {
		recMap := item.(map[string]any)
		if recObj, ok := recMap["record"].(map[string]any); ok && recObj["id"] == sessionID {
			matched = recMap
			break
		}
	}
	if matched == nil {
		t.Fatal("教师视图应包含从材料创建的会话")
	}
	if got := digStr(t, matched, "transferRationale"); got != rationale {
		t.Errorf("教师视图应返回迁移题作答理由，实际 %q", got)
	}
	if questions := digList(t, matched, "verificationQuestions"); len(questions) == 0 {
		t.Error("教师视图应返回口头复核追问建议")
	}
}
