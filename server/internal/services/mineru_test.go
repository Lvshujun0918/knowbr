package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMinerUClientAgentFlow(t *testing.T) {
	var polled atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent/parse/file":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"task_id": "t1", "file_url": srv.URL + "/upload"},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/upload":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/agent/parse/t1":
			if polled.Add(1) == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"state": "running"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"state": "done", "markdown_url": srv.URL + "/result.md"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/result.md":
			_, _ = w.Write([]byte("# 解析结果\n\n准确率 0.90。"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(path, []byte("fake pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	client := NewMinerUClient(MinerUConfig{BaseURL: srv.URL, Timeout: 5 * time.Second, PollInterval: 10 * time.Millisecond})
	md, source, err := client.ParseFile(context.Background(), path, "report.pdf")
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if source != "mineru-agent" {
		t.Errorf("应标记来源 mineru-agent，实际 %s", source)
	}
	if !strings.Contains(md, "解析结果") {
		t.Errorf("解析结果不正确：%q", md)
	}
}

func TestMinerUClientStandardFallbackOnAgentLimit(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f, _ := zw.Create("result/full.md")
	_, _ = f.Write([]byte("# Standard 解析\n\n结果 95.0%。"))
	_ = zw.Close()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" && strings.HasPrefix(r.URL.Path, "/api/v4") {
			t.Errorf("Standard API 请求应带 token：%s", r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/agent/parse/file":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": -30003, "msg": "pages exceed"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v4/file-urls/batch":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"batch_id": "b1", "file_urls": []string{srv.URL + "/upload"}},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/upload":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v4/extract-results/batch/b1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"extract_result": []map[string]any{{
					"file_name": "report.pdf", "state": "done", "full_zip_url": srv.URL + "/result.zip",
				}}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/result.zip":
			_, _ = w.Write(zipBuf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "report.pdf")
	_ = os.WriteFile(path, []byte("fake pdf"), 0o644)
	client := NewMinerUClient(MinerUConfig{
		BaseURL: srv.URL, Token: "test-token", Timeout: 5 * time.Second, PollInterval: 10 * time.Millisecond,
	})
	md, source, err := client.ParseFile(context.Background(), path, "report.pdf")
	if err != nil {
		t.Fatalf("Standard 回退解析失败：%v", err)
	}
	if source != "mineru-standard" {
		t.Errorf("应回退到 mineru-standard，实际 %s", source)
	}
	if !strings.Contains(md, "Standard 解析") {
		t.Errorf("解析结果不正确：%q", md)
	}
}

func TestExtractMarkdownFromZipRejectsTraversal(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("../evil.md")
	_, _ = f.Write([]byte("bad"))
	_ = zw.Close()
	if _, err := extractMarkdownFromZip(buf.Bytes()); err == nil {
		t.Error("应拒绝包含路径穿越的压缩包成员")
	}
}
