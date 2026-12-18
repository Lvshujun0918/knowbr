package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"knowbr/server/internal/api"
	"knowbr/server/internal/services"
	"knowbr/server/internal/store"
)

// 内置演示报告的大模型证据卡按内容缓存：第二次载入同一演示不再重复等待模型抽取。
func TestDemoEvidenceCardIsCached(t *testing.T) {
	var calls int32
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		system := ""
		if len(req.Messages) > 0 {
			system = req.Messages[0].Content
		}
		content := `{}`
		if strings.Contains(system, "证据抽取助手") {
			atomic.AddInt32(&calls, 1)
			content = `{
				"title": "校园报修工单优先级三分类实验报告",
				"profile": "generic",
				"goal": "比较三分类模型效果",
				"coreClaim": "模型只预测多数类",
				"method": "在三分类工单数据上训练模型",
				"data": "工单数据",
				"keyResults": [],
				"limitations": ["样本有限"],
				"openQuestions": [],
				"evidenceTypes": [],
				"artifacts": [],
				"claims": [],
				"fieldAnchors": {}
			}`
		}
		body, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": content}}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer mockSrv.Close()
	client := services.NewLLMClient(services.LLMConfig{
		Enabled: true, BaseURL: mockSrv.URL, APIKey: "test-key", Model: "mock-model", Timeout: 5 * time.Second,
	})

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "demo-cache.db"))
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	srv := api.NewServer(st, api.Config{Version: "test", MaterialDir: filepath.Join(dir, "materials")}, client)
	h := srv.Router()

	load := func() map[string]any {
		rec, body := do(t, h, http.MethodPost, "/api/demo/materials?case=classification", map[string]any{})
		if rec.Code != http.StatusOK {
			t.Fatalf("创建演示材料失败：%d %s", rec.Code, rec.Body.String())
		}
		body = waitMaterialReady(t, h, body)
		if status := digStr(t, body, "material", "status"); status != "parsed" {
			t.Fatalf("演示材料应解析完成，实际 %s", status)
		}
		return body
	}

	first := load()
	if got := digStr(t, first, "material", "evidence", "extractionSource"); got != "llm" {
		t.Fatalf("第一次应走模型抽取：%q", got)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("第一次应调用模型 1 次，实际 %d", got)
	}
	second := load()
	if got := digStr(t, second, "material", "evidence", "extractionSource"); got != "llm" {
		t.Fatalf("第二次应复用模型证据卡：%q", got)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("第二次载入演示不应再次调用模型，实际累计 %d 次", got)
	}
	if got := digStr(t, second, "material", "evidence", "goal"); got != "比较三分类模型效果" {
		t.Errorf("缓存证据卡内容不对：%q", got)
	}
}
