package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"knowbr/server/internal/models"
)

// 动作权限：只读动作不产生写入，建议动作只提示下一步，写入动作会改变会话状态。
const (
	ActionPermissionRead    = "read"
	ActionPermissionSuggest = "suggest"
	ActionPermissionWrite   = "write"
)

// ActionSpec 描述一个智能体动作的元数据。
// 新增动作时注册 ActionSpec 并实现对应 Executor，执行、界面与评测都从注册表读取，
// 不再需要在多个 switch 里各写一份。
type ActionSpec struct {
	Code       string `json:"code"`
	Label      string `json:"label"`
	Title      string `json:"title"`
	Permission string `json:"permission"`
	// Executable 表示服务端提供了该动作的副作用执行器（例如给出提示、标记教师介入）。
	Executable bool `json:"executable"`
	// AutoCanAct 表示该动作允许学生点击「让智能体决定下一步」自动执行。
	AutoCanAct bool `json:"autoCanAct"`
	Order      int  `json:"order"`
}

var actionRegistry = struct {
	sync.RWMutex
	order []string
	items map[string]ActionSpec
}{items: map[string]ActionSpec{}}

// RegisterAction 注册一个动作。重复注册返回错误，避免扩展时悄悄覆盖已有动作。
func RegisterAction(spec ActionSpec) error {
	if strings.TrimSpace(spec.Code) == "" {
		return errors.New("动作代码不能为空")
	}
	if strings.TrimSpace(spec.Label) == "" || strings.TrimSpace(spec.Title) == "" {
		return fmt.Errorf("动作 %s 缺少中文标签或标题", spec.Code)
	}
	if spec.Permission == "" {
		spec.Permission = ActionPermissionRead
	}
	actionRegistry.Lock()
	defer actionRegistry.Unlock()
	if _, exists := actionRegistry.items[spec.Code]; exists {
		return fmt.Errorf("动作 %s 已经注册", spec.Code)
	}
	actionRegistry.items[spec.Code] = spec
	actionRegistry.order = append(actionRegistry.order, spec.Code)
	return nil
}

// MustRegisterAction 供内置动作初始化使用：注册失败说明代码重复，直接 panic 暴露问题。
func MustRegisterAction(spec ActionSpec) {
	if err := RegisterAction(spec); err != nil {
		panic(err)
	}
}

// ActionSpecByCode 按代码读取动作元数据。
func ActionSpecByCode(code string) (ActionSpec, bool) {
	actionRegistry.RLock()
	defer actionRegistry.RUnlock()
	spec, ok := actionRegistry.items[code]
	return spec, ok
}

// AllActionSpecs 返回按声明顺序排列的动作元数据。
func AllActionSpecs() []ActionSpec {
	actionRegistry.RLock()
	defer actionRegistry.RUnlock()
	out := make([]ActionSpec, 0, len(actionRegistry.order))
	for _, code := range actionRegistry.order {
		out = append(out, actionRegistry.items[code])
	}
	return out
}

func agentActionLabel(code string) string {
	if spec, ok := ActionSpecByCode(code); ok {
		return spec.Label
	}
	return code
}

func agentActionTitle(code string) string {
	if spec, ok := ActionSpecByCode(code); ok {
		return spec.Title
	}
	return code
}

func actionAutoCanAct(code string) bool {
	if spec, ok := ActionSpecByCode(code); ok {
		return spec.AutoCanAct
	}
	return false
}

func init() {
	MustRegisterAction(ActionSpec{
		Code: AgentAskEvidence, Label: "先补齐必需证据",
		Title:      "材料还不足以支撑下一步辅导，先请你补充必需证据",
		Permission: ActionPermissionRead, Order: 1,
	})
	MustRegisterAction(ActionSpec{
		Code: AgentGiveHint, Label: "给出下一级提示",
		Title:      "下一步给你一级更深的提示，而不是直接给答案",
		Permission: ActionPermissionWrite, Executable: true, AutoCanAct: true, Order: 2,
	})
	MustRegisterAction(ActionSpec{
		Code: AgentVerifyRevision, Label: "等待学生的修正解释",
		Title:      "请用自己的话重新解释，系统会判断是否有所推进",
		Permission: ActionPermissionRead, Order: 3,
	})
	MustRegisterAction(ActionSpec{
		Code: AgentAdvanceTransfer, Label: "推进迁移测试",
		Title:      "用一道新情境题检验能否迁移",
		Permission: ActionPermissionSuggest, Order: 4,
	})
	MustRegisterAction(ActionSpec{
		Code: AgentEscalate, Label: "建议教师介入",
		Title:      "规则模式的提示已难以推进，建议教师当面辅导",
		Permission: ActionPermissionWrite, Executable: true, Order: 5,
	})
	MustRegisterAction(ActionSpec{
		Code: AgentComplete, Label: "本轮学习已完成",
		Title:      "学习闭环已完成",
		Permission: ActionPermissionRead, Order: 6,
	})
}

// ToolParam 描述工具参数。只读工具可以为空参数；带参数的工具由模型按 JSON 传入。
type ToolParam struct {
	Name     string `json:"name"`
	Desc     string `json:"desc"`
	Type     string `json:"type"` // string | integer | number | boolean
	Required bool   `json:"required"`
}

// ToolSpec 是只读事实工具的元数据与权限声明。
type ToolSpec struct {
	Name       string      `json:"name"`
	Purpose    string      `json:"purpose"`
	Desc       string      `json:"desc"`
	Permission string      `json:"permission"`
	Params     []ToolParam `json:"params,omitempty"`
}

// ToolEnv 是一次工具执行可用的上下文。工具只读这个上下文，不直接改会话或数据库。
type ToolEnv struct {
	Input          AgentInput
	Candidates     []string
	Memory         *AgentMemory
	Retriever      MemoryRetriever
	MaxResultRunes int
}

// AgentTool 是统一注册的只读事实工具，规则轨迹与 ReAct 工具共用同一实现。
type AgentTool interface {
	Spec() ToolSpec
	Run(env ToolEnv, args json.RawMessage) (string, error)
}

var toolRegistry = struct {
	sync.RWMutex
	order []string
	items map[string]AgentTool
}{items: map[string]AgentTool{}}

// RegisterTool 注册只读工具；重复注册返回错误。
func RegisterTool(t AgentTool) error {
	if t == nil {
		return errors.New("工具不能为空")
	}
	spec := t.Spec()
	if strings.TrimSpace(spec.Name) == "" {
		return errors.New("工具名称不能为空")
	}
	if strings.TrimSpace(spec.Purpose) == "" || strings.TrimSpace(spec.Desc) == "" {
		return fmt.Errorf("工具 %s 缺少用途说明或模型描述", spec.Name)
	}
	toolRegistry.Lock()
	defer toolRegistry.Unlock()
	if _, exists := toolRegistry.items[spec.Name]; exists {
		return fmt.Errorf("工具 %s 已经注册", spec.Name)
	}
	toolRegistry.items[spec.Name] = t
	toolRegistry.order = append(toolRegistry.order, spec.Name)
	return nil
}

// MustRegisterTool 供内置工具初始化使用。
func MustRegisterTool(t AgentTool) {
	if err := RegisterTool(t); err != nil {
		panic(err)
	}
}

// ToolByName 按名称查找工具。
func ToolByName(name string) (AgentTool, bool) {
	toolRegistry.RLock()
	defer toolRegistry.RUnlock()
	t, ok := toolRegistry.items[name]
	return t, ok
}

// AllToolSpecs 返回全部工具元数据，顺序按注册顺序。
func AllToolSpecs() []ToolSpec {
	toolRegistry.RLock()
	defer toolRegistry.RUnlock()
	out := make([]ToolSpec, 0, len(toolRegistry.order))
	for _, name := range toolRegistry.order {
		out = append(out, toolRegistry.items[name].Spec())
	}
	return out
}

// AllTools 返回全部已注册工具。
func AllTools() []AgentTool {
	toolRegistry.RLock()
	defer toolRegistry.RUnlock()
	out := make([]AgentTool, 0, len(toolRegistry.order))
	for _, name := range toolRegistry.order {
		out = append(out, toolRegistry.items[name])
	}
	return out
}

// ExecRequest 是动作执行器收到的请求：决策步骤与当前会话。
type ExecRequest struct {
	Session *models.Session
	Step    AgentStep
	// RequestedByStudent 表示动作由学生主动点击触发（用于提示卡片标记主动请求）。
	RequestedByStudent bool
}

// ExecResult 是动作执行结果，接口层负责把通用字段写回响应。
type ExecResult struct {
	Executed  bool
	Note      string
	Hint      *models.Hint
	Hints     []models.Hint
	HintState *models.HintState
}

// Executor 是动作副作用执行器。带副作用的能力通过 Executor 注册，模型只读工具不直接写库。
type Executor interface {
	Execute(ctx context.Context, req ExecRequest) (ExecResult, error)
}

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

// Engine 是决策链路的统一接口：规则、单轮、ReAct 以及后续新增的引擎都实现它。
type Engine interface {
	Name() string
	Decide(ctx context.Context, in AgentInput, base AgentStep, emit func(AgentEvent)) (AgentStep, error)
}

// EngineFactory 根据模型客户端和配置构造一个引擎，便于按配置启用不同决策链路。
type EngineFactory func(llm *LLMClient, cfg AgentConfig) Engine

var engineRegistry = struct {
	sync.RWMutex
	order     []string
	factories map[string]EngineFactory
	labels    map[string]string
}{factories: map[string]EngineFactory{}, labels: map[string]string{}}

// RegisterEngine 注册一个决策引擎及其中文名；重复注册返回错误。
func RegisterEngine(name, label string, factory EngineFactory) error {
	if strings.TrimSpace(name) == "" || factory == nil {
		return errors.New("引擎名称与构造函数不能为空")
	}
	if label == "" {
		label = name
	}
	engineRegistry.Lock()
	defer engineRegistry.Unlock()
	if _, exists := engineRegistry.factories[name]; exists {
		return fmt.Errorf("引擎 %s 已经注册", name)
	}
	engineRegistry.factories[name] = factory
	engineRegistry.labels[name] = label
	engineRegistry.order = append(engineRegistry.order, name)
	return nil
}

func mustRegisterEngine(name, label string, factory EngineFactory) {
	if err := RegisterEngine(name, label, factory); err != nil {
		panic(err)
	}
}

// EngineNames 返回按注册顺序排列的引擎名称。
func EngineNames() []string {
	engineRegistry.RLock()
	defer engineRegistry.RUnlock()
	return append([]string(nil), engineRegistry.order...)
}

// EngineLabel 返回引擎中文名，未知引擎原样返回。
func EngineLabel(name string) string {
	engineRegistry.RLock()
	defer engineRegistry.RUnlock()
	if label, ok := engineRegistry.labels[name]; ok {
		return label
	}
	return name
}

func engineFactory(name string) (EngineFactory, bool) {
	engineRegistry.RLock()
	defer engineRegistry.RUnlock()
	f, ok := engineRegistry.factories[name]
	return f, ok
}

// AgentConfig 是智能体运行配置：引擎链、超时与预算。默认行为与原实现保持一致。
type AgentConfig struct {
	EngineOrder        []string
	EngineTimeouts     map[string]time.Duration
	MaxSteps           int
	ToolResultMaxRunes int
	HistoryLimit       int
	RunHistoryLimit    int
}

// FallbackRecord 记录一次引擎链回退，供观测与评测使用。
type FallbackRecord struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// DecisionResult 是一次智能体决策的完整结果与运行元数据。
type DecisionResult struct {
	TraceID   string
	Step      AgentStep
	Fallbacks []FallbackRecord
	Usage     TokenUsage
	PromptID  string
	PromptVer string
	Duration  time.Duration
}
