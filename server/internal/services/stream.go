package services

import "context"

// DeltaHandler 是模型流式输出的增量回调：capability 为能力名，text 为本次新增文本。
type DeltaHandler func(capability, text string)

type deltaHandlerKey struct{}
type deltaEmitterKey struct{}

// WithDelta 为一次请求附上模型增量回调；只有声明 Stream 的能力才会向它推送文本。
func WithDelta(ctx context.Context, fn DeltaHandler) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, deltaHandlerKey{}, fn)
}

func deltaHandlerFromContext(ctx context.Context) DeltaHandler {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(deltaHandlerKey{}).(DeltaHandler)
	return fn
}

// withDeltaEmitter 为单次模型调用挂上纯文本增量回调，LLMClient.Chat 检测到它后改走流式接口。
func withDeltaEmitter(ctx context.Context, fn func(string)) context.Context {
	return context.WithValue(ctx, deltaEmitterKey{}, fn)
}

func deltaEmitterFromContext(ctx context.Context) func(string) {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(deltaEmitterKey{}).(func(string))
	return fn
}
