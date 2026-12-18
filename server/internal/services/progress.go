package services

import "context"

// ProgressFunc 是长耗时能力（证据抽取、模型诊断、迁移出题等）的阶段进度回调。
// 通过 context 传递，未启用流式响应时调用方不给回调，ReportProgress 自动成为空操作。
type ProgressFunc func(stage, message string)

type progressContextKey struct{}

// WithProgress 为一次请求附上阶段进度回调。
func WithProgress(ctx context.Context, fn ProgressFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, progressContextKey{}, fn)
}

// ReportProgress 向当前请求的进度回调报告阶段；没有回调时什么都不做。
func ReportProgress(ctx context.Context, stage, message string) {
	if ctx == nil {
		return
	}
	if fn, ok := ctx.Value(progressContextKey{}).(ProgressFunc); ok && fn != nil {
		fn(stage, message)
	}
}
