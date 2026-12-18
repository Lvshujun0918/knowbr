package services

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// LLMConfig 是大模型接入配置。未配置 API Key 时应用自动使用规则模式。
type LLMConfig struct {
	Enabled bool
	BaseURL string
	APIKey  string
	Model   string
	// Timeout 是流式调用等待首个输出与相邻增量间隔的上限，不限制整段流式响应的总时长；
	// 转发层忽略 stream 参数返回完整 JSON 时，仍按单次调用总时长处理。
	Timeout time.Duration
	// ExtraHeaders 是随每次请求发送的额外请求头。值中的 {{session}} 会被替换为本轮学习会话编号，
	// 用于像 OpenCode Go 这样要求客户端上报稳定会话标识的服务。
	ExtraHeaders map[string]string
	// UserAgent 标识调用方身份；默认值不是通用 SDK，便于服务端区分流量。
	UserAgent string
	// MaxTokens 是单次回复的输出上限；0 表示不传，交给服务端默认值。
	// 推理类模型（如 GLM-4.7）会把思维链也算进这个额度，需要显式调大。
	MaxTokens int
}

// defaultUserAgent 是本应用对外声明的客户端标识。
const defaultUserAgent = "zhixingqiao-knowbr/1.0"

// sessionPlaceholder 是额外请求头中代表学习会话编号的占位符。
const sessionPlaceholder = "{{session}}"

// LoadLLMConfig 从环境变量读取配置，密钥只保存在服务端。
func LoadLLMConfig() LLMConfig {
	timeout := 20 * time.Second
	if v := strings.TrimSpace(os.Getenv("ZXQ_LLM_TIMEOUT_SECONDS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			timeout = time.Duration(n) * time.Second
		}
	}
	baseURL := strings.TrimRight(firstNonEmpty(os.Getenv("ZXQ_LLM_BASE_URL"), "https://api.openai.com/v1"), "/")
	apiKey := firstNonEmpty(os.Getenv("ZXQ_LLM_API_KEY"), os.Getenv("OPENAI_API_KEY"))
	model := firstNonEmpty(os.Getenv("ZXQ_LLM_MODEL"), "gpt-4o-mini")
	maxTokens := 0
	if v := strings.TrimSpace(os.Getenv("ZXQ_LLM_MAX_TOKENS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxTokens = n
		}
	}
	enabled := apiKey != "" && strings.ToLower(strings.TrimSpace(os.Getenv("ZXQ_LLM_DISABLED"))) != "true"
	return LLMConfig{
		Enabled:      enabled,
		BaseURL:      baseURL,
		APIKey:       apiKey,
		Model:        model,
		Timeout:      timeout,
		ExtraHeaders: parseExtraHeaders(os.Getenv("ZXQ_LLM_EXTRA_HEADERS")),
		UserAgent:    firstNonEmpty(os.Getenv("ZXQ_LLM_USER_AGENT"), defaultUserAgent),
		MaxTokens:    maxTokens,
	}
}

// parseExtraHeaders 解析形如 `x-opencode-session={{session}};X-Other=1` 的额外请求头配置。
// 分隔符可用分号、逗号或换行；条目缺少名称或取值时直接跳过，不阻断启动。
func parseExtraHeaders(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == ',' || r == '\n'
	}) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.Index(part, "=")
		if i <= 0 {
			continue
		}
		name := strings.TrimSpace(part[:i])
		value := strings.TrimSpace(part[i+1:])
		if name == "" || value == "" {
			continue
		}
		out[name] = value
	}
	return out
}

// LLMClient 是 OpenAI 兼容 Chat Completions 接口的最小客户端。
type LLMClient struct {
	cfg     LLMConfig
	httpc   *http.Client
	streamc *http.Client
}

// NewLLMClient 构造客户端。streamc 不设总超时，由流式看门狗按首个输出与增量间隔控制。
func NewLLMClient(cfg LLMConfig) *LLMClient {
	return &LLMClient{
		cfg:     cfg,
		httpc:   &http.Client{Timeout: cfg.Timeout},
		streamc: &http.Client{},
	}
}

// Available 表示当前是否真的可以调用大模型。
func (c *LLMClient) Available() bool {
	return c != nil && c.cfg.Enabled && strings.TrimSpace(c.cfg.APIKey) != ""
}

// Model 返回当前模型名称，用于界面标注。
func (c *LLMClient) Model() string { return c.cfg.Model }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model         string             `json:"model"`
	Messages      []chatMessage      `json:"messages"`
	Temperature   float64            `json:"temperature"`
	MaxTokens     int                `json:"max_tokens,omitempty"`
	Stream        bool               `json:"stream,omitempty"`
	StreamOptions *chatStreamOptions `json:"stream_options,omitempty"`
}

type chatStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// llmRetryBackoff 是遇到限流或临时故障时的重试间隔；测试里会调小。
var llmRetryBackoff = []time.Duration{1200 * time.Millisecond, 3 * time.Second}

// retryableStatus 判断这次失败是否值得重试：限流与网关临时故障可以，参数错误不行。
func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (c *LLMClient) marshalChatRequest(system, user string, stream bool) ([]byte, error) {
	req := chatRequest{
		Model: c.cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: 0.2,
		MaxTokens:   c.cfg.MaxTokens,
	}
	if stream {
		req.Stream = true
		req.StreamOptions = &chatStreamOptions{IncludeUsage: true}
	}
	return json.Marshal(req)
}

// Chat 调用 Chat Completions 接口，任何失败都会返回错误交由上层回退到规则模式。
// 所有请求统一走流式接口：上下文带 deltaEmitter 时把正文增量实时回调给 SSE，否则只累积完整正文。
// 遇到限流或网关临时故障会按 llmRetryBackoff 重试；sessionID 用于填充额外请求头中的 {{session}} 占位符。
func (c *LLMClient) Chat(ctx context.Context, system, user, sessionID string) (string, error) {
	if !c.Available() {
		return "", errors.New("未配置大模型 API Key，当前为规则模式")
	}
	return c.chatStream(ctx, system, user, sessionID, deltaEmitterFromContext(ctx))
}

// chatStream 请求流式 Chat Completions，逐段回调正文增量并累积完整内容；
// 与 Chat 一样在遇到限流/网关临时故障时退避重试，但一旦已推送过正文就不再重试，避免重复显示。
func (c *LLMClient) chatStream(ctx context.Context, system, user, sessionID string, onDelta func(string)) (string, error) {
	body, err := c.marshalChatRequest(system, user, true)
	if err != nil {
		return "", err
	}
	var lastErr error
	for attempt := 0; ; attempt++ {
		content, usage, retryable, err := c.chatStreamOnce(ctx, body, sessionID, onDelta)
		if err == nil {
			c.recordUsage(ctx, usage)
			return content, nil
		}
		lastErr = err
		if !retryable || attempt >= len(llmRetryBackoff) {
			return "", lastErr
		}
		select {
		case <-ctx.Done():
			return "", lastErr
		case <-time.After(llmRetryBackoff[attempt]):
		}
	}
}

func (c *LLMClient) chatStreamOnce(ctx context.Context, body []byte, sessionID string, onDelta func(string)) (string, TokenUsage, bool, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	watchdog := startStreamWatchdog(ctx, c.cfg.Timeout, cancel)
	defer watchdog.close()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", TokenUsage{}, false, err
	}
	c.applyRequestHeaders(req, sessionID)
	resp, err := c.streamc.Do(req)
	if err != nil {
		if watchdog.timedOut() {
			return "", TokenUsage{}, false, streamTimeoutError(false, c.cfg.Timeout)
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return "", TokenUsage{}, false, fmt.Errorf("调用大模型接口超时：%w", err)
		}
		return "", TokenUsage{}, true, fmt.Errorf("调用大模型接口失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", TokenUsage{}, retryableStatus(resp.StatusCode), fmt.Errorf("大模型接口返回状态码 %d：%s", resp.StatusCode, truncate(string(raw), 200))
	}
	// 某些转发层会忽略 stream 参数直接返回完整 JSON，按非流式结果处理。
	if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			if watchdog.timedOut() {
				return "", TokenUsage{}, false, fmt.Errorf("调用大模型接口超时：%s 内未读完完整响应", c.cfg.Timeout)
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", TokenUsage{}, false, fmt.Errorf("调用大模型接口超时：%w", err)
			}
			return "", TokenUsage{}, false, err
		}
		content, usage, err := parseChatCompletion(raw)
		if err == nil && onDelta != nil && content != "" {
			onDelta(content)
		}
		return content, usage, false, err
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	var sb strings.Builder
	var usage TokenUsage
	emitted := false
	sawDelta := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var chunk chatStreamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return "", TokenUsage{}, false, fmt.Errorf("大模型流式返回内容无法解析：%w", err)
		}
		if chunk.Error != nil {
			return "", TokenUsage{}, false, errors.New("大模型接口报错：" + chunk.Error.Message)
		}
		if chunk.Usage != nil {
			usage = TokenUsage{
				PromptTokens:     chunk.Usage.PromptTokens,
				CompletionTokens: chunk.Usage.CompletionTokens,
				TotalTokens:      chunk.Usage.TotalTokens,
			}
			if usage.TotalTokens == 0 {
				usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
			}
		}
		for _, choice := range chunk.Choices {
			delta := choice.Delta
			if delta.Content != "" || delta.ReasoningContent != "" {
				sawDelta = true
				watchdog.touch()
			}
			text := delta.Content
			if text == "" {
				continue
			}
			emitted = true
			sb.WriteString(text)
			if onDelta != nil {
				onDelta(text)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		if watchdog.timedOut() {
			return "", TokenUsage{}, false, streamTimeoutError(sawDelta, c.cfg.Timeout)
		}
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return "", TokenUsage{}, false, fmt.Errorf("调用大模型接口超时：%w", err)
		}
		return "", TokenUsage{}, !emitted, fmt.Errorf("读取大模型流式响应失败：%w", err)
	}
	content := strings.TrimSpace(sb.String())
	if content == "" {
		return "", TokenUsage{}, false, errors.New("大模型返回了空内容：推理过程可能占满输出上限，可调大 ZXQ_LLM_MAX_TOKENS 后重试")
	}
	return content, usage, false, nil
}

// streamTimeoutError 区分等待首个输出超时与流式输出中途空闲超时，便于按阶段排查。
func streamTimeoutError(sawDelta bool, timeout time.Duration) error {
	if sawDelta {
		return fmt.Errorf("调用大模型接口超时：超过 %s 未收到新的输出", timeout)
	}
	return fmt.Errorf("调用大模型接口超时：等待首个输出超过 %s", timeout)
}

// streamWatchdog 在流式调用中限制等待首个输出与相邻增量的最大间隔。
// 每收到一段模型输出就重新计时；开始输出后不限制整段响应的总时长。
// 超时后通过 cancel 中断上游请求，避免连接一直挂着。
type streamWatchdog struct {
	activity chan struct{}
	expired  chan struct{}
	done     chan struct{}
}

func startStreamWatchdog(parent context.Context, timeout time.Duration, cancel context.CancelFunc) *streamWatchdog {
	w := &streamWatchdog{
		activity: make(chan struct{}, 1),
		expired:  make(chan struct{}),
		done:     make(chan struct{}),
	}
	if timeout <= 0 {
		return w
	}
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		for {
			select {
			case <-w.activity:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(timeout)
			case <-timer.C:
				close(w.expired)
				cancel()
				return
			case <-w.done:
				return
			case <-parent.Done():
				return
			}
		}
	}()
	return w
}

func (w *streamWatchdog) touch() {
	select {
	case w.activity <- struct{}{}:
	default:
	}
}

func (w *streamWatchdog) timedOut() bool {
	select {
	case <-w.expired:
		return true
	default:
		return false
	}
}

func (w *streamWatchdog) close() { close(w.done) }

// parseChatCompletion 解析非流式 Chat Completions 响应。
func parseChatCompletion(raw []byte) (string, TokenUsage, error) {
	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", TokenUsage{}, fmt.Errorf("大模型返回内容不是有效 JSON：%w", err)
	}
	if parsed.Error != nil {
		return "", TokenUsage{}, errors.New("大模型接口报错：" + parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return "", TokenUsage{}, errors.New("大模型没有返回任何内容")
	}
	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if content == "" {
		return "", TokenUsage{}, errors.New("大模型返回了空内容：推理过程可能占满输出上限，可调大 ZXQ_LLM_MAX_TOKENS 后重试")
	}
	var usage TokenUsage
	if parsed.Usage != nil {
		usage = TokenUsage{
			PromptTokens: parsed.Usage.PromptTokens, CompletionTokens: parsed.Usage.CompletionTokens,
			TotalTokens: parsed.Usage.TotalTokens,
		}
		if usage.TotalTokens == 0 {
			usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
		}
	}
	return content, usage, nil
}

type diagnosisCapIn struct {
	Diag      Diagnosis
	In        DiagnoseInput
	SessionID string
}

type diagnosisCapOut struct {
	MainIssue string `json:"mainIssue"`
	Reasoning string `json:"reasoning"`
	NextStep  string `json:"nextStep"`
}

var diagnosisCapability = CapabilitySpec[diagnosisCapIn, diagnosisCapOut]{
	Name: "diagnosis.enhance", PromptID: PromptDiagnosisEnhance, PromptVersion: PromptVersionV1,
	SessionID: func(in diagnosisCapIn) string { return in.SessionID },
	BuildVars: func(in diagnosisCapIn) map[string]any {
		return map[string]any{"Facts": buildDiagnosisFacts(in.Diag, in.In)}
	},
	Parse: func(raw string) (diagnosisCapOut, error) {
		var payload diagnosisCapOut
		err := unmarshalJSONBlock(raw, &payload)
		return payload, err
	},
	Validate: func(in diagnosisCapIn, out diagnosisCapOut) error {
		if strings.TrimSpace(out.MainIssue) == "" && strings.TrimSpace(out.Reasoning) == "" && strings.TrimSpace(out.NextStep) == "" {
			return errors.New("大模型返回内容结构不完整，缺少主要问题、理由与下一步建议")
		}
		allowed := allowedNumbers(in.Diag, in.In)
		if bad, _ := ungroundedNumber(out.MainIssue+" "+out.Reasoning+" "+out.NextStep, allowed); bad != "" {
			return fmt.Errorf("大模型输出引入了未提供的数值「%s」", bad)
		}
		return nil
	},
}

func buildDiagnosisFacts(diag Diagnosis, in DiagnoseInput) string {
	var facts strings.Builder
	facts.WriteString("学生解释：" + in.Explanation + "\n")
	facts.WriteString("学生困惑：" + in.Question + "\n")
	if in.Metrics != nil {
		facts.WriteString(fmt.Sprintf("程序计算的整体准确率：%.4f\n", in.Metrics.Accuracy))
		facts.WriteString(fmt.Sprintf("程序计算的宏平均F1：%.4f\n", in.Metrics.MacroF1))
		facts.WriteString("矩阵事实：\n- " + strings.Join(diag.MatrixFacts, "\n- ") + "\n")
		facts.WriteString("召回率为0的类别：" + strings.Join(in.Metrics.ZeroRecallClass, "、") + "\n")
	} else {
		facts.WriteString("未提供混淆矩阵，禁止编造任何类别指标数值。\n")
	}
	facts.WriteString("规则引擎给出的主要问题：" + diag.MainIssue + "\n")
	facts.WriteString("规则引擎给出的诊断理由：" + diag.Reasoning + "\n")
	facts.WriteString("规则引擎给出的下一步建议：" + diag.NextStep + "\n")
	return facts.String()
}

// EnhanceDiagnosis 使用大模型润色诊断的自然语言部分。
// 约束：类别、证据、指标数值一律沿用规则引擎结果；若模型引入未提供的数据，则整段回退。
func (c *LLMClient) EnhanceDiagnosis(ctx context.Context, diag Diagnosis, in DiagnoseInput, sessionID string) (Diagnosis, error) {
	out, err := ExecuteCapability(ctx, c, diagnosisCapability, diagnosisCapIn{Diag: diag, In: in, SessionID: sessionID})
	if err != nil {
		return diag, err
	}
	enhanced := diag
	// 缺少的字段用规则基线补齐，不因个别字段缺失整条回退。
	if v := strings.TrimSpace(out.MainIssue); v != "" {
		enhanced.MainIssue = v
	}
	if v := strings.TrimSpace(out.Reasoning); v != "" {
		enhanced.Reasoning = v
	}
	if v := strings.TrimSpace(out.NextStep); v != "" {
		enhanced.NextStep = v
	}
	enhanced.LLMUsed = true
	enhanced.Source = "llm"
	enhanced.LLMNote = "自然语言表达由大模型组织，指标数值与诊断类别仍来自规则引擎与程序计算。"
	return enhanced, nil
}

type summaryCapIn struct {
	Summary   Summary
	SessionID string
}

var summaryCapability = CapabilitySpec[summaryCapIn, string]{
	Name: "summary.enhance", PromptID: PromptSummaryEnhance, PromptVersion: PromptVersionV1, Stream: true,
	SessionID: func(in summaryCapIn) string { return in.SessionID },
	BuildVars: func(in summaryCapIn) map[string]any {
		return map[string]any{"Facts": in.Summary.TeacherSummary}
	},
	Parse: func(raw string) (string, error) {
		return strings.TrimSpace(raw), nil
	},
	Validate: func(in summaryCapIn, out string) error {
		if strings.TrimSpace(out) == "" {
			return errors.New("大模型返回了空摘要，保留规则版本")
		}
		if bad, _ := ungroundedNumber(out, allowedNumbersFromSummary(in.Summary)); bad != "" {
			return fmt.Errorf("大模型输出引入了未提供的数值「%s」", bad)
		}
		return nil
	},
}

// EnhanceSummary 使用大模型润色教师摘要（失败时保留规则版本）。
func (c *LLMClient) EnhanceSummary(ctx context.Context, summary Summary, sessionID string) (string, error) {
	out, err := ExecuteCapability(ctx, c, summaryCapability, summaryCapIn{Summary: summary, SessionID: sessionID})
	if err != nil {
		return summary.TeacherSummary, err
	}
	return out, nil
}

// numberPatternLLM 与证据抽取共用数字正则，千分位写法按一个数值整体匹配。
var numberPatternLLM = numberInText

// addTextNumberVariants 把文本中出现的全部数字及其等价写法加入允许集合。
func addTextNumberVariants(set map[string]bool, texts ...string) {
	for _, text := range texts {
		for _, m := range numberPatternLLM.FindAllString(text, -1) {
			addNumberVariants(set, m)
		}
	}
}

func allowedNumbers(diag Diagnosis, in DiagnoseInput) map[string]bool {
	set := map[string]bool{}
	add := func(v float64) {
		addNumberVariants(set, strconv.FormatFloat(v, 'f', -1, 64))
		set[fmt.Sprintf("%.0f", v)] = true
		set[fmt.Sprintf("%.1f", v)] = true
		set[fmt.Sprintf("%.2f", v)] = true
		set[fmt.Sprintf("%.3f", v)] = true
		set[fmt.Sprintf("%.0f", v*100)] = true
		set[fmt.Sprintf("%.1f", v*100)] = true
	}
	if in.Metrics != nil {
		add(in.Metrics.Total)
		add(in.Metrics.Correct)
		add(in.Metrics.Accuracy)
		add(in.Metrics.MacroF1)
		add(in.Metrics.WeightedF1)
		add(in.Metrics.MaxClassRatio)
		for _, c := range in.Metrics.Classes {
			add(c.Support)
			add(c.Recall)
			add(c.Precision)
			add(c.F1)
		}
	}
	// 学生自己提交的所有文本都算“已提供的数值”：模型只是复述它们不算编造。
	setTexts := []string{
		in.ExperimentTitle, in.ExperimentGoal, in.DatasetDescription, in.ModelName,
		in.CodeSnippet, in.ExecutionLog, in.MetricsText, in.Explanation, in.Question,
		diag.MainIssue, diag.Reasoning, diag.NextStep, diag.TeacherReason,
		diag.Contradiction.Claim, diag.Contradiction.Detail,
	}
	setTexts = append(setTexts, diag.Evidence...)
	setTexts = append(setTexts, diag.MatrixFacts...)
	for _, c := range diag.Claims {
		setTexts = append(setTexts, c.Quote, c.KnowledgePoint, c.Judgment, c.Reason, c.Evidence, c.EvidenceBoundary, c.NextQuestion)
	}
	for _, k := range diag.Knowledge {
		setTexts = append(setTexts, k.Name, k.Note)
	}
	for _, n := range diag.EvidenceNeeds {
		setTexts = append(setTexts, n.Name, n.Impact)
	}
	for _, a := range diag.MatchedArchetypes {
		setTexts = append(setTexts, a.Name, a.KnowledgePoint)
	}
	if in.Evidence != nil {
		setTexts = append(setTexts, in.Evidence.Goal, in.Evidence.CoreClaim, in.Evidence.Method, in.Evidence.Data)
		setTexts = append(setTexts, in.Evidence.NumericFacts...)
		for _, kr := range in.Evidence.KeyResults {
			setTexts = append(setTexts, kr.Label, kr.Value, kr.Quote)
		}
		for _, cl := range in.Evidence.Claims {
			setTexts = append(setTexts, cl.Text, cl.Quote)
		}
	}
	addTextNumberVariants(set, setTexts...)
	return set
}

func allowedNumbersFromSummary(s Summary) map[string]bool {
	set := map[string]bool{}
	// 教师摘要基于整份结构化记录改写，记录里出现过的数字都允许引用。
	if raw, err := json.Marshal(s); err == nil {
		addTextNumberVariants(set, string(raw))
	}
	addTextNumberVariants(set, s.TeacherSummary, s.InitialExplanation, s.MainIssue, s.DiagnosisReasoning)
	return set
}

// numbersGrounded 检查模型输出中的数字是否都出现在允许范围内（防止编造指标）。
func numbersGrounded(text string, allowed map[string]bool) bool {
	_, bad := ungroundedNumber(text, allowed)
	return bad == ""
}

// ungroundedNumber 返回第一个不在允许范围内的数字，供回退原因使用，便于定位模型具体编造了什么。
func ungroundedNumber(text string, allowed map[string]bool) (string, string) {
	for _, m := range numberPatternLLM.FindAllString(text, -1) {
		norm := normalizeNumber(m)
		if allowed[m] || allowed[norm] {
			continue
		}
		if v, err := strconv.ParseFloat(norm, 64); err == nil {
			matched := false
			for k := range allowed {
				// 允许写成带千分位的数值，也允许 0.95 与 95% 这类等价写法。
				av, err := strconv.ParseFloat(normalizeNumber(k), 64)
				if err == nil && math.Abs(av-v) < 1e-9 {
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		// 只放行单个数字：它们通常是“第 3 轮”“2 类”这类序数与数量表达，不构成指标。
		// 两位及以上的数值必须能在学生提交的材料或规则引擎文本中找到，
		// 因此“准确率 97%”这类编造的两位数指标会被拦住并回退规则模式。
		if len(norm) == 1 {
			continue
		}
		return m, text
	}
	return "", ""
}

// jsonObjectCandidates 按括号配平提取模型输出中的 JSON 对象候选，
// 容忍代码块围栏、前后说明文字以及说明文字里出现的多余大括号。
func jsonObjectCandidates(raw string) []string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	out := []string{}
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		if obj, ok := balancedJSONObject(s[i:]); ok {
			out = append(out, obj)
			i += len(obj) - 1
		}
	}
	if len(out) == 0 {
		if start := strings.Index(s, "{"); start >= 0 {
			if end := strings.LastIndex(s, "}"); end > start {
				out = append(out, s[start:end+1])
			}
		}
	}
	return out
}

// balancedJSONObject 从第一个字符（必须是 '{'）开始找到与之配平的右括号。
func balancedJSONObject(s string) (string, bool) {
	if len(s) == 0 || s[0] != '{' {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i+1], true
			}
		}
	}
	return "", false
}

func unmarshalJSONBlock(raw string, target any) error {
	candidates := jsonObjectCandidates(raw)
	if len(candidates) == 0 {
		return errors.New("大模型未返回 JSON 结构")
	}
	var lastErr error
	for _, candidate := range candidates {
		if err := json.Unmarshal([]byte(candidate), target); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return fmt.Errorf("大模型返回的 JSON 无法解析：%w", lastErr)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// askMaxRunes 限制回答长度：助教回答要短，太长就变成讲义。
const askMaxRunes = 600

// ErrOutOfScope 表示问题超出当前实验任务范围，应直接告知学生，而不是硬答。
var ErrOutOfScope = errors.New("这个问题超出本次实验的任务范围，请先回到当前实验的知识点")

// AskRequest 描述一次「学生向智能体提问」的上下文。
type AskRequest struct {
	Question    string
	TaskType    string
	Diagnosis   Diagnosis
	Metrics     *MatrixMetrics
	Hints       []models.Hint
	Revisions   []models.Revision
	Title       string
	Goal        string
	Dataset     string
	ModelName   string
	Log         string
	Explanation string
	StudentQ    string
	// Report 是报告原文摘录，Evidence 是解析出的证据卡；上传报告的新对话流程会传入，
	// 旧的手动填表流程保持为空。回答中的数字仍须在材料、报告或程序结果中出现。
	Report   string
	Evidence *EvidenceCard
	// TransferInProgress 表示当前处于迁移测试且尚未作答，用于约束问答直接给出迁移题答案。
	TransferInProgress bool
}

type answerCapOut struct {
	Answer string
}

var answerCapability = CapabilitySpec[AskRequest, answerCapOut]{
	Name: "ask.answer", PromptID: PromptAnswerQuestion, PromptVersion: PromptVersionV1, Stream: true,
	BuildVars: func(req AskRequest) map[string]any {
		return map[string]any{"Facts": buildAskFacts(req), "MaxRunes": askMaxRunes}
	},
	Parse: func(raw string) (answerCapOut, error) {
		answer := strings.TrimSpace(raw)
		if answer == "" {
			return answerCapOut{}, errors.New("模型没有给出回答")
		}
		return answerCapOut{Answer: answer}, nil
	},
	Validate: func(req AskRequest, out answerCapOut) error {
		if bad, _ := ungroundedNumber(out.Answer, askAllowedNumbers(req)); bad != "" {
			return fmt.Errorf("回答引入了未提供的数值「%s」，已拦下", bad)
		}
		return nil
	},
}

func buildAskFacts(req AskRequest) string {
	taskType := req.TaskType
	if taskType == "" {
		taskType = req.Diagnosis.TaskType
	}
	facts := strings.Builder{}
	fmt.Fprintf(&facts, "任务类型：%s\n", content.TaskTypeLabel(taskType))
	if req.Title != "" {
		fmt.Fprintf(&facts, "实验名称：%s\n", req.Title)
	}
	if req.Goal != "" {
		fmt.Fprintf(&facts, "实验目标：%s\n", req.Goal)
	}
	if req.Dataset != "" {
		fmt.Fprintf(&facts, "数据情况：%s\n", req.Dataset)
	}
	if req.ModelName != "" {
		fmt.Fprintf(&facts, "模型：%s\n", req.ModelName)
	}
	if req.Explanation != "" {
		fmt.Fprintf(&facts, "学生的初始解释：%s\n", req.Explanation)
	}
	if req.StudentQ != "" {
		fmt.Fprintf(&facts, "学生当时最困惑的问题：%s\n", req.StudentQ)
	}
	if req.Evidence != nil {
		for _, line := range EvidenceSummaryLines(*req.Evidence) {
			fmt.Fprintf(&facts, "报告证据：%s\n", line)
		}
	}
	if strings.TrimSpace(req.Report) != "" {
		fmt.Fprintf(&facts, "报告原文摘录：%s\n", truncate(req.Report, 4000))
	}
	fmt.Fprintf(&facts, "诊断结论：%s\n", req.Diagnosis.MainIssue)
	if len(req.Diagnosis.Evidence) > 0 {
		fmt.Fprintf(&facts, "诊断引用的证据：%s\n", strings.Join(req.Diagnosis.Evidence, "；"))
	}
	if req.Metrics != nil {
		fmt.Fprintf(&facts, "程序算出的指标：总样本 %.0f，正确 %.0f，准确率 %.3f，宏平均 F1 %.3f\n",
			req.Metrics.Total, req.Metrics.Correct, req.Metrics.Accuracy, req.Metrics.MacroF1)
	}
	if len(req.Hints) > 0 {
		levels := make([]string, 0, len(req.Hints))
		for _, h := range req.Hints {
			levels = append(levels, fmt.Sprintf("%d 级", h.Level))
		}
		fmt.Fprintf(&facts, "已经给过的提示：%s\n", strings.Join(levels, "、"))
	}
	if len(req.Revisions) > 0 {
		fmt.Fprintf(&facts, "学生最近一次修正解释：%s\n", truncate(req.Revisions[len(req.Revisions)-1].Content, 400))
	}
	if req.TransferInProgress {
		facts.WriteString("当前处于迁移测试阶段：如果学生的提问是在索要当前迁移题的答案、完整解答或让你代替作答，请只给思考方向或检查要点，不要直接给出完整解答。\n")
	}
	fmt.Fprintf(&facts, "学生现在的问题：%s\n", strings.TrimSpace(req.Question))
	return facts.String()
}

// AnswerQuestion 让大模型在本次实验的上下文里回答学生提问。
// 约束：只谈本任务类型；不得编造数字；材料不足时说明缺什么，而不是给结论。
func (c *LLMClient) AnswerQuestion(ctx context.Context, req AskRequest) (string, error) {
	if !c.Available() {
		return "", errors.New("未配置大模型 API Key")
	}
	taskType := req.TaskType
	if taskType == "" {
		taskType = req.Diagnosis.TaskType
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		return "", errors.New("请先写下你的问题")
	}
	for _, bad := range content.ForbiddenConcepts(taskType) {
		if strings.Contains(question, bad) {
			return "", fmt.Errorf("%w：「%s」不属于当前任务", ErrOutOfScope, bad)
		}
	}
	out, err := ExecuteCapability(ctx, c, answerCapability, req)
	if err != nil {
		return "", err
	}
	answer := out.Answer
	if utf8.RuneCountInString(answer) > askMaxRunes+80 {
		answer = truncate(answer, askMaxRunes)
	}
	return answer, nil
}

// askAllowedNumbers 汇总回答里允许出现的数字：学生材料、诊断证据与程序指标。
func askAllowedNumbers(req AskRequest) map[string]bool {
	latest := ""
	if len(req.Revisions) > 0 {
		latest = req.Revisions[len(req.Revisions)-1].Content
	}
	allowed := allowedNumbers(req.Diagnosis, DiagnoseInput{
		ExperimentTitle:    req.Title,
		ExperimentGoal:     req.Goal,
		DatasetDescription: req.Dataset,
		ModelName:          req.ModelName,
		ExecutionLog:       req.Log,
		Explanation:        req.Explanation,
		Question:           req.StudentQ + " " + req.Question + " " + latest,
	})
	if req.Metrics != nil {
		add := func(v float64) {
			addNumberVariants(allowed, strconv.FormatFloat(v, 'f', -1, 64))
			for _, f := range []string{"%.0f", "%.1f", "%.2f", "%.3f"} {
				allowed[fmt.Sprintf(f, v)] = true
			}
			allowed[fmt.Sprintf("%.0f", v*100)] = true
			allowed[fmt.Sprintf("%.1f", v*100)] = true
		}
		add(req.Metrics.Total)
		add(req.Metrics.Correct)
		add(req.Metrics.Accuracy)
		add(req.Metrics.MacroF1)
		add(req.Metrics.WeightedF1)
		for _, cl := range req.Metrics.Classes {
			add(cl.Support)
			add(cl.Recall)
			add(cl.Precision)
			add(cl.F1)
		}
	}
	// 报告原文、证据卡、历史提示与修正里出现过的数字都属于已提供材料。
	texts := []string{req.Report, req.StudentQ, req.Question, latest}
	for _, h := range req.Hints {
		texts = append(texts, h.Content, h.Why)
	}
	for _, r := range req.Revisions {
		texts = append(texts, r.Content, r.Feedback)
		texts = append(texts, r.Points...)
		texts = append(texts, r.AddressedKeywords...)
		texts = append(texts, r.MissingKeywords...)
	}
	if req.Evidence != nil {
		texts = append(texts, EvidenceSummaryLines(*req.Evidence)...)
		texts = append(texts, req.Evidence.NumericFacts...)
	}
	addTextNumberVariants(allowed, texts...)
	return allowed
}
