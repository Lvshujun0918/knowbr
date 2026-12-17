package api_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"knowbr/server/internal/api"
	"knowbr/server/internal/services"
	"knowbr/server/internal/store"
)

// newTestHandlerWithHEAD 返回与生产一致入口（含 HEAD 复用 GET）。
func newTestHandlerWithHEAD(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "deploy.db"))
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	srv := api.NewServer(st, api.Config{Version: "test"}, services.NewLLMClient(services.LLMConfig{}))
	return srv.Handler()
}

// 健康检查与 CDN 探测常用 HEAD，不能被当成「接口不存在」。
func TestHeadReusesGetRoutes(t *testing.T) {
	h := newTestHandlerWithHEAD(t)
	for _, path := range []string{"/api/health", "/api/meta", "/api/demo/report.pdf"} {
		req := httptest.NewRequest(http.MethodHead, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("HEAD %s 应返回 200，实际 %d", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct == "" {
			t.Errorf("HEAD %s 缺少 Content-Type", path)
		}
	}
}

// 接口响应不能进 CDN 缓存：否则健康检查与 404 会一直停在旧结果上。
func TestAPIResponsesAreNotCached(t *testing.T) {
	h := newTestHandlerWithHEAD(t)
	for _, path := range []string{"/api/health", "/api/meta", "/api/not-found"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s 的 Cache-Control 应为 no-store，实际 %q", path, got)
		}
	}
}
