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
