package services

import (
	"context"
	"sync"
)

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

// CapabilityEvent 是一次模型能力调用的观测事件：成功、失败与校验不通过都会发出，
// 供接口层把证据抽取、提示生成、修正分析、迁移出题/评分等记录到运行质量统计。
type CapabilityEvent struct {
	Capability    string
	PromptID      string
	PromptVersion string
	SessionID     string
	Model         string
	DurationMs    int64
	Usage         TokenUsage
	Error         string
}

type capabilityObserverKey struct{}

// WithCapabilityObserver 把一个观测回调放入 context；回调会在能力成功或失败时被调用。
func WithCapabilityObserver(ctx context.Context, observer func(CapabilityEvent)) context.Context {
	if observer == nil {
		return ctx
	}
	return context.WithValue(ctx, capabilityObserverKey{}, observer)
}

// CapabilityObserverFromContext 取出当前 context 中的能力观测回调。
func CapabilityObserverFromContext(ctx context.Context) func(CapabilityEvent) {
	if ctx == nil {
		return nil
	}
	obs, _ := ctx.Value(capabilityObserverKey{}).(func(CapabilityEvent))
	return obs
}

// notifyCapability 发出一次能力事件；没有观测回调时什么也不做。
func notifyCapability(ctx context.Context, ev CapabilityEvent) {
	if obs := CapabilityObserverFromContext(ctx); obs != nil {
		obs(ev)
	}
}

func usageDiff(after, before TokenUsage) TokenUsage {
	return TokenUsage{
		PromptTokens:     maxInt(after.PromptTokens-before.PromptTokens, 0),
		CompletionTokens: maxInt(after.CompletionTokens-before.CompletionTokens, 0),
		TotalTokens:      maxInt(after.TotalTokens-before.TotalTokens, 0),
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
