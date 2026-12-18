package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"knowbr/server/internal/api"
	"knowbr/server/internal/services"
	"knowbr/server/internal/store"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

func newTestHandler(t *testing.T, dbPath string) http.Handler {
	t.Helper()
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	llm := services.NewLLMClient(services.LLMConfig{})
	srv := api.NewServer(st, api.Config{Version: "test"}, llm)
	return srv.Router()
}

func do(t *testing.T, h http.Handler, method, path string, payload any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var body *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("序列化请求失败：%v", err)
		}
		body = bytes.NewReader(raw)
	} else {
		body = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("响应不是 JSON（%s）：%s", path, rec.Body.String())
		}
	}
	return rec, out
}

// waitMaterialReady 轮询材料直到异步解析完成（parsed/failed），返回材料接口的最新响应体。
func waitMaterialReady(t *testing.T, h http.Handler, body map[string]any) map[string]any {
	t.Helper()
	status, _ := dig(body, "material", "status").(string)
	if status != "parsing" {
		return body
	}
	id, _ := dig(body, "material", "id").(string)
	if id == "" {
		t.Fatalf("解析中的材料缺少 id：%v", body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec, got := do(t, h, http.MethodGet, "/api/materials/"+id, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("轮询材料状态失败：%d %s", rec.Code, rec.Body.String())
		}
		status, _ = dig(got, "material", "status").(string)
		if status != "parsing" {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待材料异步解析超时：%s（status=%s）", id, status)
	return body
}

// dig 按路径读取响应字段，缺失时返回 nil。
func dig(m map[string]any, path ...string) any {
	var cur any = m
	for _, key := range path {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = obj[key]
		if !ok {
			return nil
		}
	}
	return cur
}

func digStr(t *testing.T, m map[string]any, path ...string) string {
	t.Helper()
	v, ok := dig(m, path...).(string)
	if !ok {
		t.Fatalf("字段 %s 不是字符串：%v", strings.Join(path, "."), dig(m, path...))
	}
	return v
}

func digNum(t *testing.T, m map[string]any, path ...string) float64 {
	t.Helper()
	v, ok := dig(m, path...).(float64)
	if !ok {
		t.Fatalf("字段 %s 不是数字：%v", strings.Join(path, "."), dig(m, path...))
	}
	return v
}

func digList(t *testing.T, m map[string]any, path ...string) []any {
	t.Helper()
	v, ok := dig(m, path...).([]any)
	if !ok {
		t.Fatalf("字段 %s 不是数组：%v", strings.Join(path, "."), dig(m, path...))
	}
	return v
}

// createChatSession 通过上传 Markdown + 首条对话创建一条新流程会话。
func createChatSession(t *testing.T, h http.Handler, filename, markdown, explanation string) (string, string) {
	t.Helper()
	rec, body := uploadFileBytes(t, h, filename, []byte(markdown))
	if rec.Code != http.StatusOK {
		t.Fatalf("上传材料失败：%d %s", rec.Code, rec.Body.String())
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sid := digStr(t, created, "session", "id")
	if strings.TrimSpace(explanation) != "" {
		rec, chat := do(t, h, http.MethodPost, "/api/sessions/"+sid+"/chat", map[string]any{"message": explanation})
		if rec.Code != http.StatusOK {
			t.Fatalf("首条对话失败：%d %s", rec.Code, rec.Body.String())
		}
		if dig(chat, "session", "diagnosis") == nil {
			t.Fatalf("首条回复后应生成诊断：%v", chat)
		}
	}
	return matID, sid
}
