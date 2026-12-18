package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 演示接口在 Accept: text/event-stream 下走 SSE：先返回 progress，再用 result 事件返回解析中的演示材料。
func TestDemoMaterialSupportsSSE(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	req := httptest.NewRequest(http.MethodPost, "/api/demo/materials", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("SSE 演示接口状态码应为 200：%d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("演示接口应返回 text/event-stream，实际 %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: progress") || !strings.Contains(body, "event: result") {
		t.Fatalf("演示接口应包含 progress 与 result 事件：%s", body)
	}
	if !strings.Contains(body, `"status":"parsing"`) || !strings.Contains(body, `"isDemo":true`) {
		t.Fatalf("result 事件应包含解析中的演示材料：%s", body)
	}
}

func parseSSERoutes(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, block := range strings.Split(body, "\n\n") {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		event := "message"
		var dataText string
		for _, line := range strings.Split(block, "\n") {
			if strings.HasPrefix(line, "event:") {
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				dataText = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			}
		}
		if dataText == "" {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(dataText), &data); err != nil {
			t.Fatalf("SSE data 不是 JSON：%s", block)
		}
		data["__event"] = event
		out = append(out, data)
	}
	return out
}

// 对话问答走 SSE 时，ask.answer 按 token 推送 delta 事件，并在 result 中返回完整消息。
func TestSSEChatStreamsAnswerDeltas(t *testing.T) {
	t.Setenv("ZXQ_AGENT_ENGINES", "rule")
	mockSrv, client := mockCapabilityLLM(t)
	defer mockSrv.Close()
	h := newLLMTestHandler(t, client)

	rec, body := uploadFileBytes(t, h, "soil_report.md", []byte(testReportMarkdown))
	if rec.Code != http.StatusOK {
		t.Fatalf("上传材料失败：%d %s", rec.Code, rec.Body.String())
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sid := digStr(t, created, "session", "id")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+sid+"/chat", map[string]any{
		"message": "我认为早晨的土壤湿度更高。",
	}); rec.Code != http.StatusOK {
		t.Fatalf("首条对话失败：%d %s", rec.Code, rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sid+"/chat", strings.NewReader(`{"message":"报告里早晨和傍晚湿度有什么差异？"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("SSE 对话状态码应为 200：%d %s", rec2.Code, rec2.Body.String())
	}
	events := parseSSERoutes(t, rec2.Body.String())
	var deltaText strings.Builder
	deltaCount := 0
	var result map[string]any
	for _, ev := range events {
		switch ev["__event"] {
		case "delta":
			if ev["capability"] != "ask.answer" {
				t.Errorf("delta 应标记 ask.answer，实际 %v", ev["capability"])
			}
			text, _ := ev["text"].(string)
			deltaText.WriteString(text)
			deltaCount++
		case "result":
			result = ev
		}
	}
	if deltaCount < 2 {
		t.Errorf("应至少收到 2 个 delta 事件，实际 %d：%s", deltaCount, rec2.Body.String())
	}
	want := "早晨的土壤湿度更高，因为北门花坛早晨 38.2、傍晚 31.5。"
	if deltaText.String() != want {
		t.Errorf("delta 拼接应等于完整回答：%q", deltaText.String())
	}
	if result == nil {
		t.Fatalf("应收到 result 事件：%s", rec2.Body.String())
	}
	if !strings.Contains(rec2.Body.String(), want) {
		t.Errorf("result 事件应包含完整回答消息：%s", rec2.Body.String())
	}
}

// 首条对话走 SSE 时，学习诊断卡按字段推送增量：mainIssue、reasoning、claims 判断、nextStep 等。
func TestSSEFirstChatStreamsDiagnosisFields(t *testing.T) {
	t.Setenv("ZXQ_AGENT_ENGINES", "rule")
	mockSrv, client := mockCapabilityLLM(t)
	defer mockSrv.Close()
	h := newLLMTestHandler(t, client)

	rec, body := uploadFileBytes(t, h, "soil_report.md", []byte(testReportMarkdown))
	if rec.Code != http.StatusOK {
		t.Fatalf("上传材料失败：%d %s", rec.Code, rec.Body.String())
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sid := digStr(t, created, "session", "id")

	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sid+"/chat", strings.NewReader(`{"message":"我认为早晨的土壤湿度更高，因为北门花坛早晨 38.2 高于傍晚 31.5。"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("SSE 首条对话状态码应为 200：%d %s", rec2.Code, rec2.Body.String())
	}
	events := parseSSERoutes(t, rec2.Body.String())
	fields := map[string]string{}
	var result map[string]any
	for _, ev := range events {
		switch ev["__event"] {
		case "delta":
			if ev["capability"] != "diagnosis.analyze" {
				t.Errorf("首条对话 delta 能力应为 diagnosis.analyze，实际 %v", ev["capability"])
			}
			field, _ := ev["field"].(string)
			text, _ := ev["text"].(string)
			if field == "" {
				t.Errorf("结构化诊断 delta 应带 field：%v", ev)
			}
			fields[field] += text
		case "result":
			result = ev
		}
	}
	for field, want := range map[string]string{
		"mainIssue":              "学生引用了表格数值支持判断，但尚未说明结论的测量条件与样本局限。",
		"reasoning":              "解释能对应报告中的采样点与数值，属于有依据的初步判断，但证据边界还需要补充。",
		"nextStep":               "请说明这些测量值的条件与样本量对结论的限制。",
		"claims[0].judgment":     "能引用报告数值支持结论，但未说明局限。",
		"claims[0].nextQuestion": "这些数据能支持多大的范围？",
	} {
		if fields[field] != want {
			t.Errorf("诊断字段 %s 流式内容不对：\n got=%q\nwant=%q", field, fields[field], want)
		}
	}
	if result == nil || !strings.Contains(rec2.Body.String(), "学习诊断") {
		t.Fatalf("应返回最终 result 事件：%s", rec2.Body.String())
	}
}

// 迁移题生成走 SSE 时只推送题干相关字段，作答前不能把参考答案/期望要点推给前端。
func TestSSETransferStreamsQuestionWithoutReferenceAnswer(t *testing.T) {
	t.Setenv("ZXQ_AGENT_ENGINES", "rule")
	mockSrv, client := mockCapabilityLLM(t)
	defer mockSrv.Close()
	h := newLLMTestHandler(t, client)

	rec, body := uploadFileBytes(t, h, "soil_report.md", []byte(testReportMarkdown))
	if rec.Code != http.StatusOK {
		t.Fatalf("上传材料失败：%d %s", rec.Code, rec.Body.String())
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sid := digStr(t, created, "session", "id")
	if rec, _ := do(t, h, http.MethodPost, "/api/sessions/"+sid+"/chat", map[string]any{
		"message": "我认为早晨的土壤湿度更高。",
	}); rec.Code != http.StatusOK {
		t.Fatalf("首条对话失败：%d %s", rec.Code, rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/api/sessions/"+sid+"/chat/action", strings.NewReader(`{"action":"transfer"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("SSE 迁移出题状态码应为 200：%d %s", rec2.Code, rec2.Body.String())
	}
	raw := rec2.Body.String()
	events := parseSSERoutes(t, raw)
	fields := map[string]string{}
	for _, ev := range events {
		if ev["__event"] != "delta" {
			continue
		}
		if ev["capability"] != "transfer.generate" {
			t.Errorf("迁移出题 delta 能力应为 transfer.generate，实际 %v", ev["capability"])
		}
		field, _ := ev["field"].(string)
		text, _ := ev["text"].(string)
		fields[field] += text
		if strings.Contains(field, "referenceAnswer") || strings.Contains(field, "expectedPoints") {
			t.Errorf("敏感字段不应流式推送：%s", field)
		}
	}
	for field, want := range map[string]string{
		"context":         "某图书馆在不同楼层各选 4 个区域，分别在工作日上午与下午记录座位使用数量。",
		"question":        "根据这些记录，如何判断上午与下午的座位利用率差异？请说明需要的证据与结论边界。",
		"rubric[0].title": "明确比较目标与数据条件",
		"requiredData[0]": "每层 4 个区域、上午与下午各一次记录",
	} {
		if fields[field] != want {
			t.Errorf("迁移题字段 %s 流式内容不对：%q", field, fields[field])
		}
	}
	const sensitiveAnswer = "应比较同一区域的上午与下午利用率，说明楼层与时间段条件，并指出样本量与重复测量限制了结论范围。"
	if strings.Contains(raw, sensitiveAnswer) {
		t.Errorf("作答前 SSE 响应泄露了参考答案：%s", raw)
	}
	if strings.Contains(raw, `"referenceAnswer"`) {
		t.Errorf("作答前 SSE 响应不应包含 referenceAnswer 字段：%s", raw)
	}
}
