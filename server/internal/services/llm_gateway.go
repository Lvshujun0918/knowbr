package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// callMeta 通过 context 把「哪个能力、哪版提示」传给模型网关，用于用量与追踪。
type callMeta struct {
	Capability    string
	PromptID      string
	PromptVersion string
}

type callMetaKey struct{}

func withCallMeta(ctx context.Context, capability, promptID, promptVersion string) context.Context {
	return context.WithValue(ctx, callMetaKey{}, callMeta{
		Capability: capability, PromptID: promptID, PromptVersion: promptVersion,
	})
}

func callMetaFromContext(ctx context.Context) callMeta {
	if ctx == nil {
		return callMeta{}
	}
	m, _ := ctx.Value(callMetaKey{}).(callMeta)
	return m
}

// sessionHeaders 解析额外请求头，把 {{session}} 替换为当前学习会话编号。
// 取值解析后为空的头不发送，和原 Chat 路径保持一致。
func (c *LLMClient) sessionHeaders(sessionID string) map[string]string {
	out := map[string]string{}
	for name, value := range c.cfg.ExtraHeaders {
		value = strings.ReplaceAll(value, sessionPlaceholder, sessionID)
		if strings.TrimSpace(value) == "" {
			continue
		}
		out[name] = value
	}
	return out
}

func (c *LLMClient) userAgent() string {
	if ua := strings.TrimSpace(c.cfg.UserAgent); ua != "" {
		return ua
	}
	return defaultUserAgent
}

// applyRequestHeaders 给普通 HTTP 请求设置认证、客户端身份与额外请求头。
func (c *LLMClient) applyRequestHeaders(req *http.Request, sessionID string) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("User-Agent", c.userAgent())
	for name, value := range c.sessionHeaders(sessionID) {
		if strings.TrimSpace(value) != "" {
			req.Header.Set(name, value)
		}
	}
}

// gatewayTransport 是模型网关共享的 HTTP 传输层：
// 统一注入额外请求头、User-Agent，并在限流/临时故障时按统一退避重试。
// 这样 ReAct（eino ChatModel）与普通 Chat 不会出现一套带头、一套不带头的不一致。
type gatewayTransport struct {
	base      http.RoundTripper
	headers   map[string]string
	userAgent string
	backoff   []time.Duration
}

func (t *gatewayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	backoff := t.backoff
	for attempt := 0; ; attempt++ {
		cloned := req.Clone(req.Context())
		if body != nil {
			cloned.Body = io.NopCloser(bytes.NewReader(body))
			cloned.ContentLength = int64(len(body))
			cloned.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(body)), nil
			}
		}
		if t.userAgent != "" {
			cloned.Header.Set("User-Agent", t.userAgent)
		}
		for name, value := range t.headers {
			if strings.TrimSpace(value) != "" {
				cloned.Header.Set(name, value)
			}
		}
		resp, err := base.RoundTrip(cloned)
		retryable := false
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || req.Context().Err() != nil {
				retryable = false
			} else {
				retryable = true
			}
		} else if resp != nil {
			retryable = retryableStatus(resp.StatusCode)
		}
		if !retryable || attempt >= len(backoff) {
			return resp, err
		}
		if resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		select {
		case <-req.Context().Done():
			return nil, fmt.Errorf("调用大模型接口超时：%w", req.Context().Err())
		case <-time.After(backoff[attempt]):
		}
	}
}

// newToolCallingModel 构造与普通 Chat 共享请求配置的 eino 工具调用模型。
func (c *LLMClient) newToolCallingModel(ctx context.Context, sessionID string) (model.ToolCallingChatModel, error) {
	base := c.httpc.Transport
	transport := &gatewayTransport{
		base:      base,
		headers:   c.sessionHeaders(sessionID),
		userAgent: c.userAgent(),
		backoff:   append([]time.Duration(nil), llmRetryBackoff...),
	}
	httpc := &http.Client{Timeout: c.cfg.Timeout, Transport: transport}
	temp := float32(0.2)
	return openai.NewChatModel(ctx, &openai.ChatModelConfig{
		BaseURL:     c.cfg.BaseURL,
		APIKey:      c.cfg.APIKey,
		Model:       c.cfg.Model,
		Timeout:     c.cfg.Timeout,
		HTTPClient:  httpc,
		MaxTokens:   maxTokensPtr(c.cfg.MaxTokens),
		Temperature: &temp,
	})
}

// recordUsage 把一次模型调用的 token 用量写入当前 context 的收集器。
func (c *LLMClient) recordUsage(ctx context.Context, usage TokenUsage) {
	collector := UsageCollectorFromContext(ctx)
	if collector == nil {
		return
	}
	meta := callMetaFromContext(ctx)
	collector.Record(CallUsage{
		Capability: meta.Capability, Model: c.cfg.Model,
		PromptID: meta.PromptID, PromptVersion: meta.PromptVersion, Usage: usage,
	})
}

// usageFromModel 把 eino 回调中的 token 用量转换为本地结构。
func usageFromModel(u *model.TokenUsage) TokenUsage {
	if u == nil {
		return TokenUsage{}
	}
	total := u.TotalTokens
	if total == 0 {
		total = u.PromptTokens + u.CompletionTokens
	}
	return TokenUsage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: total}
}

// usageFromEino 把 eino 的 token 用量转换为本地结构。
func usageFromEino(u *schema.TokenUsage) TokenUsage {
	if u == nil {
		return TokenUsage{}
	}
	total := u.TotalTokens
	if total == 0 {
		total = u.PromptTokens + u.CompletionTokens
	}
	return TokenUsage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: total}
}
