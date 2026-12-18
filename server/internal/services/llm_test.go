package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

func testLLMClient(t *testing.T, handler http.HandlerFunc) (*LLMClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	client := NewLLMClient(LLMConfig{
		Enabled: true,
		BaseURL: srv.URL,
		APIKey:  "test-key-not-real",
		Model:   "test-model",
		Timeout: 3 * time.Second,
	})
	return client, srv
}

func chatBody(content string) string {
	payload := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]string{"role": "assistant", "content": content}},
		},
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

func TestLLMAvailableRequiresAPIKey(t *testing.T) {
	off := NewLLMClient(LLMConfig{Enabled: true, BaseURL: "http://example.com", APIKey: ""})
	if off.Available() {
		t.Error("没有 API Key 时不应认为大模型可用")
	}
	disabled := NewLLMClient(LLMConfig{Enabled: false, APIKey: "x"})
	if disabled.Available() {
		t.Error("显式关闭时不应认为大模型可用")
	}
	on := NewLLMClient(LLMConfig{Enabled: true, APIKey: "x"})
	if !on.Available() {
		t.Error("配置完整时应认为大模型可用")
	}
}

func TestEnhanceDiagnosisUsesGroundedOutput(t *testing.T) {
	diag := Diagnose(demoInput(t))
	metrics, err := ComputeMetrics(coreDemoMatrix(), []string{"类别A", "类别B", "类别C"})
	if err != nil {
		t.Fatal(err)
	}
	in := DiagnoseInput{Explanation: "准确率 90%，效果很好。", Metrics: metrics, HaveMatrix: true}

	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key-not-real" {
			t.Errorf("密钥应通过请求头传递，实际 %q", got)
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("请求路径错误：%s", r.URL.Path)
		}
		fmt.Fprint(w, chatBody(`{"mainIssue":"只用整体准确率（90%）评价模型，忽略了类别B、类别C的召回率为0%。","reasoning":"准确率对每个样本等权，被多数类主导。","nextStep":"请逐类计算召回率。"}`))
	})
	defer srv.Close()

	enhanced, err := client.EnhanceDiagnosis(context.Background(), diag, in, "sess-test")
	if err != nil {
		t.Fatalf("应成功增强诊断：%v", err)
	}
	if !enhanced.LLMUsed || enhanced.Source != "llm" {
		t.Error("成功调用后应标记为大模型参与")
	}
	if enhanced.MainIssue == diag.MainIssue {
		t.Error("主要问题应被大模型改写")
	}
	// 诊断类别与证据必须保留规则引擎结果，不允许模型改动。
	if len(enhanced.Categories) != len(diag.Categories) || enhanced.PrimaryArchetype != diag.PrimaryArchetype {
		t.Error("诊断类别与命中的典型误区必须保持规则引擎的结果")
	}
	if len(enhanced.Evidence) != len(diag.Evidence) {
		t.Error("证据必须保持程序计算结果")
	}
}

// 模型编造未提供的数字时，整段回退到规则模板。
func TestEnhanceDiagnosisRejectsInventedNumbers(t *testing.T) {
	diag := Diagnose(demoInput(t))
	metrics, _ := ComputeMetrics(coreDemoMatrix(), []string{"类别A", "类别B", "类别C"})
	in := DiagnoseInput{Explanation: "准确率 90%，效果很好。", Metrics: metrics, HaveMatrix: true}

	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatBody(`{"mainIssue":"模型在类别B上的召回率只有 37.5%（编造数据）。","reasoning":"这是一段足够长的理由，用来通过结构校验并触发数值校验。","nextStep":"请重新计算各类别召回率。"}`))
	})
	defer srv.Close()

	if _, err := client.EnhanceDiagnosis(context.Background(), diag, in, "sess-test"); err == nil {
		t.Fatal("引入未提供数值的输出应被拒绝")
	} else if !strings.Contains(err.Error(), "未提供的数值") {
		t.Errorf("错误信息应说明原因，实际：%v", err)
	}
}

func TestEnhanceDiagnosisFallsBackOnBadResponses(t *testing.T) {
	diag := Diagnose(demoInput(t))
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"接口返回 500", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":{"message":"internal"}}`)
		}},
		{"返回非 JSON 文本", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, chatBody("抱歉，我无法回答这个问题。"))
		}},
		{"返回空对象", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, chatBody(`{}`))
		}},
		{"返回空 choices", func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"choices":[]}`)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, srv := testLLMClient(t, tc.handler)
			defer srv.Close()
			enhanced, err := client.EnhanceDiagnosis(context.Background(), diag, DiagnoseInput{Explanation: "x"}, "sess-test")
			if err == nil {
				t.Fatal("异常响应应返回错误，以便上层回退到规则模板")
			}
			if enhanced.MainIssue != diag.MainIssue || enhanced.LLMUsed {
				t.Error("回退时必须保留规则引擎的诊断结果")
			}
		})
	}
}

// 个别字段缺失时用规则基线补齐，保留模型已给出的部分，不整条回退。
func TestEnhanceDiagnosisFillsMissingFieldsFromBaseline(t *testing.T) {
	diag := Diagnose(demoInput(t))
	in := DiagnoseInput{Explanation: "准确率 90%，效果很好。"}
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatBody(`{"mainIssue":"模型改写的主要问题"}`))
	})
	defer srv.Close()
	enhanced, err := client.EnhanceDiagnosis(context.Background(), diag, in, "sess-partial")
	if err != nil {
		t.Fatalf("缺失字段应回填基线而不是报错：%v", err)
	}
	if enhanced.MainIssue != "模型改写的主要问题" {
		t.Errorf("应保留模型给出的字段：%q", enhanced.MainIssue)
	}
	if enhanced.Reasoning != diag.Reasoning || enhanced.NextStep != diag.NextStep {
		t.Error("缺失字段应沿用规则基线")
	}
	if enhanced.Source != "llm" || !enhanced.LLMUsed {
		t.Error("应标记模型参与")
	}
}

func TestLLMTimeoutIsBounded(t *testing.T) {
	release := make(chan struct{})
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-release
	})
	defer srv.Close()
	defer close(release)
	client.cfg.Timeout = 200 * time.Millisecond
	client.httpc.Timeout = 200 * time.Millisecond

	start := time.Now()
	_, err := client.Chat(context.Background(), "system", "user", "sess-test")
	if err == nil {
		t.Fatal("超时应返回错误")
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Errorf("超时控制失效，耗时 %v", elapsed)
	}
}

func TestNumbersGrounded(t *testing.T) {
	allowed := map[string]bool{"0.9": true, "90": true, "0": true, "1000": true, "0.316": true}
	if !numbersGrounded("准确率 90%，宏平均 F1 0.316。", allowed) {
		t.Error("引用已有数值应通过校验")
	}
	if numbersGrounded("召回率 37.5%。", allowed) {
		t.Error("编造数值应被拒绝")
	}
	if !numbersGrounded("请查看混淆矩阵第 2 行。", allowed) {
		t.Error("短序号（如行号）不应被视为编造指标")
	}
	// 两位数的编造指标必须被拦住：这是此前的漏洞（任何 ≤2 位数字都被放行）。
	if numbersGrounded("准确率高达 97%，模型可以直接上线。", allowed) {
		t.Error("编造的两位数指标（97%）必须被拒绝")
	}
	if numbersGrounded("训练 12 轮后损失收敛。", allowed) {
		t.Error("材料中未出现的两位数应被拒绝")
	}
	// 材料里出现过的数值仍然可以通过（含小数与百位以上）。
	if !numbersGrounded("总样本 1000 个，准确率 90%。", allowed) {
		t.Error("材料中出现过的数值应通过")
	}
	// 千分位写法与纯数字写法在核对时应视为同一个数值：
	// 报告写「2,100」，模型回答写「2100」不能被误当成编造。
	if !numbersGrounded("数据集包含 2100 张云图图像。", map[string]bool{"2,100": true}) {
		t.Error("千分位数值 2,100 应允许回答写成 2100")
	}
	if !numbersGrounded("数据集包含 2,100 张云图图像。", map[string]bool{"2100": true}) {
		t.Error("纯数字 2100 应允许回答写成 2,100")
	}
	if numbersGrounded("数据集包含 2101 张云图图像。", map[string]bool{"2,100": true}) {
		t.Error("与 2,100 不同的数值仍应被拒绝")
	}
}

// 回归：报告写「2,100 张」，模型回答写成「2100 张」时不应被数值校验拦下。
func TestAnswerQuestionAcceptsThousandsSeparatorFromReport(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatBody("报告写明数据集包含 2100 张六类云图图像，这一样本量支持开展六分类模型比较。"))
	})
	defer srv.Close()
	req := askFixture()
	req.Report = "本文基于 Cloud-ImVN1.0 公开数据集，该数据集包含 2,100 张六类云图图像（晴空、花纹状云、薄白云、厚白云、厚暗云和卷层云）。"
	if _, err := client.AnswerQuestion(context.Background(), req); err != nil {
		t.Fatalf("报告里的 2,100 应允许回答写成 2100，实际被拦下：%v", err)
	}
	req.Evidence = &EvidenceCard{NumericFacts: []string{"数据集包含 2,100 张六类云图图像"}}
	if _, err := client.AnswerQuestion(context.Background(), req); err != nil {
		t.Fatalf("证据卡里的 2,100 应允许回答写成 2100，实际被拦下：%v", err)
	}
}

// 解析/校验失败时自动把错误反馈给模型做一次修复重试，而不是立刻回退规则模板。
func TestEnhanceDiagnosisRepairsInvalidResponseOnRetry(t *testing.T) {
	diag := Diagnose(demoInput(t))
	in := DiagnoseInput{Explanation: "准确率 90%，效果很好。"}
	var calls int32
	var secondBody string
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if atomic.AddInt32(&calls, 1) == 1 {
			fmt.Fprint(w, chatBody(`{}`))
			return
		}
		secondBody = string(raw)
		fmt.Fprint(w, chatBody(`{"mainIssue":"主要问题已修正","reasoning":"诊断理由已补全并足够具体","nextStep":"下一步建议已补全"}`))
	})
	defer srv.Close()
	events := []CapabilityEvent{}
	ctx := WithCapabilityObserver(context.Background(), func(ev CapabilityEvent) { events = append(events, ev) })
	enhanced, err := client.EnhanceDiagnosis(ctx, diag, in, "sess-repair")
	if err != nil {
		t.Fatalf("第二次输出合规时应修复成功：%v", err)
	}
	if atomic.LoadInt32(&calls) != 2 {
		t.Errorf("应调用 2 次（首次失败 + 修复重试），实际 %d 次", calls)
	}
	if enhanced.Source != "llm" || !enhanced.LLMUsed {
		t.Errorf("修复成功后应标记为大模型诊断：%+v", enhanced)
	}
	if !strings.Contains(secondBody, "上一次输出") || !strings.Contains(secondBody, "未通过校验") {
		t.Errorf("修复请求应带上上次输出与校验错误：%s", secondBody)
	}
	if len(events) != 1 || events[0].Error != "" {
		t.Errorf("修复成功应只记一次无错误的能力事件：%+v", events)
	}
}

func TestUnmarshalJSONBlockToleratesFenceAndTrailingBraces(t *testing.T) {
	raw := "说明如下：\n```json\n{\"mainIssue\":\"问题\",\"reasoning\":\"理由\",\"nextStep\":\"下一步\"}\n```\n补充说明：{注意这不是 JSON}"
	var out struct {
		MainIssue string `json:"mainIssue"`
		Reasoning string `json:"reasoning"`
		NextStep  string `json:"nextStep"`
	}
	if err := unmarshalJSONBlock(raw, &out); err != nil {
		t.Fatalf("应容忍代码块围栏与前后说明文字：%v", err)
	}
	if out.MainIssue != "问题" || out.NextStep != "下一步" {
		t.Errorf("解析结果不对：%+v", out)
	}
}

func TestEnhanceSummaryAcceptsShortResponse(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, chatBody("学生已理解指标口径。"))
	})
	defer srv.Close()
	summary := Summary{TeacherSummary: "这是一份规则生成的较长学习摘要，包含提示与修正情况。"}
	got, err := client.EnhanceSummary(context.Background(), summary, "sess-summary")
	if err != nil {
		t.Fatalf("偏短但有效的摘要不应触发回退：%v", err)
	}
	if got != "学生已理解指标口径。" {
		t.Errorf("应保留模型摘要：%q", got)
	}
}

// 回退原因要能解释具体是哪一类校验失败，而不是笼统的“调用失败”。
func TestGroundedRejectionReasonIsSpecific(t *testing.T) {
	diag := Diagnose(demoInput(t))
	metrics, err := ComputeMetrics(coreDemoMatrix(), []string{"类别A", "类别B", "类别C"})
	if err != nil {
		t.Fatal(err)
	}
	in := DiagnoseInput{Explanation: "准确率 90%，效果很好。", Metrics: metrics, HaveMatrix: true}
	allowed := allowedNumbers(diag, in)
	if numbersGrounded("准确率 97%，说明模型可用。", allowed) {
		t.Fatal("用例前提不成立：97 应被判为未提供的数值")
	}
	if !numbersGrounded(diag.MainIssue+" "+diag.Reasoning, allowed) {
		t.Error("规则引擎自己的结论必须通过数值校验")
	}
}

// 短退避：测试里不想等真实的重试间隔。
func quickRetry(t *testing.T) {
	t.Helper()
	orig := llmRetryBackoff
	llmRetryBackoff = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { llmRetryBackoff = orig })
}

func TestLLMRetriesRateLimit(t *testing.T) {
	quickRetry(t)
	var calls int32
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"该模型当前访问量过大"}}`))
			return
		}
		_, _ = w.Write([]byte(chatBody(`{"ok":true}`)))
	})
	defer srv.Close()

	got, err := client.Chat(context.Background(), "system", "user", "sess-1")
	if err != nil {
		t.Fatalf("429 之后应重试成功，实际报错：%v", err)
	}
	if got != `{"ok":true}` {
		t.Errorf("重试成功后的内容不对：%q", got)
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Errorf("应调用 2 次（1 次 429 + 1 次成功），实际 %d 次", n)
	}
}

func TestLLMGivesUpAfterRetries(t *testing.T) {
	quickRetry(t)
	var calls int32
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"no channel"}}`))
	})
	defer srv.Close()

	_, err := client.Chat(context.Background(), "system", "user", "sess-2")
	if err == nil {
		t.Fatal("一直 503 时应返回错误，交给上层回退规则模式")
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("错误信息应写明状态码：%v", err)
	}
	if n := atomic.LoadInt32(&calls); n != int32(len(llmRetryBackoff)+1) {
		t.Errorf("应按退避次数重试，共 %d 次，实际 %d 次", len(llmRetryBackoff)+1, n)
	}
}

func TestLLMSendsMaxTokensWhenConfigured(t *testing.T) {
	quickRetry(t)
	var seen int
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if v, ok := body["max_tokens"].(float64); ok {
			seen = int(v)
		}
		_, _ = w.Write([]byte(chatBody(`{"ok":true}`)))
	})
	defer srv.Close()
	client.cfg.MaxTokens = 2048

	if _, err := client.Chat(context.Background(), "system", "user", "sess-3"); err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if seen != 2048 {
		t.Errorf("请求应带上 max_tokens=2048，实际解析到 %d", seen)
	}
}

func TestLLMEmptyContentIsAnError(t *testing.T) {
	quickRetry(t)
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatBody("")))
	})
	defer srv.Close()

	_, err := client.Chat(context.Background(), "system", "user", "sess-4")
	if err == nil {
		t.Fatal("空内容应视为失败，不能当成有效回复")
	}
	if !strings.Contains(err.Error(), "ZXQ_LLM_MAX_TOKENS") {
		t.Errorf("空内容错误应提示调大输出上限：%v", err)
	}
}

// chatJSON 让模型返回一段 JSON 文本（包在 message.content 里）。
func chatJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return chatBody(string(raw))
}

func hintFixture() (HintRequest, models.Hint) {
	diag := Diagnosis{
		TaskType:         content.TaskClassification,
		PrimaryArchetype: "E1",
		MainIssue:        "只用整体准确率评价模型，忽略类别 B、C 的召回率为 0。",
		Evidence:         []string{"总样本 1000，正确 900，准确率 90%"},
	}
	metrics := &MatrixMetrics{Total: 1000, Correct: 900, Accuracy: 0.9, MacroF1: 0.316}
	req := HintRequest{
		Level:        1,
		Diagnosis:    diag,
		Metrics:      metrics,
		TaskType:     content.TaskClassification,
		LatestAnswer: "准确率 90%，说明模型不错。",
	}
	base := models.Hint{Level: 1, Content: "模板：请先看混淆矩阵里 B、C 两行的样本去向。", Socratic: true}
	return req, base
}

func TestEnhanceHintUsesModelTextWhenValid(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"content": "先看混淆矩阵里 B 类那 90 个样本被预测成了哪一类？",
			"why":     "针对类别不平衡下的召回率理解。",
		})))
	})
	defer srv.Close()
	req, base := hintFixture()
	got, err := client.EnhanceHint(context.Background(), req, base)
	if err != nil {
		t.Fatalf("合规输出不应报错：%v", err)
	}
	if got.Source != HintSourceLLM {
		t.Errorf("来源应标为 llm，实际 %s", got.Source)
	}
	if got.Content == base.Content {
		t.Error("提示正文应被模型改写")
	}
}

func TestEnhanceHintRejectsFabricatedNumber(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"content": "你的宏平均 F1 只有 0.42，先看 B 类的召回率是多少？",
		})))
	})
	defer srv.Close()
	req, base := hintFixture()
	if _, err := client.EnhanceHint(context.Background(), req, base); err == nil {
		t.Fatal("编造 0.42 应被拒绝")
	}
}

func TestEnhanceHintRejectsCrossTaskConcept(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"content": "先做一次梯度裁剪，再回来看召回率是多少？",
		})))
	})
	defer srv.Close()
	req, base := hintFixture()
	if _, err := client.EnhanceHint(context.Background(), req, base); err == nil {
		t.Fatal("回到其它任务概念应被拒绝")
	}
}

func TestEnhanceHintNormalizesMissingQuestionAtLevel1(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"content": "你应该逐类计算召回率，然后重新评估模型。",
		})))
	})
	defer srv.Close()
	req, base := hintFixture()
	got, err := client.EnhanceHint(context.Background(), req, base)
	if err != nil {
		t.Fatalf("缺少问号属于格式偏差，应自动补齐而不是回退：%v", err)
	}
	if got.Source != HintSourceLLM || !strings.ContainsAny(got.Content, "？?") {
		t.Errorf("应保留模型提示并补齐问句：%+v", got)
	}
}

func TestEnhanceHintClampsOverlongContentWithoutFallback(t *testing.T) {
	long := strings.Repeat("先观察混淆矩阵里每一类的样本去向并记录你的发现。", 30) + "？"
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{"content": long})))
	})
	defer srv.Close()
	req, base := hintFixture()
	got, err := client.EnhanceHint(context.Background(), req, base)
	if err != nil {
		t.Fatalf("超长提示应截断而不是回退：%v", err)
	}
	if got.Source != HintSourceLLM {
		t.Errorf("应保留模型来源：%s", got.Source)
	}
	if n := len([]rune(got.Content)); n > hintLLMMaxRunes+10 {
		t.Errorf("提示应被收敛到上限附近，实际 %d 字：%s", n, got.Content)
	}
}

func agentFixture() AgentInput {
	diag := Diagnosis{
		TaskType:  content.TaskClassification,
		MainIssue: "只用整体准确率评价模型。",
		Claims: []Claim{{
			ID:             "c1",
			KnowledgePoint: "类别不平衡下的召回率",
			Status:         ClaimPartial,
		}},
	}
	return AgentInput{
		Status:    models.StatusTutoring,
		TaskType:  content.TaskClassification,
		Diagnosis: diag,
		Hints:     []models.Hint{{Level: 1, Content: "一级提示"}},
		HintState: models.HintState{NextLevel: 2, MaxLevel: 3, UsedLevels: []int{1}},
	}
}

func TestDecideWithLLMChoosesAmongPermitted(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"action": AgentVerifyRevision,
			"reason": "学生还没有提交修正解释，先让他用自己的话重述一次。",
		})))
	})
	defer srv.Close()
	in := agentFixture()
	base := DecideNextAction(in)
	step, err := client.DecideWithLLM(context.Background(), in, base)
	if err != nil {
		t.Fatalf("允许集合内的动作不应报错：%v", err)
	}
	if step.DecidedBy != AgentDecidedByLLM {
		t.Errorf("来源应标为 llm，实际 %s", step.DecidedBy)
	}
	if step.Action != AgentVerifyRevision {
		t.Errorf("应按模型选择执行，实际 %s", step.Action)
	}
}

func TestDecideWithLLMNormalizesActionLabelAndEmptyReason(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"action": "给出下一级提示",
			"reason": "",
		})))
	})
	defer srv.Close()
	in := agentFixture()
	base := DecideNextAction(in)
	step, err := client.DecideWithLLM(context.Background(), in, base)
	if err != nil {
		t.Fatalf("中文动作标签与空理由应自动归一，不应触发回退：%v", err)
	}
	if step.Action != AgentGiveHint || step.DecidedBy != AgentDecidedByLLM {
		t.Errorf("动作应按标签归一为 give_hint 且来自模型：%+v", step)
	}
	if step.Reason == "" {
		t.Errorf("空理由应沿用规则基线理由：%+v", step)
	}
}

func TestDecideWithLLMRejectsDisallowedAction(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"action": AgentComplete,
			"reason": "已经差不多了，直接结束。",
		})))
	})
	defer srv.Close()
	in := agentFixture()
	if _, err := client.DecideWithLLM(context.Background(), in, DecideNextAction(in)); err == nil {
		t.Fatal("跳过流程的动作应被拒绝")
	}
}

// reactMock 模拟 OpenAI 工具调用：第一次返回 tool_calls，第二次返回最终 JSON。
func reactMock(t *testing.T, finalAction string, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if atomic.AddInt32(calls, 1) == 1 {
			_, _ = io.WriteString(w, `{"id":"c1","object":"chat.completion","model":"mock","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"permitted_actions","arguments":"{}"}}]}}]}`)
			return
		}
		payload := map[string]any{
			"action": finalAction,
			"reason": "已核对材料与提示进度，按当前状态推进。",
		}
		raw, _ := json.Marshal(payload)
		_, _ = fmt.Fprintf(w, `{"id":"c2","object":"chat.completion","model":"mock","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}]}`, string(raw))
	}))
}

func TestReActDecisionCallsTools(t *testing.T) {
	var calls int32
	srv := reactMock(t, AgentVerifyRevision, &calls)
	defer srv.Close()
	client := NewLLMClient(LLMConfig{Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 5 * time.Second})
	in := agentFixture()
	step, err := client.DecideWithReAct(context.Background(), in, DecideNextAction(in))
	if err != nil {
		t.Fatalf("ReAct 决策失败：%v", err)
	}
	if step.DecidedBy != AgentDecidedByLLM {
		t.Errorf("应标记为模型决策，实际 %s", step.DecidedBy)
	}
	if step.Action != AgentVerifyRevision {
		t.Errorf("应按模型选择执行，实际 %s", step.Action)
	}
	if len(step.ModelTools) == 0 || step.ModelTools[0].Name != "permitted_actions" {
		t.Errorf("应记录模型调用过的工具，实际 %+v", step.ModelTools)
	}
	if step.Engine != AgentEngineReAct {
		t.Errorf("应标记为 eino ReAct 链路，实际 %q", step.Engine)
	}
	if atomic.LoadInt32(&calls) < 2 {
		t.Errorf("应至少两轮请求（工具调用 + 收尾），实际 %d", calls)
	}
}

func TestReActRejectsDisallowedFinalAction(t *testing.T) {
	var calls int32
	srv := reactMock(t, AgentComplete, &calls)
	defer srv.Close()
	client := NewLLMClient(LLMConfig{Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 5 * time.Second})
	in := agentFixture()
	if _, err := client.DecideWithReAct(context.Background(), in, DecideNextAction(in)); err == nil {
		t.Fatal("越过允许集合的动作应被拒绝")
	}
}

func askFixture() AskRequest {
	return AskRequest{
		Question: "为什么整体准确率 90% 还要看逐类召回率？",
		TaskType: content.TaskClassification,
		Diagnosis: Diagnosis{
			TaskType:  content.TaskClassification,
			MainIssue: "只用整体准确率评价模型，忽略类别 B、C 的召回率为 0。",
			Evidence:  []string{"总样本 1000，正确 900，准确率 90%"},
		},
		Metrics: &MatrixMetrics{Total: 1000, Correct: 900, Accuracy: 0.9, MacroF1: 0.316},
		Title:   "分类模型评价实验",
	}
}

func TestAnswerQuestionAcceptsGroundedAnswer(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatBody("准确率 90% 被多数类拉高；B、C 两类的召回率是 0，说明这两类一个都没认出来。")))
	})
	defer srv.Close()
	got, err := client.AnswerQuestion(context.Background(), askFixture())
	if err != nil {
		t.Fatalf("合规回答不应报错：%v", err)
	}
	if !strings.Contains(got, "召回率") {
		t.Errorf("回答内容不对：%q", got)
	}
}

func TestAnswerQuestionRejectsFabricatedNumber(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatBody("你的宏平均 F1 是 0.42，所以模型不行。")))
	})
	defer srv.Close()
	if _, err := client.AnswerQuestion(context.Background(), askFixture()); err == nil {
		t.Fatal("编造 0.42 应被拒绝")
	}
}

func TestAnswerQuestionRejectsOutOfScopeQuestion(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(chatBody("先做梯度裁剪。")))
	})
	defer srv.Close()
	req := askFixture()
	req.Question = "要不要加梯度裁剪？"
	if _, err := client.AnswerQuestion(context.Background(), req); err == nil {
		t.Fatal("跨任务提问应被拒绝")
	}
}

func TestAttachSimilarCasesRanksByText(t *testing.T) {
	mk := func(id, title, issue string) models.Session {
		raw, _ := json.Marshal(Diagnosis{MainIssue: issue})
		return models.Session{ID: id, ExperimentTitle: title, DiagnosisJSON: string(raw)}
	}
	current := Diagnosis{MainIssue: "只用整体准确率评价模型，忽略类别 B、C 的召回率"}
	mem := &AgentMemory{}
	history := []models.Session{
		mk("a", "高度相似", "只用整体准确率评价模型，忽略类别召回率"),
		mk("b", "无关记录", "环境报错，依赖版本冲突，需要先排查导入失败"),
		mk("c", "中等相似", "准确率很高但类别不平衡，忽视少数类"),
	}
	attachSimilarCases(mem, current, history)
	if len(mem.Similar) == 0 {
		t.Fatal("应召回至少一条相似记录")
	}
	if mem.Similar[0].ID != "a" {
		t.Errorf("最相似的应是 a，实际 %s", mem.Similar[0].ID)
	}
	for _, item := range mem.Similar {
		if item.ID == "b" {
			t.Errorf("无关记录不应被召回：%+v", item)
		}
		if item.Similarity < 0.3 {
			t.Errorf("相似度低于阈值：%+v", item)
		}
	}
	if len(mem.Similar) > 3 {
		t.Errorf("最多返回 3 条，实际 %d", len(mem.Similar))
	}
}

// 提示生成应使用检索到的报告片段作为依据，并允许引用报告里出现的数字。
func TestGenerateHintWithLLMGroundsInRetrievedReport(t *testing.T) {
	req, base := hintFixture()
	req.Diagnosis.Claims = []Claim{{ID: "c1", KnowledgePoint: "指标口径", Status: ClaimPartial}}
	req.LatestClaims = req.Diagnosis.Claims
	req.Report = "模型对比表：ResNet-18 准确率 0.950，MobileNetV3 准确率 0.876。"
	var body string
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = w.Write([]byte(chatJSON(t, map[string]string{
			"targetClaimId":   "c1",
			"targetKnowledge": "指标口径",
			"content":         "报告里 ResNet-18 的准确率 0.950 是在哪个测试划分上得到的？",
			"why":             "引导你核对指标来源。",
		})))
	})
	defer srv.Close()
	got, err := GenerateHintWithLLM(context.Background(), client, req, base)
	if err != nil {
		t.Fatalf("引用报告片段的提示不应被拦下：%v", err)
	}
	if !strings.Contains(body, "ResNet-18") {
		t.Error("提示生成请求应带上检索到的报告片段")
	}
	if !strings.Contains(got.Content, "0.950") {
		t.Errorf("提示正文应保留模型依据报告给出的内容，实际 %q", got.Content)
	}
}
