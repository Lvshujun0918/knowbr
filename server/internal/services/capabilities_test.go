package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 所有内置能力都已登记，且对应的版本化提示模板可以加载并渲染。
func TestCapabilityRegistryAndPromptTemplates(t *testing.T) {
	infos := CapabilityInfos()
	if len(infos) < 6 {
		t.Fatalf("能力注册表至少应包含 6 项，实际 %d", len(infos))
	}
	want := map[string]string{
		"diagnosis.enhance": PromptDiagnosisEnhance,
		"summary.enhance":   PromptSummaryEnhance,
		"ask.answer":        PromptAnswerQuestion,
		"hint.enhance":      PromptHintEnhance,
		"agent.single_shot": PromptDecisionSingleShot,
		"agent.react":       PromptDecisionReAct,
	}
	for name, promptID := range want {
		info, ok := CapabilityInfoByName(name)
		if !ok {
			t.Errorf("缺少能力 %s", name)
			continue
		}
		if info.PromptID != promptID || info.PromptVersion != PromptVersionV1 {
			t.Errorf("能力 %s 提示版本登记错误：%+v", name, info)
		}
		if _, _, err := renderPrompt(info.PromptID, info.PromptVersion, map[string]any{
			"Facts": "测试事实", "MaxRunes": 100, "Tools": "- permitted_actions：返回动作",
			"TaskType": "分类", "Status": "tutoring", "MainIssue": "测试问题",
			"Points": "知识点", "Candidates": "give_hint", "TaskNote": "测试约束",
		}); err != nil {
			t.Errorf("提示模板 %s.%s 无法渲染：%v", info.PromptID, info.PromptVersion, err)
		}
	}
	if _, _, err := renderPrompt("not_exists", PromptVersionV1, nil); err == nil {
		t.Error("不存在的提示模板应报错")
	}
	// 重复登记能力应被拒绝，防止扩展时静默覆盖。
	if err := RegisterCapabilityInfo(CapabilityInfo{Name: "test.duplicate", PromptID: "x", PromptVersion: "v1"}); err != nil {
		t.Fatalf("首次登记应成功：%v", err)
	}
	if err := RegisterCapabilityInfo(CapabilityInfo{Name: "test.duplicate", PromptID: "x", PromptVersion: "v1"}); err == nil {
		t.Error("重复登记能力应报错")
	}
}

// ExecuteCapability 统一记录能力名、提示编号/版本、模型与 usage，调用方无需重复拼装。
func TestExecuteCapabilityRecordsPromptMetaAndUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"本次记录显示，学生在整体准确率与逐类指标之间尚未建立联系，建议教师结合类别分布再讲解一次准确率的适用条件。"}}],"usage":{"prompt_tokens":9,"completion_tokens":5,"total_tokens":14}}`))
	}))
	defer srv.Close()
	client := NewLLMClient(LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 3 * time.Second,
	})
	collector := NewUsageCollector()
	ctx := WithUsageCollector(context.Background(), collector)
	summary := Summary{TeacherSummary: "本次记录显示，学生在整体准确率与逐类指标之间尚未建立联系，需要教师继续跟进。"}
	out, err := ExecuteCapability(ctx, client, summaryCapability, summaryCapIn{Summary: summary, SessionID: "sess-cap"})
	if err != nil {
		t.Fatalf("能力执行失败：%v", err)
	}
	if !strings.Contains(out, "类别分布") {
		t.Errorf("应返回模型正文：%q", out)
	}
	records := collector.Records()
	if len(records) != 1 {
		t.Fatalf("应记录一次模型调用，实际 %d", len(records))
	}
	rec := records[0]
	if rec.Capability != "summary.enhance" || rec.PromptID != PromptSummaryEnhance || rec.PromptVersion != PromptVersionV1 {
		t.Errorf("调用元数据不完整：%+v", rec)
	}
	if rec.Usage.TotalTokens != 14 {
		t.Errorf("应采集 usage，实际 %+v", rec.Usage)
	}
}

// 能力校验失败时 ExecuteCapability 返回错误而不是把不合规输出交给调用方。
func TestExecuteCapabilityRunsValidators(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"模型准确率高达 7777%，无需看别的指标。"}}]}`))
	}))
	defer srv.Close()
	client := NewLLMClient(LLMConfig{Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 3 * time.Second})
	req := askFixture()
	if _, err := ExecuteCapability(context.Background(), client, answerCapability, req); err == nil {
		t.Fatal("包含未提供数值的回答应被 Validate 拦下")
	}
}

// 能力默认超时不应截断调大的单次调用超时；单次调用超时更短时仍以其为准。
func TestCapabilityTimeoutHonorsClientTimeout(t *testing.T) {
	slowServer := func(delay time.Duration) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(delay)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"模型完成了一次较慢的摘要增强。"}}]}`))
		}))
	}
	ctx := context.Background()

	capWithSpecTimeout := summaryCapability
	capWithSpecTimeout.Timeout = 50 * time.Millisecond
	srvSlow := slowServer(150 * time.Millisecond)
	defer srvSlow.Close()
	client := NewLLMClient(LLMConfig{Enabled: true, BaseURL: srvSlow.URL, APIKey: "k", Model: "mock", Timeout: 2 * time.Second})
	if _, err := ExecuteCapability(ctx, client, capWithSpecTimeout, summaryCapIn{Summary: Summary{TeacherSummary: "摘要"}}); err != nil {
		t.Fatalf("调用耗时超过能力默认预算但未超过配置超时时不应失败：%v", err)
	}

	capWithSpecTimeout.Timeout = 5 * time.Second
	srvVerySlow := slowServer(400 * time.Millisecond)
	defer srvVerySlow.Close()
	client = NewLLMClient(LLMConfig{Enabled: true, BaseURL: srvVerySlow.URL, APIKey: "k", Model: "mock", Timeout: 60 * time.Millisecond})
	start := time.Now()
	if _, err := ExecuteCapability(ctx, client, capWithSpecTimeout, summaryCapIn{Summary: Summary{TeacherSummary: "摘要"}}); err == nil {
		t.Fatal("超过单次调用超时应返回错误")
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Errorf("能力调用未被单次调用超时限制，耗时 %v", elapsed)
	}
}
