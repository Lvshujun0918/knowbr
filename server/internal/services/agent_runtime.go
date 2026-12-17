package services

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	defaultEngineOrder       = "eino-react,single-shot,rule"
	defaultReactTimeout      = 30 * time.Second
	defaultSingleShotTimeout = 15 * time.Second
	defaultMaxSteps          = 5
	defaultToolResultRunes   = 800
	defaultHistoryLimit      = 100
	defaultRunHistoryLimit   = 500
)

// LoadAgentConfig 从环境变量读取智能体运行配置，默认行为与原实现保持一致。
func LoadAgentConfig() AgentConfig {
	cfg := AgentConfig{
		EngineTimeouts:     map[string]time.Duration{},
		MaxSteps:           envPositiveInt("ZXQ_AGENT_MAX_STEPS", defaultMaxSteps),
		ToolResultMaxRunes: envPositiveInt("ZXQ_AGENT_TOOL_RESULT_MAX_RUNES", defaultToolResultRunes),
		HistoryLimit:       envPositiveInt("ZXQ_AGENT_HISTORY_LIMIT", defaultHistoryLimit),
		RunHistoryLimit:    envPositiveInt("ZXQ_AGENT_RUN_HISTORY_LIMIT", defaultRunHistoryLimit),
	}
	rawEngines := strings.TrimSpace(os.Getenv("ZXQ_AGENT_ENGINES"))
	if rawEngines == "" {
		rawEngines = defaultEngineOrder
	}
	for _, part := range strings.Split(rawEngines, ",") {
		if name := strings.TrimSpace(part); name != "" {
			cfg.EngineOrder = append(cfg.EngineOrder, name)
		}
	}
	if sec := envPositiveInt("ZXQ_AGENT_REACT_TIMEOUT_SECONDS", int(defaultReactTimeout/time.Second)); sec > 0 {
		cfg.EngineTimeouts[AgentEngineReAct] = time.Duration(sec) * time.Second
	}
	if sec := envPositiveInt("ZXQ_AGENT_SINGLE_SHOT_TIMEOUT_SECONDS", int(defaultSingleShotTimeout/time.Second)); sec > 0 {
		cfg.EngineTimeouts[AgentEngineSingleShot] = time.Duration(sec) * time.Second
	}
	return cfg
}

func envPositiveInt(key string, def int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// normalized 补齐默认值并把 rule 固定为链尾兜底，避免配置遗漏导致没有规则回退。
func (c AgentConfig) normalized() AgentConfig {
	if c.MaxSteps <= 0 {
		c.MaxSteps = defaultMaxSteps
	}
	if c.ToolResultMaxRunes <= 0 {
		c.ToolResultMaxRunes = defaultToolResultRunes
	}
	if c.HistoryLimit <= 0 {
		c.HistoryLimit = defaultHistoryLimit
	}
	if c.RunHistoryLimit <= 0 {
		c.RunHistoryLimit = defaultRunHistoryLimit
	}
	if len(c.EngineOrder) == 0 {
		for _, part := range strings.Split(defaultEngineOrder, ",") {
			c.EngineOrder = append(c.EngineOrder, strings.TrimSpace(part))
		}
	}
	if c.EngineTimeouts == nil {
		c.EngineTimeouts = map[string]time.Duration{}
	}
	if c.EngineTimeouts[AgentEngineReAct] <= 0 {
		c.EngineTimeouts[AgentEngineReAct] = defaultReactTimeout
	}
	if c.EngineTimeouts[AgentEngineSingleShot] <= 0 {
		c.EngineTimeouts[AgentEngineSingleShot] = defaultSingleShotTimeout
	}
	seen := map[string]bool{}
	order := make([]string, 0, len(c.EngineOrder)+1)
	for _, name := range c.EngineOrder {
		name = strings.TrimSpace(name)
		if name == "" || name == AgentEngineRule || seen[name] {
			continue
		}
		seen[name] = true
		order = append(order, name)
	}
	order = append(order, AgentEngineRule)
	c.EngineOrder = order
	return c
}

func (c AgentConfig) timeoutFor(name string) time.Duration {
	if d := c.EngineTimeouts[name]; d > 0 {
		return d
	}
	switch name {
	case AgentEngineReAct:
		return defaultReactTimeout
	case AgentEngineSingleShot:
		return defaultSingleShotTimeout
	default:
		return 30 * time.Second
	}
}

// ---- 内置引擎 ----

type ruleEngine struct{}

func (ruleEngine) Name() string { return AgentEngineRule }
func (ruleEngine) Decide(_ context.Context, _ AgentInput, base AgentStep, _ func(AgentEvent)) (AgentStep, error) {
	return base, nil
}

type singleShotEngine struct {
	client *LLMClient
}

func (singleShotEngine) Name() string { return AgentEngineSingleShot }
func (e singleShotEngine) Decide(ctx context.Context, in AgentInput, base AgentStep, emit func(AgentEvent)) (AgentStep, error) {
	if emit != nil {
		emit(AgentEvent{Type: "thinking", Message: "模型正在单轮核对事实并选择下一步"})
	}
	return e.client.DecideWithLLM(ctx, in, base)
}

type reactEngine struct {
	client   *LLMClient
	maxSteps int
	toolRune int
}

func (reactEngine) Name() string { return AgentEngineReAct }
func (e reactEngine) Decide(ctx context.Context, in AgentInput, base AgentStep, emit func(AgentEvent)) (AgentStep, error) {
	return e.client.DecideWithReActOptions(ctx, in, base, ReActOptions{
		MaxSteps: e.maxSteps, ToolResultMaxRunes: e.toolRune, OnEvent: emit,
	})
}

func init() {
	mustRegisterEngine(AgentEngineRule, "规则策略", func(_ *LLMClient, _ AgentConfig) Engine {
		return ruleEngine{}
	})
	mustRegisterEngine(AgentEngineSingleShot, "单轮决策", func(llm *LLMClient, _ AgentConfig) Engine {
		return singleShotEngine{client: llm}
	})
	mustRegisterEngine(AgentEngineReAct, "eino ReAct", func(llm *LLMClient, cfg AgentConfig) Engine {
		return reactEngine{client: llm, maxSteps: cfg.MaxSteps, toolRune: cfg.ToolResultMaxRunes}
	})
}

// AgentRuntime 是智能体决策编排器：持有引擎链、超时与预算配置，API/SSE/评测共用同一入口。
type AgentRuntime struct {
	llm       *LLMClient
	cfg       AgentConfig
	engines   map[string]Engine
	retriever MemoryRetriever
}

// NewAgentRuntime 根据配置与模型客户端构造运行时，未注册的引擎会被跳过并记录日志。
func NewAgentRuntime(llm *LLMClient, cfg AgentConfig) *AgentRuntime {
	cfg = cfg.normalized()
	engines := map[string]Engine{}
	for _, name := range cfg.EngineOrder {
		if _, ok := engines[name]; ok {
			continue
		}
		factory, ok := engineFactory(name)
		if !ok {
			log.Printf("忽略未注册的智能体引擎：%s", name)
			continue
		}
		engines[name] = factory(llm, cfg)
	}
	if _, ok := engines[AgentEngineRule]; !ok {
		engines[AgentEngineRule] = ruleEngine{}
	}
	return &AgentRuntime{llm: llm, cfg: cfg, engines: engines, retriever: BigramRetriever{}}
}

// NewAgentRuntimeWithEngines 供测试或外部扩展注入自定义引擎实现。
func NewAgentRuntimeWithEngines(llm *LLMClient, cfg AgentConfig, engines map[string]Engine) *AgentRuntime {
	merged := make(map[string]Engine, len(engines)+1)
	for k, v := range engines {
		if v != nil {
			merged[k] = v
		}
	}
	if _, ok := merged[AgentEngineRule]; !ok {
		merged[AgentEngineRule] = ruleEngine{}
	}
	return &AgentRuntime{llm: llm, cfg: cfg.normalized(), engines: merged, retriever: BigramRetriever{}}
}

// NewRegisteredEngine 按注册名构造引擎，供评测与扩展场景单引擎对比使用。
func NewRegisteredEngine(name string, llm *LLMClient, cfg AgentConfig) (Engine, bool) {
	cfg = cfg.normalized()
	if name == AgentEngineRule {
		return ruleEngine{}, true
	}
	factory, ok := engineFactory(name)
	if !ok {
		return nil, false
	}
	return factory(llm, cfg), true
}

// Normalized 返回补齐默认值、固定 rule 兜底后的配置副本。
func (c AgentConfig) Normalized() AgentConfig { return c.normalized() }

// EngineTimeout 返回指定引擎的超时配置。
func (c AgentConfig) EngineTimeout(name string) time.Duration { return c.normalized().timeoutFor(name) }

// Config 返回规范化后的配置副本。
func (r *AgentRuntime) Config() AgentConfig {
	if r == nil {
		return AgentConfig{}.normalized()
	}
	return r.cfg
}

// Retriever 返回当前记忆检索器，供接口层传给 AgentInput。
func (r *AgentRuntime) Retriever() MemoryRetriever {
	if r == nil || r.retriever == nil {
		return BigramRetriever{}
	}
	return r.retriever
}

// SetRetriever 替换记忆检索实现（例如接入 embedding 或向量库），传 nil 恢复默认实现。
func (r *AgentRuntime) SetRetriever(retriever MemoryRetriever) {
	if r == nil {
		return
	}
	if retriever == nil {
		retriever = BigramRetriever{}
	}
	r.retriever = retriever
}

// HistoryLimit 返回智能体读取本机历史的条数上限。
func (r *AgentRuntime) HistoryLimit() int {
	if r == nil {
		return defaultHistoryLimit
	}
	return r.cfg.HistoryLimit
}

// Decide 按配置的引擎链做一次决策：任一引擎失败就记录回退并尝试下一个，最终由规则引擎兜底。
func (r *AgentRuntime) Decide(ctx context.Context, in AgentInput, emit func(AgentEvent)) DecisionResult {
	started := time.Now()
	base := DecideNextAction(in)
	traceID := uuid.NewString()
	base.TraceID = traceID
	result := DecisionResult{TraceID: traceID, Step: base}
	collector := NewUsageCollector()
	ctx = WithUsageCollector(ctx, collector)
	finish := func() DecisionResult {
		result.Usage = collector.Total()
		for _, rec := range collector.Records() {
			if rec.PromptID != "" {
				result.PromptID = rec.PromptID
				result.PromptVer = rec.PromptVersion
			}
		}
		result.Duration = time.Since(started)
		return result
	}

	if len(PermittedActions(in, base)) <= 1 {
		// 只有一种合规动作（或学生已显式指定动作）时不调用模型选动作，
		// 直接使用规则决策；不产生回退噪声，结果仍带完整工具轨迹与计划。
		base.Engine = AgentEngineRule
		base.EngineLabel = EngineLabel(AgentEngineRule)
		base.DecidedBy = AgentDecidedByRule
		result.Step = base
		return finish()
	}

	if r == nil || r.llm == nil || !r.llm.Available() {
		return finish()
	}

	order := r.cfg.EngineOrder
	for i, name := range order {
		if name == AgentEngineRule {
			break
		}
		engine := r.engines[name]
		if engine == nil {
			continue
		}
		engineCtx, cancel := context.WithTimeout(ctx, r.cfg.timeoutFor(name))
		step, err := engine.Decide(engineCtx, in, base, emit)
		cancel()
		if err == nil {
			step.Engine = name
			step.TraceID = traceID
			if step.DurationMs == 0 && name != AgentEngineRule {
				step.DurationMs = time.Since(started).Milliseconds()
			}
			step.EngineLabel = EngineLabel(name)
			result.Step = step
			return finish()
		}
		next := nextEngineName(order, i, r.engines)
		if next == "" {
			next = AgentEngineRule
		}
		result.Fallbacks = append(result.Fallbacks, FallbackRecord{From: name, To: next, Reason: err.Error()})
		log.Printf("智能体引擎 %s 失败，回退到 %s：%v", name, next, err)
		if emit != nil {
			emit(AgentEvent{
				Type: "fallback", Name: name, Result: next, Message: err.Error(),
				From: name, To: next, Reason: err.Error(),
			})
		}
	}

	base.Engine = AgentEngineRule
	base.EngineLabel = EngineLabel(AgentEngineRule)
	base.DecidedBy = AgentDecidedByRule
	base.DurationMs = 0
	base.TraceID = traceID
	result.Step = base
	return finish()
}

func nextEngineName(order []string, current int, engines map[string]Engine) string {
	for i := current + 1; i < len(order); i++ {
		name := order[i]
		if name == AgentEngineRule {
			return name
		}
		if engines[name] != nil {
			return name
		}
	}
	return AgentEngineRule
}

// 用于校验引擎链配置，返回未知的引擎名。
func ValidateEngineOrder(order []string) []string {
	unknown := []string{}
	for _, name := range order {
		if name == AgentEngineRule {
			continue
		}
		if _, ok := engineFactory(name); !ok {
			unknown = append(unknown, name)
		}
	}
	return unknown
}
