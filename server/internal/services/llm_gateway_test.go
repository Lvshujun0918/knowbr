package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

// Chat 路径把响应中的 usage 汇总进调用方收集器，并记录能力与提示版本。
func TestChatRecordsUsageAndCallMeta(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"好"}}],"usage":{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18}}`))
	}))
	defer srv.Close()
	client := NewLLMClient(LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 3 * time.Second,
	})
	collector := NewUsageCollector()
	ctx := WithUsageCollector(context.Background(), collector)
	ctx = withCallMeta(ctx, "test.capability", "test.prompt", "v9")
	if _, err := client.Chat(ctx, "s", "u", "sess-1"); err != nil {
		t.Fatalf("Chat 失败：%v", err)
	}
	if got := collector.Total(); got != (TokenUsage{PromptTokens: 11, CompletionTokens: 7, TotalTokens: 18}) {
		t.Errorf("usage 未正确收集：%+v", got)
	}
	records := collector.Records()
	if len(records) != 1 || records[0].Capability != "test.capability" || records[0].PromptID != "test.prompt" || records[0].PromptVersion != "v9" {
		t.Errorf("调用元数据未记录：%+v", records)
	}
}

// ReAct 路径与普通 Chat 共享额外请求头、User-Agent 与 usage 采集，不再另起一套配置。
func TestReActUsesSharedRequestConfigAndRecordsUsage(t *testing.T) {
	var calls int32
	var headersOK atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-opencode-session") == "sess-react" &&
			r.Header.Get("User-Agent") == "test-agent/1.0" &&
			r.Header.Get("X-Course") == "ai" {
			headersOK.Store(true)
		}
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = fmt.Fprintf(w, `{"id":"c1","object":"chat.completion","model":"mock","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":"","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"permitted_actions","arguments":"{}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
			return
		}
		payload := `{"action":"verify_revision","reason":"已核对材料与提示进度，按当前状态推进。"}`
		_, _ = fmt.Fprintf(w, `{"id":"c2","object":"chat.completion","model":"mock","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30}}`, payload)
	}))
	defer srv.Close()
	client := NewLLMClient(LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 5 * time.Second,
		UserAgent:    "test-agent/1.0",
		ExtraHeaders: map[string]string{"x-opencode-session": "{{session}}", "X-Course": "ai"},
	})
	in := agentFixture()
	in.SessionID = "sess-react"
	collector := NewUsageCollector()
	ctx := WithUsageCollector(context.Background(), collector)
	step, err := client.DecideWithReActOptions(ctx, in, DecideNextAction(in), ReActOptions{})
	if err != nil {
		t.Fatalf("ReAct 失败：%v", err)
	}
	if step.Action != AgentVerifyRevision || step.Engine != AgentEngineReAct {
		t.Errorf("ReAct 决策异常：%+v", step)
	}
	if !headersOK.Load() {
		t.Error("ReAct 请求未携带共享的额外请求头或 User-Agent")
	}
	got := collector.Total()
	if got != (TokenUsage{PromptTokens: 30, CompletionTokens: 15, TotalTokens: 45}) {
		t.Errorf("ReAct 多轮调用 usage 应累加为 30/15/45，实际 %+v", got)
	}
	records := collector.Records()
	if len(records) == 0 || records[len(records)-1].PromptID != reactPromptID {
		t.Errorf("ReAct usage 应记录提示版本：%+v", records)
	}
}

// 单轮决策与 ReAct 共享同一份 session 请求头配置。
func TestSingleShotCarriesSessionHeaders(t *testing.T) {
	var gotSession string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSession = r.Header.Get("x-opencode-session")
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(map[string]string{"action": AgentVerifyRevision, "reason": "学生还没有提交修正解释，请先重述一次。"})
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q}}]}`, string(payload))
	}))
	defer srv.Close()
	client := NewLLMClient(LLMConfig{
		Enabled: true, BaseURL: srv.URL, APIKey: "k", Model: "mock", Timeout: 3 * time.Second,
		ExtraHeaders: map[string]string{"x-opencode-session": "{{session}}"},
	})
	in := agentFixture()
	in.SessionID = "sess-single"
	step, err := client.DecideWithLLM(context.Background(), in, DecideNextAction(in))
	if err != nil {
		t.Fatalf("单轮决策失败：%v", err)
	}
	if step.Engine != AgentEngineSingleShot {
		t.Errorf("应标记单轮引擎：%s", step.Engine)
	}
	if gotSession != "sess-single" {
		t.Errorf("单轮决策未携带会话请求头，实际 %q", gotSession)
	}
}

// eino usage 转换应保持字段一致并把缺失的 total 补齐。
func TestUsageFromEino(t *testing.T) {
	if got := usageFromEino(&schema.TokenUsage{PromptTokens: 2, CompletionTokens: 3}); got.TotalTokens != 5 {
		t.Errorf("缺失 total 时应补为两项之和：%+v", got)
	}
	if got := usageFromEino(&schema.TokenUsage{PromptTokens: 2, CompletionTokens: 3, TotalTokens: 6}); got.TotalTokens != 6 {
		t.Errorf("应保留服务端返回的 total：%+v", got)
	}
	if got := usageFromEino(nil); got.TotalTokens != 0 {
		t.Errorf("nil usage 应为零值：%+v", got)
	}
	if !strings.Contains(EngineLabel(AgentEngineReAct), "ReAct") {
		t.Errorf("引擎中文名应已注册：%q", EngineLabel(AgentEngineReAct))
	}
}
