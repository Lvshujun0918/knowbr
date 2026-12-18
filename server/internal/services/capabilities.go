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
	// Stream 为 true 表示输出是可直接展示的纯文本，请求带 SSE 时按 token 流式推送；
	// 结构化 JSON 能力保持非流式，避免把未校验的 JSON 原文或未通过校验的字段推到界面。
	Stream    bool
	SessionID func(In) string
	BuildVars     func(In) map[string]any
	Parse         func(raw string) (Out, error)
	Validate      func(In, Out) error
}

// ExecuteCapability 执行一次能力调用：检查可用性、渲染提示、记录用量元数据、调用模型并做解析与校验。
// 失败由调用方决定回退到模板文本还是规则决策，能力层不伪造成功结果。
// 成功与失败都会发出 CapabilityEvent，供观测层统计真实模型参与度与回退。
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
	if spec.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, spec.Timeout)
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
	if spec.Stream {
		if handler := deltaHandlerFromContext(ctx); handler != nil {
			ctx = withDeltaEmitter(ctx, func(text string) {
				handler(spec.Name, text)
			})
		}
	}
	raw, err := c.Chat(ctx, system, user, sessionID)
	if err != nil {
		return out, err
	}
	out, err = spec.Parse(raw)
	if err != nil {
		return out, err
	}
	if spec.Validate != nil {
		if err := spec.Validate(in, out); err != nil {
			var zero Out
			return zero, err
		}
	}
	return out, nil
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
