package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const realReportRoot = "/vol1/1000/Sync/个人材料/论文报告"

func readRealReport(t *testing.T, relPath string) ([]byte, string) {
	t.Helper()
	path := os.Getenv("ZXQ_TEST_REPORT_PATH")
	if path == "" {
		path = filepath.Join(realReportRoot, relPath)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("本机没有真实报告样例（%s）：%v", path, err)
	}
	return raw, filepath.Base(path)
}

// TestUploadRealReportMarkdownFromDirectory 用本地目录里的真实报告（浙大人机A Lab5）走一遍
// 上传 → 证据卡 → 建会话 → 首条诊断，不依赖外部 MinerU 网络。
func TestUploadRealReportMarkdownFromDirectory(t *testing.T) {
	raw, name := readRealReport(t, "浙大人机A_sky_lab5/report/report.md")
	h, _ := newMaterialTestHandler(t)
	t.Setenv("ZXQ_MINERU_DISABLED", "true")

	rec, body := uploadFileBytes(t, h, name, raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("上传真实报告失败：%d %s", rec.Code, rec.Body.String())
	}
	if status := digStr(t, body, "material", "status"); status != "parsed" {
		t.Fatalf("真实 Markdown 报告应解析成功，实际 %s：%s", status, rec.Body.String())
	}
	ev := dig(body, "material", "evidence").(map[string]any)
	if title, _ := ev["title"].(string); title == "" {
		t.Error("真实报告应抽取到标题")
	}
	if profile, _ := ev["profile"].(string); profile == "" {
		t.Error("真实报告应给出任务画像或通用项目")
	}
	if results, _ := ev["keyResults"].([]any); len(results) == 0 {
		t.Errorf("真实报告应抽取到关键结果：%v", ev)
	}
	if types, _ := ev["evidenceTypes"].([]any); len(types) == 0 {
		t.Error("真实报告应识别出证据类型")
	}
	matID := digStr(t, body, "material", "id")
	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("从真实报告创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sid := digStr(t, created, "session", "id")
	rec, chat := do(t, h, http.MethodPost, "/api/sessions/"+sid+"/chat", map[string]any{
		"message": "我理解这次实验比较了 LSTM 与手写 RNN，梯度裁剪能让训练更稳定，因为报告里有损失和梯度数据。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("真实报告对话失败：%d %s", rec.Code, rec.Body.String())
	}
	if findMessage(digList(t, chat, "messages"), "diagnosis") == nil {
		t.Fatalf("真实报告首条回复应生成诊断卡：%v", digList(t, chat, "messages"))
	}
	if got := digStr(t, chat, "session", "diagnosis", "taskType"); got == "" {
		t.Error("诊断应带有任务类型")
	}
}

// TestUploadRealReportPDFWithMinerU 用本地目录里的真实 PDF 报告（浙大人机A Lab6 Agentic RAG）
// 走完整上传 → MinerU 外部解析 → 证据卡 → 建会话 → 对话流程。
// 需要网络访问 MinerU，默认跳过；运行：ZXQ_TEST_MINERU=1 go test ./internal/api -run TestUploadRealReportPDFWithMinerU -v
func TestUploadRealReportPDFWithMinerU(t *testing.T) {
	if os.Getenv("ZXQ_TEST_MINERU") != "1" {
		t.Skip("未设置 ZXQ_TEST_MINERU=1，跳过真实 MinerU 联网测试")
	}
	t.Setenv("ZXQ_MINERU_DISABLED", "false")
	raw, name := readRealReport(t, "浙大人机A_sky_lab6/report/build/lab_report.pdf")
	h, _ := newMaterialTestHandler(t)

	rec, body := uploadFileBytes(t, h, name, raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("上传真实 PDF 失败：%d %s", rec.Code, rec.Body.String())
	}
	matID := digStr(t, body, "material", "id")
	status := digStr(t, body, "material", "status")
	deadline := time.Now().Add(150 * time.Second)
	for status == "parsing" && time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		r, got := do(t, h, http.MethodGet, "/api/materials/"+matID, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("轮询材料状态失败：%d %s", r.Code, r.Body.String())
		}
		status = digStr(t, got, "material", "status")
		body = got
	}
	if status != "parsed" {
		t.Fatalf("MinerU 解析未成功（status=%s）：%v", status, dig(body, "material", "error"))
	}
	source := digStr(t, body, "material", "parseSource")
	if source != "mineru-agent" && source != "mineru-standard" {
		t.Errorf("真实 PDF 应通过 MinerU 解析，来源为 %s", source)
	}
	markdown := digStr(t, body, "material", "markdown")
	if strings.Contains(markdown, "<table") {
		t.Error("MinerU 输出的 HTML 表格应转换为 Markdown 表格")
	}
	if !strings.Contains(markdown, "西游记") && !strings.Contains(strings.ToLower(markdown), "rag") {
		t.Errorf("解析出的报告应包含原 PDF 的内容（西游记/RAG），实际开头：%q", firstRunes(markdown, 120))
	}
	ev, _ := dig(body, "material", "evidence").(map[string]any)
	if ev == nil {
		t.Fatal("真实 PDF 应生成证据卡")
	}
	if claim, _ := ev["coreClaim"].(string); claim == "" {
		if goal, _ := ev["goal"].(string); goal == "" {
			t.Errorf("真实报告证据卡应至少抽出目标或核心声明：%v", ev)
		}
	}
	if results, _ := ev["keyResults"].([]any); len(results) == 0 {
		t.Errorf("真实报告证据卡应抽出关键结果：%v", ev)
	} else {
		for _, item := range results {
			if m, ok := item.(map[string]any); ok {
				if v, _ := m["value"].(string); strings.Contains(v, "<table") || strings.Contains(v, "<tr") {
					t.Errorf("关键结果不应保留 HTML 表格标记：%q", firstRunes(v, 80))
				}
			}
		}
	}
	if profile := digStr(t, body, "material", "evidence", "profileLabel"); profile == "" {
		t.Error("证据卡应给出画像标签")
	}

	rec, created := do(t, h, http.MethodPost, "/api/materials/"+matID+"/sessions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("从真实 PDF 创建会话失败：%d %s", rec.Code, rec.Body.String())
	}
	sid := digStr(t, created, "session", "id")
	rec, chat := do(t, h, http.MethodPost, "/api/sessions/"+sid+"/chat", map[string]any{
		"message": "我认为这个 RAG 小助手能给出可溯源的答案，因为报告里说回答都引用了具体章回。",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("真实 PDF 对话失败：%d %s", rec.Code, rec.Body.String())
	}
	if findMessage(digList(t, chat, "messages"), "diagnosis") == nil {
		t.Fatal("真实 PDF 首条回复应生成诊断卡")
	}
	if got := digStr(t, chat, "session", "diagnosis", "taskType"); got != "generic" {
		t.Errorf("RAG 报告应按通用项目处理，实际 %s", got)
	}
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
