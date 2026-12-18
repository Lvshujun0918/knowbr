package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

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

func TestNonStreamCapabilityDoesNotRequestStream(t *testing.T) {
	var sawStream bool
	client, srv := testLLMClient(t, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sawStream = req.Stream
		fmt.Fprint(w, chatBody(`{"title":"T","goal":"G","coreClaim":"C","method":"M","data":"D","keyResults":[{"label":"L","value":"V"}],"limitations":[],"openQuestions":[],"evidenceTypes":[],"artifacts":[],"claims":[],"fieldAnchors":{}}`))
	})
	defer srv.Close()
	ctx := WithDelta(context.Background(), func(_, _ string) {
		t.Error("结构化能力不应推送纯文本增量")
	})
	if _, err := ExecuteCapability(ctx, client, evidenceExtractCapability, evidenceExtractIn{Chunk: "# 标题\n结果 1"}); err != nil {
		t.Fatalf("证据抽取失败：%v", err)
	}
	if sawStream {
		t.Error("结构化能力不应请求流式响应")
	}
}
