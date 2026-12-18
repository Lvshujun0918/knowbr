package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func writeSSEDelta(w http.ResponseWriter, content string) {
	raw, _ := json.Marshal(content)
	_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", raw)
}

func writeSSEReasoning(w http.ResponseWriter, reasoning string) {
	raw, _ := json.Marshal(reasoning)
	_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", raw)
}

func flushSSE(w http.ResponseWriter) {
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

func TestAnswerCapabilityStreamsDeltas(t *testing.T) {
	var sawStream bool
	var sawIncludeUsage bool
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream        bool `json:"stream"`
			StreamOptions *struct {
				IncludeUsage bool `json:"include_usage"`
			} `json:"stream_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("请求体不是 JSON：%v", err)
		}
		sawStream = req.Stream
		sawIncludeUsage = req.StreamOptions != nil && req.StreamOptions.IncludeUsage
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"清晨\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"湿度\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"更高\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	defer srv.Close()

	var got []string
	ctx := WithDelta(context.Background(), func(capability, text string) {
		if capability != "ask.answer" {
			t.Errorf("增量能力名应为 ask.answer，实际 %q", capability)
		}
		got = append(got, text)
	})
	out, err := ExecuteCapability(ctx, client, answerCapability, AskRequest{Question: "什么时候湿度更高？", TaskType: "generic"})
	if err != nil {
		t.Fatalf("流式回答失败：%v", err)
	}
	if !sawStream || !sawIncludeUsage {
		t.Errorf("请求应启用 stream 与 stream_options.include_usage：stream=%v includeUsage=%v", sawStream, sawIncludeUsage)
	}
	if out.Answer != "清晨湿度更高" {
		t.Errorf("完整回答不对：%q", out.Answer)
	}
	if strings.Join(got, "") != "清晨湿度更高" || len(got) != 3 {
		t.Errorf("增量回调不对：%v", got)
	}
}

func TestStreamFallsBackToJSONResponse(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, chatBody("非流式回退回答"))
	})
	defer srv.Close()
	var got []string
	ctx := WithDelta(context.Background(), func(_, text string) { got = append(got, text) })
	out, err := ExecuteCapability(ctx, client, answerCapability, AskRequest{Question: "问题", TaskType: "generic"})
	if err != nil {
		t.Fatalf("回退解析失败：%v", err)
	}
	if out.Answer != "非流式回退回答" || strings.Join(got, "") != "非流式回退回答" {
		t.Errorf("回退结果不对：answer=%q deltas=%v", out.Answer, got)
	}
}

// 结构化能力同样通过流式请求读取上游输出，避免被总时长上限截断，但不向前端推送未校验的增量。
func TestStructuredCapabilityStreamsUpstreamWithoutDeltas(t *testing.T) {
	var sawStream bool
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sawStream = req.Stream
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		payload := `{"title":"T","goal":"G","coreClaim":"C","method":"M","data":"D","keyResults":[{"label":"L","value":"V"}],"limitations":[],"openQuestions":[],"evidenceTypes":[],"artifacts":[],"claims":[],"fieldAnchors":{}}`
		mid := len(payload) / 2
		writeSSEDelta(w, payload[:mid])
		writeSSEDelta(w, payload[mid:])
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	defer srv.Close()
	ctx := WithDelta(context.Background(), func(_, _ string) {
		t.Error("结构化能力不应推送纯文本增量")
	})
	if _, err := ExecuteCapability(ctx, client, evidenceExtractCapability, evidenceExtractIn{Chunk: "# 标题\n结果 1"}); err != nil {
		t.Fatalf("证据抽取失败：%v", err)
	}
	if !sawStream {
		t.Error("上游请求应启用流式，避免被总时长上限截断")
	}
}

// 流式调用只要持续收到输出，就不受整段响应总时长限制。
func TestStreamingHasNoTotalTimeout(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		for i := 0; i < 6; i++ {
			if i > 0 {
				time.Sleep(110 * time.Millisecond)
			}
			writeSSEDelta(w, "段")
			flushSSE(w)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	defer srv.Close()
	client.cfg.Timeout = 300 * time.Millisecond
	var got []string
	ctx := WithDelta(context.Background(), func(_, text string) { got = append(got, text) })
	start := time.Now()
	out, err := ExecuteCapability(ctx, client, answerCapability, AskRequest{Question: "问题", TaskType: "generic"})
	if err != nil {
		t.Fatalf("持续有增量时不应因总时长超过配置而失败：%v", err)
	}
	if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
		t.Fatalf("测试未覆盖总时长超过配置的场景，耗时 %v", elapsed)
	}
	if out.Answer != "段段段段段段" || strings.Join(got, "") != out.Answer {
		t.Errorf("流式内容不完整：answer=%q deltas=%v", out.Answer, got)
	}
}

// 模型迟迟不输出首个内容时应中止并给出明确的首字超时错误。
func TestStreamingFirstOutputTimeout(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		flushSSE(w)
		time.Sleep(300 * time.Millisecond)
		writeSSEDelta(w, "太晚")
	})
	defer srv.Close()
	client.cfg.Timeout = 90 * time.Millisecond
	start := time.Now()
	_, err := client.Chat(context.Background(), "system", "user", "sess-timeout")
	if err == nil {
		t.Fatal("等待首个输出超时应返回错误")
	}
	if !strings.Contains(err.Error(), "等待首个输出超过") {
		t.Errorf("错误应说明首个输出超时，实际 %v", err)
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Errorf("首个输出超时未及时中断，耗时 %v", elapsed)
	}
}

// 开始输出后相邻增量间隔超过上限应中止，避免上游挂住后无限等待。
func TestStreamingIdleTimeout(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		writeSSEDelta(w, "先")
		flushSSE(w)
		time.Sleep(350 * time.Millisecond)
		writeSSEDelta(w, "后")
	})
	defer srv.Close()
	client.cfg.Timeout = 100 * time.Millisecond
	var got []string
	ctx := WithDelta(context.Background(), func(_, text string) { got = append(got, text) })
	_, err := ExecuteCapability(ctx, client, answerCapability, AskRequest{Question: "问题", TaskType: "generic"})
	if err == nil {
		t.Fatal("流式输出长时间中断应返回超时错误")
	}
	if !strings.Contains(err.Error(), "未收到新的输出") {
		t.Errorf("错误应说明增量空闲超时，实际 %v", err)
	}
	if strings.Join(got, "") != "先" {
		t.Errorf("超时前已收到的增量应保留，实际 %v", got)
	}
}

// 推理模型的 reasoning_content 增量也算上游存活信号，但不进入可见回答正文。
func TestStreamingReasoningKeepsAlive(t *testing.T) {
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		for i := 0; i < 4; i++ {
			if i > 0 {
				time.Sleep(80 * time.Millisecond)
			}
			writeSSEReasoning(w, "思考")
			flushSSE(w)
		}
		writeSSEDelta(w, "结论")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	defer srv.Close()
	client.cfg.Timeout = 200 * time.Millisecond
	var got []string
	ctx := WithDelta(context.Background(), func(_, text string) { got = append(got, text) })
	out, err := ExecuteCapability(ctx, client, answerCapability, AskRequest{Question: "问题", TaskType: "generic"})
	if err != nil {
		t.Fatalf("推理增量持续到达时不应超时：%v", err)
	}
	if out.Answer != "结论" || strings.Join(got, "") != "结论" {
		t.Errorf("只应累计可见正文：answer=%q deltas=%v", out.Answer, got)
	}
}
