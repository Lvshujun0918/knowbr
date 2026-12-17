package api_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

// favicon 必须作为 SVG 返回；落到单页回退会被当成 HTML，浏览器解析失败后图标空白。
func TestFaviconServedAsSVG(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatalf("写入 index.html 失败：%v", err)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 24 24"></svg>`
	if err := os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte(svg), 0o644); err != nil {
		t.Fatalf("写入 favicon.svg 失败：%v", err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "favicon.db"))
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	srv := api.NewServer(st, api.Config{Version: "test", WebDist: dir}, services.NewLLMClient(services.LLMConfig{}))
	req := httptest.NewRequest(http.MethodGet, "/favicon.svg", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /favicon.svg 应返回 200，实际 %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Errorf("favicon Content-Type 应为 image/svg+xml，实际 %q", ct)
	}
	if rec.Body.String() != svg {
		t.Errorf("favicon 响应内容应是 SVG 源文件，实际 %q", rec.Body.String())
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
