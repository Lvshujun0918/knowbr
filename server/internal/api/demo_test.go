package api_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 内置演示模式：使用打包的 PDF 生成演示材料，证据卡可抽取，进入对话后标记 isDemo 与演示模式。
func TestBuiltinDemoMaterialAndPDF(t *testing.T) {
	h, _ := newMaterialTestHandler(t)

	rec, body := do(t, h, http.MethodPost, "/api/demo/materials", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("创建内置演示材料失败：%d %s", rec.Code, rec.Body.String())
	}
	if isDemo, _ := dig(body, "material", "isDemo").(bool); !isDemo {
		t.Error("演示材料应标记 isDemo=true")
	}
	if status := digStr(t, body, "material", "status"); status != "parsing" {
		t.Errorf("演示材料应先返回 parsing 并后台抽取证据卡，实际 %s", status)
	}
	body = waitMaterialReady(t, h, body)
	if status := digStr(t, body, "material", "status"); status != "parsed" {
		t.Errorf("演示材料后台解析后应为 parsed，实际 %s", status)
	}
	title := digStr(t, body, "material", "title")
	if !strings.Contains(title, "三分类") {
		t.Errorf("默认演示材料应来自三分类报告，实际 %q", title)
	}
	if ev := dig(body, "material", "evidence"); ev == nil {
		t.Fatal("演示材料应生成证据卡")
	}
	if markdown := digStr(t, body, "material", "markdown"); !strings.Contains(markdown, "校园报修") {
		t.Error("演示材料应包含三分类报告正文")
	}

	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("从演示材料创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	if isDemo, _ := dig(created, "session", "isDemo").(bool); !isDemo {
		t.Error("演示会话应标记 isDemo=true")
	}
	if mode := digStr(t, created, "session", "mode"); mode != "demo" {
		t.Errorf("演示会话初始模式应为 demo，实际 %s", mode)
	}
	if notice, _ := dig(created, "session", "dataNotice").(string); notice == "" {
		t.Error("演示会话应带数据说明")
	}

	// 内置 PDF 可直接下载/预览。
	req := httptest.NewRequest(http.MethodGet, "/api/demo/report.pdf", nil)
	pdfRec := httptest.NewRecorder()
	h.ServeHTTP(pdfRec, req)
	if pdfRec.Code != http.StatusOK {
		t.Fatalf("下载内置演示 PDF 失败：%d", pdfRec.Code)
	}
	if ct := pdfRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/pdf") {
		t.Errorf("PDF Content-Type 不对：%q", ct)
	}
	if !bytes.HasPrefix(pdfRec.Body.Bytes(), []byte("%PDF")) {
		t.Error("返回内容应为 PDF")
	}
}

// 显式指定 case=rnn 时仍可载入原 RNN 报告。
func TestBuiltinDemoMaterialRNNCase(t *testing.T) {
	h, _ := newMaterialTestHandler(t)
	rec, body := do(t, h, http.MethodPost, "/api/demo/materials?case=rnn", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("创建 RNN 演示材料失败：%d %s", rec.Code, rec.Body.String())
	}
	body = waitMaterialReady(t, h, body)
	if title := digStr(t, body, "material", "title"); !strings.Contains(title, "循环神经网络") {
		t.Errorf("显式 case=rnn 应返回 RNN 报告，实际 %q", title)
	}
}
