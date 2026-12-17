package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

// MinerUConfig 是外部文档解析服务的配置。
// 解析不塞进主容器：默认走 MinerU 的 HTTP API（Agent API 免 token 限制 10MB/20 页；
// 配置 ZXQ_MINERU_TOKEN 后可用 Standard API 处理 200MB/200 页与 DOCX/HTML/LaTeX 导出）。
type MinerUConfig struct {
	BaseURL  string
	Token    string
	Disabled bool
	Timeout  time.Duration
	// PollInterval 是轮询任务状态的间隔，测试里可以调小。
	PollInterval time.Duration
}

const (
	defaultMinerUBaseURL = "https://mineru.net"
	agentMaxBytes        = 10 * 1024 * 1024
	agentMaxPages        = 20
	standardMaxBytes     = 200 * 1024 * 1024
)

// LoadMinerUConfig 从环境变量读取 MinerU 配置。未配置时默认启用 Agent API（无需密钥）。
func LoadMinerUConfig() MinerUConfig {
	timeout := 180 * time.Second
	if v := strings.TrimSpace(os.Getenv("ZXQ_MINERU_TIMEOUT_SECONDS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			timeout = time.Duration(n) * time.Second
		}
	}
	disabled := strings.ToLower(strings.TrimSpace(os.Getenv("ZXQ_MINERU_DISABLED"))) == "true"
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("ZXQ_MINERU_BASE_URL")), "/")
	if base == "" {
		base = defaultMinerUBaseURL
	}
	return MinerUConfig{
		BaseURL:  base,
		Token:    strings.TrimSpace(os.Getenv("ZXQ_MINERU_TOKEN")),
		Disabled: disabled,
		Timeout:  timeout,
	}
}

// MinerUClient 是 MinerU HTTP API 的最小客户端。
type MinerUClient struct {
	cfg   MinerUConfig
	httpc *http.Client
}

// NewMinerUClient 构造客户端。
func NewMinerUClient(cfg MinerUConfig) *MinerUClient {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultMinerUBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = 180 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	return &MinerUClient{cfg: cfg, httpc: &http.Client{Timeout: 60 * time.Second}}
}

// Available 表示外部解析服务是否启用。
func (c *MinerUClient) Available() bool {
	return c != nil && !c.cfg.Disabled && strings.TrimSpace(c.cfg.BaseURL) != ""
}

// Config 返回当前配置（不含密钥）。
func (c *MinerUClient) Config() MinerUConfig {
	if c == nil {
		return MinerUConfig{}
	}
	return c.cfg
}

type minerUEnvelope struct {
	Code    *int            `json:"code"`
	Msg     string          `json:"msg"`
	MsgCode json.RawMessage `json:"msgCode"`
	Success *bool           `json:"success"`
	Data    json.RawMessage `json:"data"`
}

type minerUError struct {
	Code    string
	Message string
}

func (e *minerUError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "MinerU 解析失败（错误码 " + e.Code + "）"
}

func minerUErrorHint(code string) string {
	switch code {
	case "A0202", "A0211":
		return "MinerU token 无效或已过期，请检查 ZXQ_MINERU_TOKEN。"
	case "-30001":
		return "文件超过 MinerU Agent API 的 10MB 限制，请配置 ZXQ_MINERU_TOKEN 使用 Standard API，或压缩文件后重试。"
	case "-30003":
		return "文件超过 MinerU Agent API 的 20 页限制，请配置 ZXQ_MINERU_TOKEN 使用 Standard API，或只上传需要分析的章节。"
	case "-30002":
		return "MinerU Agent API 不支持这种文件类型，请转换为 PDF 或图片后重试。"
	case "-60018", "-60017", "-60019":
		return "MinerU 今日解析额度已用完或重试受限，请稍后再试，或直接粘贴报告文本。"
	case "-60005":
		return "文件超过 MinerU Standard API 的 200MB 限制。"
	case "-60006":
		return "文件超过 MinerU Standard API 的 200 页限制。"
	}
	return ""
}

// apiJSON 调用 MinerU 接口并返回 data 字段；错误转成可读的中文错误。
func (c *MinerUClient) apiJSON(ctx context.Context, method, endpoint string, token string, payload any) (json.RawMessage, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "*/*")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.httpc.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("MinerU 解析超时：%w", err)
		}
		return nil, fmt.Errorf("连接 MinerU 解析服务失败：%w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var env minerUEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("MinerU 返回了无法解析的内容（HTTP %d）：%s", resp.StatusCode, truncate(string(raw), 160))
	}
	if env.Success != nil && !*env.Success {
		code := rawMsgCode(env.MsgCode)
		msg := env.Msg
		if hint := minerUErrorHint(code); hint != "" {
			msg = hint
		}
		return nil, &minerUError{Code: code, Message: msg}
	}
	if env.Code != nil && *env.Code != 0 {
		code := strconv.Itoa(*env.Code)
		msg := env.Msg
		if hint := minerUErrorHint(code); hint != "" {
			msg = hint
		}
		return nil, &minerUError{Code: code, Message: msg}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MinerU 接口返回状态码 %d：%s", resp.StatusCode, truncate(string(raw), 160))
	}
	return env.Data, nil
}

func rawMsgCode(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	s = strings.Trim(s, `"`)
	return s
}

// ParseFile 调用 MinerU 把本地文件解析为 Markdown。
// 选择顺序：小文件走 Agent API（免 token）；大文件或 Agent 限制错误且配置了 token 时走 Standard API。
func (c *MinerUClient) ParseFile(ctx context.Context, filePath, fileName string) (markdown string, source string, err error) {
	if !c.Available() {
		return "", "", errors.New("未启用 MinerU 外部解析服务")
	}
	info, err := os.Stat(filePath)
	if err != nil {
		return "", "", err
	}
	if info.Size() > standardMaxBytes {
		return "", "", fmt.Errorf("文件超过 200MB 上限，无法解析")
	}
	useStandardFirst := c.cfg.Token != "" && info.Size() > agentMaxBytes
	if useStandardFirst {
		md, err := c.parseStandard(ctx, filePath, fileName)
		if err != nil {
			return "", "", err
		}
		return md, "mineru-standard", nil
	}
	md, err := c.parseAgent(ctx, filePath, fileName)
	if err == nil {
		return md, "mineru-agent", nil
	}
	var me *minerUError
	if c.cfg.Token != "" && errors.As(err, &me) && (me.Code == "-30001" || me.Code == "-30003" || me.Code == "-30002") {
		md2, err2 := c.parseStandard(ctx, filePath, fileName)
		if err2 == nil {
			return md2, "mineru-standard", nil
		}
		return "", "", err2
	}
	return "", "", err
}

func (c *MinerUClient) parseAgent(ctx context.Context, filePath, fileName string) (string, error) {
	if info, err := os.Stat(filePath); err == nil && info.Size() > agentMaxBytes {
		return "", &minerUError{Code: "-30001", Message: minerUErrorHint("-30001")}
	}
	_ = agentMaxPages // 页面数由服务端判定，超限错误会返回 -30003
	payload := map[string]any{
		"file_name":      fileName,
		"language":       "ch",
		"enable_table":   true,
		"is_ocr":         true,
		"enable_formula": true,
	}
	data, err := c.apiJSON(ctx, http.MethodPost, c.cfg.BaseURL+"/api/v1/agent/parse/file", "", payload)
	if err != nil {
		return "", err
	}
	var submitted struct {
		TaskID  string `json:"task_id"`
		FileURL string `json:"file_url"`
	}
	if err := json.Unmarshal(data, &submitted); err != nil || submitted.TaskID == "" || submitted.FileURL == "" {
		return "", errors.New("MinerU Agent API 没有返回上传地址或任务编号")
	}
	if err := c.putFile(ctx, submitted.FileURL, filePath); err != nil {
		return "", err
	}
	deadline := time.Now().Add(c.cfg.Timeout)
	for {
		if time.Now().After(deadline) {
			return "", errors.New("MinerU 解析超时，请稍后重试或直接粘贴报告文本")
		}
		data, err := c.apiJSON(ctx, http.MethodGet, c.cfg.BaseURL+"/api/v1/agent/parse/"+url.PathEscape(submitted.TaskID), "", nil)
		if err != nil {
			return "", err
		}
		var status struct {
			State       string `json:"state"`
			MarkdownURL string `json:"markdown_url"`
			ErrMsg      string `json:"err_msg"`
			ErrCode     any    `json:"err_code"`
		}
		if err := json.Unmarshal(data, &status); err != nil {
			return "", errors.New("MinerU 任务状态无法解析")
		}
		switch strings.ToLower(status.State) {
		case "done":
			if status.MarkdownURL == "" {
				return "", errors.New("MinerU 已完成但没有返回 Markdown 地址")
			}
			return c.downloadText(ctx, status.MarkdownURL)
		case "failed":
			code := fmt.Sprint(status.ErrCode)
			msg := status.ErrMsg
			if hint := minerUErrorHint(code); hint != "" {
				msg = hint
			}
			if msg == "" {
				msg = "MinerU 解析失败"
			}
			return "", &minerUError{Code: code, Message: msg}
		}
		if err := sleepCtx(ctx, c.cfg.PollInterval); err != nil {
			return "", err
		}
	}
}

func (c *MinerUClient) parseStandard(ctx context.Context, filePath, fileName string) (string, error) {
	if c.cfg.Token == "" {
		return "", errors.New("未配置 ZXQ_MINERU_TOKEN，无法使用 MinerU Standard API 解析大文件")
	}
	dataID := "knowbr-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	payload := map[string]any{
		"files": []map[string]any{{
			"name":    fileName,
			"data_id": dataID,
		}},
		"model_version":  "vlm",
		"enable_formula": true,
		"enable_table":   true,
		"language":       "ch",
	}
	data, err := c.apiJSON(ctx, http.MethodPost, c.cfg.BaseURL+"/api/v4/file-urls/batch", c.cfg.Token, payload)
	if err != nil {
		return "", err
	}
	var submitted struct {
		BatchID  string   `json:"batch_id"`
		FileURLs []string `json:"file_urls"`
	}
	if err := json.Unmarshal(data, &submitted); err != nil || submitted.BatchID == "" || len(submitted.FileURLs) == 0 {
		return "", errors.New("MinerU Standard API 没有返回上传地址或批次编号")
	}
	if err := c.putFile(ctx, submitted.FileURLs[0], filePath); err != nil {
		return "", err
	}
	deadline := time.Now().Add(c.cfg.Timeout)
	for {
		if time.Now().After(deadline) {
			return "", errors.New("MinerU 解析超时，请稍后重试或直接粘贴报告文本")
		}
		data, err := c.apiJSON(ctx, http.MethodGet, c.cfg.BaseURL+"/api/v4/extract-results/batch/"+url.PathEscape(submitted.BatchID), c.cfg.Token, nil)
		if err != nil {
			return "", err
		}
		var status struct {
			ExtractResult []struct {
				FileName   string `json:"file_name"`
				State      string `json:"state"`
				FullZipURL string `json:"full_zip_url"`
				ErrMsg     string `json:"err_msg"`
				ErrCode    any    `json:"err_code"`
			} `json:"extract_result"`
		}
		if err := json.Unmarshal(data, &status); err != nil {
			return "", errors.New("MinerU 批次状态无法解析")
		}
		for _, entry := range status.ExtractResult {
			if entry.FileName != "" && entry.FileName != fileName {
				continue
			}
			switch strings.ToLower(entry.State) {
			case "done":
				if entry.FullZipURL == "" {
					return "", errors.New("MinerU 已完成但没有返回结果压缩包地址")
				}
				return c.downloadZipMarkdown(ctx, entry.FullZipURL)
			case "failed":
				code := fmt.Sprint(entry.ErrCode)
				msg := entry.ErrMsg
				if hint := minerUErrorHint(code); hint != "" {
					msg = hint
				}
				if msg == "" {
					msg = "MinerU 解析失败"
				}
				return "", &minerUError{Code: code, Message: msg}
			}
		}
		if err := sleepCtx(ctx, c.cfg.PollInterval); err != nil {
			return "", err
		}
	}
}

func (c *MinerUClient) putFile(ctx context.Context, uploadURL, filePath string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, f)
	if err != nil {
		return err
	}
	req.ContentLength = info.Size()
	resp, err := c.httpc.Do(req)
	if err != nil {
		return fmt.Errorf("上传文件到 MinerU 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNonAuthoritativeInfo {
		return fmt.Errorf("上传文件到 MinerU 失败（HTTP %d）", resp.StatusCode)
	}
	return nil
}

func (c *MinerUClient) downloadText(ctx context.Context, downloadURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.httpc.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载解析结果失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载解析结果失败（HTTP %d）", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (c *MinerUClient) downloadZipMarkdown(ctx context.Context, zipURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, zipURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.httpc.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载解析结果失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载解析结果失败（HTTP %d）", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", err
	}
	return extractMarkdownFromZip(raw)
}

func extractMarkdownFromZip(raw []byte) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", fmt.Errorf("解析结果压缩包无法打开：%w", err)
	}
	var best *zip.File
	bestSize := int64(-1)
	for _, f := range reader.File {
		name := path.Clean(f.Name)
		if strings.HasPrefix(name, "..") || strings.HasPrefix(name, "/") || strings.Contains(name, "../") {
			continue
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.EqualFold(path.Ext(name), ".md") {
			if int64(f.UncompressedSize64) > bestSize {
				best = f
				bestSize = int64(f.UncompressedSize64)
			}
		}
	}
	if best == nil {
		return "", errors.New("解析结果里没有 Markdown 文件")
	}
	rc, err := best.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	md, err := io.ReadAll(io.LimitReader(rc, 8<<20))
	if err != nil {
		return "", err
	}
	return string(md), nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
