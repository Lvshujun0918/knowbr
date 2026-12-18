package api_test

import (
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
