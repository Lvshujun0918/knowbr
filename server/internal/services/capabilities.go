package services

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"strings"
	"sync"
	"text/template"
	"time"
)

// 能力使用的提示编号与版本。提示正文放在 prompts/<id>.<version>.tmpl，
// 版本变更通过新增 .v2 文件与升级引用完成，避免静默改提示导致历史结果不可解释。
const (
	PromptDiagnosisEnhance   = "diagnosis_enhance"
	PromptSummaryEnhance     = "summary_enhance"
	PromptAnswerQuestion     = "answer_question"
	PromptHintEnhance        = "hint_enhance"
	PromptDecisionSingleShot = "decision_single_shot"
	PromptDecisionReAct      = "decision_react"
	PromptEvidenceExtract    = "evidence_extract"
	PromptDiagnosisAnalyze   = "diagnosis_analyze"
	PromptHintGenerate       = "hint_generate"
	PromptRevisionAssess     = "revision_assess"
	PromptTransferGenerate   = "transfer_generate"
	PromptTransferScore      = "transfer_score"
	PromptVersionV1          = "v1"
)

//go:embed prompts/*.tmpl
var promptFS embed.FS

// CapabilityInfo 是可以对外展示与登记的能力元信息。
type CapabilityInfo struct {
	Name          string `json:"name"`
	PromptID      string `json:"promptId"`
	PromptVersion string `json:"promptVersion"`
}

var capabilityRegistry = struct {
	sync.RWMutex
	order []string
	items map[string]CapabilityInfo
}{items: map[string]CapabilityInfo{}}

// RegisterCapabilityInfo 注册能力元信息；重复注册返回错误，便于发现扩展冲突。
func RegisterCapabilityInfo(info CapabilityInfo) error {
	if strings.TrimSpace(info.Name) == "" || strings.TrimSpace(info.PromptID) == "" {
		return errors.New("能力名称与提示编号不能为空")
	}
	if info.PromptVersion == "" {
		info.PromptVersion = PromptVersionV1
	}
	capabilityRegistry.Lock()
	defer capabilityRegistry.Unlock()
	if _, exists := capabilityRegistry.items[info.Name]; exists {
		return fmt.Errorf("能力 %s 已经注册", info.Name)
	}
	capabilityRegistry.items[info.Name] = info
	capabilityRegistry.order = append(capabilityRegistry.order, info.Name)
	return nil
}

func mustRegisterCapabilityInfo(info CapabilityInfo) {
	if err := RegisterCapabilityInfo(info); err != nil {
		panic(err)
	}
}

// CapabilityInfos 返回按注册顺序排列的能力元信息。
func CapabilityInfos() []CapabilityInfo {
	capabilityRegistry.RLock()
	defer capabilityRegistry.RUnlock()
	out := make([]CapabilityInfo, 0, len(capabilityRegistry.order))
	for _, name := range capabilityRegistry.order {
		out = append(out, capabilityRegistry.items[name])
	}
	return out
}

// CapabilityInfoByName 按名称查询能力。
func CapabilityInfoByName(name string) (CapabilityInfo, bool) {
	capabilityRegistry.RLock()
	defer capabilityRegistry.RUnlock()
	info, ok := capabilityRegistry.items[name]
	return info, ok
}

type promptPair struct {
	system *template.Template
	user   *template.Template
}

var promptCache sync.Map // key: id+"."+version -> *promptPair

func loadPrompt(id, version string) (*promptPair, error) {
	key := id + "." + version
	if cached, ok := promptCache.Load(key); ok {
		return cached.(*promptPair), nil
	}
	raw, err := promptFS.ReadFile("prompts/" + key + ".tmpl")
	if err != nil {
		return nil, fmt.Errorf("读取提示模板 %s 失败：%w", key, err)
	}
	parts := strings.SplitN(string(raw), "\n---USER---\n", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("提示模板 %s 缺少 ---USER--- 分隔行", key)
	}
	system, err := template.New(key + ".system").Option("missingkey=error").Parse(parts[0])
	if err != nil {
		return nil, fmt.Errorf("解析提示模板 %s 系统部分失败：%w", key, err)
	}
	user, err := template.New(key + ".user").Option("missingkey=error").Parse(parts[1])
	if err != nil {
		return nil, fmt.Errorf("解析提示模板 %s 用户部分失败：%w", key, err)
	}
	pair := &promptPair{system: system, user: user}
	promptCache.Store(key, pair)
	return pair, nil
}

// renderPrompt 渲染版本化提示模板，返回系统提示与用户提示。
func renderPrompt(id, version string, vars map[string]any) (system, user string, err error) {
	pair, err := loadPrompt(id, version)
	if err != nil {
		return "", "", err
	}
	var sb, ub bytes.Buffer
	if err := pair.system.Execute(&sb, vars); err != nil {
		return "", "", fmt.Errorf("渲染提示模板 %s.%s 系统部分失败：%w", id, version, err)
	}
	if err := pair.user.Execute(&ub, vars); err != nil {
		return "", "", fmt.Errorf("渲染提示模板 %s.%s 用户部分失败：%w", id, version, err)
	}
	return strings.TrimSpace(sb.String()), strings.TrimSpace(ub.String()), nil
}

// CapabilitySpec 描述一个由模型完成的能力：提示版本、变量构造、解析与校验。
// 新增能力只需定义 Spec、注册元信息并调用 ExecuteCapability，不再在 LLMClient 上堆叠方法。
type CapabilitySpec[In any, Out any] struct {
	Name          string
	PromptID      string
	PromptVersion string
	Timeout       time.Duration
	// Stream 为 true 表示输出是可直接展示的纯文本，请求带 SSE 时按 token 流式推送。
	Stream bool
	// StreamFields 非 nil 表示输出是结构化 JSON，但允许按路径白名单把字符串字段的增量
	// 推送到前端临时卡片；敏感字段（如迁移题参考答案）不进入白名单。
	StreamFields func(path string) bool
	SessionID    func(In) string
	BuildVars    func(In) map[string]any
	Parse        func(raw string) (Out, error)
	Validate     func(In, Out) error
}

// llmRepairRetries 是解析或校验失败后自动让模型修正重试的次数；测试可调小或置零。
var llmRepairRetries = 1

// buildCapabilityRepairPrompt 把上一次输出与校验错误附在原始提示后，要求模型只修正格式/内容问题。
func buildCapabilityRepairPrompt(originalUser, lastRaw string, lastErr error) string {
	var b strings.Builder
	b.WriteString(originalUser)
	b.WriteString("\n\n【上一次输出】\n")
	b.WriteString(truncate(lastRaw, 4000))
	b.WriteString("\n\n【未通过校验】\n")
	b.WriteString(lastErr.Error())
	b.WriteString("\n\n请修正上述问题并重新输出完整结果；只输出要求的格式，不要附加解释或代码块标记。")
	return b.String()
}

// ExecuteCapability 执行一次能力调用：检查可用性、渲染提示、记录用量元数据、调用模型并做解析与校验。
// 解析或校验失败时会在同一超时预算内自动让模型按错误修正重试；传输失败不重试。
// 最终失败由调用方决定回退到模板文本还是规则决策，能力层不伪造成功结果。
// 每次执行（含修复重试）只发出一颗 CapabilityEvent，供观测层统计真实模型参与度与回退。
func ExecuteCapability[In any, Out any](ctx context.Context, c *LLMClient, spec CapabilitySpec[In, Out], in In) (out Out, err error) {
	started := time.Now()
	collector := UsageCollectorFromContext(ctx)
	if collector == nil {
		collector = NewUsageCollector()
		ctx = WithUsageCollector(ctx, collector)
	}
	before := collector.Total()
	sessionID := ""
	if spec.SessionID != nil {
		sessionID = spec.SessionID(in)
	}
	defer func() {
		model := ""
		if c != nil {
			model = c.Model()
		}
		errText := ""
		if err != nil {
			errText = err.Error()
		}
		notifyCapability(ctx, CapabilityEvent{
			Capability: spec.Name, PromptID: spec.PromptID, PromptVersion: spec.PromptVersion,
			SessionID: sessionID, Model: model, DurationMs: time.Since(started).Milliseconds(),
			Usage: usageDiff(collector.Total(), before), Error: errText,
		})
	}()
	if c == nil || !c.Available() {
		return out, errors.New("未配置大模型 API Key")
	}
	// 能力预算至少覆盖配置的单次调用超时，避免调大 ZXQ_LLM_TIMEOUT_SECONDS 后仍被默认值截断。
	timeout := spec.Timeout
	if c.cfg.Timeout > timeout {
		timeout = c.cfg.Timeout
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	vars := map[string]any{}
	if spec.BuildVars != nil {
		vars = spec.BuildVars(in)
	}
	system, user, err := renderPrompt(spec.PromptID, spec.PromptVersion, vars)
	if err != nil {
		return out, err
	}
	ctx = withCallMeta(ctx, spec.Name, spec.PromptID, spec.PromptVersion)
	streamHandler := deltaHandlerFromContext(ctx)
	fieldHandler := fieldDeltaHandlerFromContext(ctx)
	attempts := 1 + llmRepairRetries
	if attempts < 1 {
		attempts = 1
	}
	lastRaw := ""
	lastErr := error(nil)
	for attempt := 0; attempt < attempts; attempt++ {
		callPrompt := user
		if attempt > 0 {
			callPrompt = buildCapabilityRepairPrompt(user, lastRaw, lastErr)
		}
		callCtx := ctx
		if attempt == 0 {
			switch {
			case spec.Stream && streamHandler != nil:
				callCtx = withDeltaEmitter(ctx, func(text string) {
					streamHandler(spec.Name, text)
				})
			case spec.StreamFields != nil && fieldHandler != nil:
				extractor := newJSONFieldExtractor(spec.StreamFields, func(field, text string) {
					fieldHandler(spec.Name, field, text)
				})
				callCtx = withDeltaEmitter(ctx, extractor.Feed)
			}
		} else {
			// 修复重试不再重复推送流式增量，等最终结果替换界面预览。
			callCtx = withDeltaEmitter(ctx, nil)
		}
		raw, chatErr := c.Chat(callCtx, system, callPrompt, sessionID)
		if chatErr != nil {
			var zero Out
			return zero, chatErr
		}
		lastRaw = raw
		parsed, parseErr := spec.Parse(raw)
		if parseErr == nil && spec.Validate != nil {
			parseErr = spec.Validate(in, parsed)
		}
		if parseErr == nil {
			return parsed, nil
		}
		lastErr = parseErr
		if attempt+1 < attempts && ctx.Err() == nil {
			continue
		}
		var zero Out
		return zero, lastErr
	}
	var zero Out
	if lastErr == nil {
		lastErr = errors.New("大模型未返回可用结果")
	}
	return zero, lastErr
}

func init() {
	for _, info := range []CapabilityInfo{
		{Name: diagnosisCapability.Name, PromptID: diagnosisCapability.PromptID, PromptVersion: diagnosisCapability.PromptVersion},
		{Name: summaryCapability.Name, PromptID: summaryCapability.PromptID, PromptVersion: summaryCapability.PromptVersion},
		{Name: answerCapability.Name, PromptID: answerCapability.PromptID, PromptVersion: answerCapability.PromptVersion},
		{Name: hintCapability.Name, PromptID: hintCapability.PromptID, PromptVersion: hintCapability.PromptVersion},
		{Name: singleShotCapability.Name, PromptID: singleShotCapability.PromptID, PromptVersion: singleShotCapability.PromptVersion},
		{Name: "agent.react", PromptID: PromptDecisionReAct, PromptVersion: PromptVersionV1},
		{Name: evidenceExtractCapability.Name, PromptID: evidenceExtractCapability.PromptID, PromptVersion: evidenceExtractCapability.PromptVersion},
		{Name: diagnosisAnalyzeCapability.Name, PromptID: diagnosisAnalyzeCapability.PromptID, PromptVersion: diagnosisAnalyzeCapability.PromptVersion},
		{Name: hintGenerateCapability.Name, PromptID: hintGenerateCapability.PromptID, PromptVersion: hintGenerateCapability.PromptVersion},
		{Name: revisionAssessCapability.Name, PromptID: revisionAssessCapability.PromptID, PromptVersion: revisionAssessCapability.PromptVersion},
		{Name: transferGenerateCapability.Name, PromptID: transferGenerateCapability.PromptID, PromptVersion: transferGenerateCapability.PromptVersion},
		{Name: transferScoreCapability.Name, PromptID: transferScoreCapability.PromptID, PromptVersion: transferScoreCapability.PromptVersion},
	} {
		mustRegisterCapabilityInfo(info)
	}
}
