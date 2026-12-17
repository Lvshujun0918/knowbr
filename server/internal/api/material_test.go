package api_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"

	"testing"

	"knowbr/server/internal/api"
	"knowbr/server/internal/services"
	"knowbr/server/internal/store"
)

const testReportMarkdown = `# 社区花园土壤湿度调查

## 研究目标

了解小区内不同位置土壤湿度的差异。

## 调查方法

在 6 个采样点分别在早晨与傍晚测量，每个点测 3 次。

## 结果

| 采样点 | 早晨湿度 | 傍晚湿度 |
| --- | --- | --- |
| 北门花坛 | 38.2 | 31.5 |
| 中心草坪 | 45.0 | 36.8 |

## 局限

样本点较少，尚未考虑降雨影响。
`

func newMaterialTestHandler(t *testing.T) (http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "materials.db"))
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	srv := api.NewServer(st, api.Config{Version: "test", MaterialDir: filepath.Join(dir, "materials")}, services.NewLLMClient(services.LLMConfig{}))
	return srv.Router(), dir
}

func TestPastedMaterialCreatesEvidenceAndSession(t *testing.T) {
	h, _ := newMaterialTestHandler(t)

	rec, body := do(t, h, http.MethodPost, "/api/materials", map[string]any{
		"title":   "土壤湿度调查",
		"content": testReportMarkdown,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("创建材料失败：%d %s", rec.Code, rec.Body.String())
	}
	if status := digStr(t, body, "material", "status"); status != "parsed" {
		t.Fatalf("粘贴文本应直接 parsed，实际 %s", status)
	}
	matID := digStr(t, body, "material", "id")
	if profile := digStr(t, body, "material", "evidence", "profile"); profile != "generic" {
		t.Errorf("无法归类的报告应走通用画像，实际 %s", profile)
	}
	if claim := digStr(t, body, "material", "evidence", "goal"); !strings.Contains(claim, "土壤湿度") {
		t.Errorf("应抽出研究目标，实际 %q", claim)
	}
	if dig(body, "material", "evidence", "keyResults") == nil {
		t.Error("应抽出关键结果")
	}

	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("从材料创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sessionID := digStr(t, created, "session", "id")
	if rec, got := do(t, h, http.MethodGet, "/api/sessions/"+sessionID, nil); rec.Code != http.StatusOK || dig(got, "session", "material", "evidence") == nil {
		t.Errorf("读取会话详情应带材料证据：%d %s", rec.Code, rec.Body.String())
	}
	if got := digStr(t, created, "session", "materialId"); got != matID {
		t.Errorf("会话应关联材料 %s，实际 %s", matID, got)
	}
	if dig(created, "session", "material", "evidence") == nil {
		t.Error("会话详情应带上材料证据卡")
	}
	if dig(created, "session", "diagnosis", "taskType") != "generic" {
		t.Errorf("通用项目诊断任务类型应为 generic：%v", dig(created, "session", "diagnosis", "taskType"))
	}
	// 旧流程要求立即有学生解释；从材料进入对话时解释由首条对话收集，因此初始可以为空。
	if digStr(t, created, "session", "experiment", "experimentTitle") == "" {
		t.Error("会话标题应来自材料")
	}
}

func TestUploadMarkdownUsesLocalExtraction(t *testing.T) {
	h, dir := newMaterialTestHandler(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "soil_report.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(testReportMarkdown))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/materials", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("上传 Markdown 失败：%d %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if digStr(t, body, "material", "status") != "parsed" {
		t.Fatalf("Markdown 应本地解析成功：%s", rec.Body.String())
	}
	if src := digStr(t, body, "material", "parseSource"); src != "local-md" {
		t.Errorf("解析来源应为 local-md，实际 %s", src)
	}
	if _, err := filepath.Glob(filepath.Join(dir, "materials", "**", "*.md")); err != nil {
		t.Errorf("上传文件应保存到材料目录：%v", err)
	}
}

func TestUploadPDFWithoutMinerUFailsGracefully(t *testing.T) {
	t.Setenv("ZXQ_MINERU_DISABLED", "true")
	h, _ := newMaterialTestHandler(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "report.pdf")
	_, _ = fw.Write([]byte("%PDF-1.4 fake"))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/materials", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PDF 失败也应返回材料记录：%d %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if status := digStr(t, body, "material", "status"); status != "failed" {
		t.Errorf("未启用 MinerU 时 PDF 应为 failed，实际 %s", status)
	}
	if msg := digStr(t, body, "material", "error"); !strings.Contains(msg, "粘贴") {
		t.Errorf("错误信息应提示粘贴文本降级：%q", msg)
	}
}
