package services

import (
	"context"
	"sync"
)

// TokenUsage 记录一次或一组模型调用的 token 用量。
type TokenUsage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	TotalTokens      int `json:"totalTokens"`
}

// Add 返回两组用量之和。
func (u TokenUsage) Add(o TokenUsage) TokenUsage {
	return TokenUsage{
		PromptTokens:     u.PromptTokens + o.PromptTokens,
		CompletionTokens: u.CompletionTokens + o.CompletionTokens,
		TotalTokens:      u.TotalTokens + o.TotalTokens,
	}
}

// CallUsage 是一次模型调用的观测记录，包含能力名与提示版本，便于回放和排查。
type CallUsage struct {
	Capability    string     `json:"capability,omitempty"`
	Model         string     `json:"model,omitempty"`
	PromptID      string     `json:"promptId,omitempty"`
	PromptVersion string     `json:"promptVersion,omitempty"`
	Usage         TokenUsage `json:"usage"`
}

// UsageCollector 汇总一次运行内的全部模型调用用量，可通过 context 传递给各能力。
type UsageCollector struct {
	mu      sync.Mutex
	total   TokenUsage
	records []CallUsage
}

// NewUsageCollector 创建一个用量收集器。
func NewUsageCollector() *UsageCollector { return &UsageCollector{} }

// Record 记录一次调用并累加总量。
func (c *UsageCollector) Record(rec CallUsage) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total = c.total.Add(rec.Usage)
	c.records = append(c.records, rec)
}

// Total 返回累计 token 用量。
func (c *UsageCollector) Total() TokenUsage {
	if c == nil {
		return TokenUsage{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total
}

// Records 返回调用记录副本。
func (c *UsageCollector) Records() []CallUsage {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]CallUsage(nil), c.records...)
}

type usageCollectorKey struct{}

// WithUsageCollector 把收集器放入 context，供模型网关记录用量。
func WithUsageCollector(ctx context.Context, c *UsageCollector) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, usageCollectorKey{}, c)
}

// UsageCollectorFromContext 取出当前 context 中的收集器，没有时返回 nil。
func UsageCollectorFromContext(ctx context.Context) *UsageCollector {
	if ctx == nil {
		return nil
	}
	c, _ := ctx.Value(usageCollectorKey{}).(*UsageCollector)
	return c
}
