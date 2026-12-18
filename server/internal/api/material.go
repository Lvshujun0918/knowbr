package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

const (
	defaultMaterialMaxMB = 25
	materialParseTimeout = 5 * time.Minute
)

var localTextExts = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".py": true, ".json": true,
	".csv": true, ".tex": true, ".log": true, ".html": true, ".htm": true,
	".ipynb": true, ".docx": true,
}

var mineruExts = map[string]bool{
	".pdf": true, ".png": true, ".jpg": true, ".jpeg": true, ".bmp": true,
	".webp": true, ".gif": true, ".doc": true, ".docx": true, ".ppt": true,
	".pptx": true, ".xls": true, ".xlsx": true, ".html": true,
}

func materialMaxBytes() int64 {
	mb := defaultMaterialMaxMB
	if v := strings.TrimSpace(os.Getenv("ZXQ_MATERIAL_MAX_MB")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			mb = n
		}
	}
	return int64(mb) << 20
}

func materialDTO(m *models.Material) models.MaterialDTO {
	dto := models.MaterialDTO{
		ID:          m.ID,
		CreatedAt:   m.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   m.UpdatedAt.Format(time.RFC3339),
		Title:       m.Title,
		SourceName:  m.SourceName,
		FileType:    m.FileType,
		Size:        m.Size,
		Status:      m.Status,
		Error:       m.Error,
		ParseSource: m.ParseSource,
		IsDemo:      m.IsDemo,
		Markdown:    m.Markdown,
	}
	if strings.TrimSpace(m.EvidenceJSON) != "" {
		dto.Evidence = json.RawMessage(m.EvidenceJSON)
	}
	return dto
}

// CreateMaterial 处理 POST /api/materials：只接收 multipart 文件上传（file 字段）。
func (s *Server) CreateMaterial(c *gin.Context) {
	s.createUploadedMaterial(c)
}

func (s *Server) createUploadedMaterial(c *gin.Context) {
	maxBytes := materialMaxBytes()
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes+(2<<20))
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		fail(c, 400, "UPLOAD_BAD_FORM", "上传失败：请使用文件上传表单，文件大小上限 "+strconv.FormatInt(maxBytes>>20, 10)+"MB。", err.Error())
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		fail(c, 400, "FILE_MISSING", "请选择要上传的报告文件。", err.Error())
		return
	}
	if fileHeader.Size <= 0 {
		fail(c, 400, "FILE_EMPTY", "上传的文件是空的。", "")
		return
	}
	if fileHeader.Size > maxBytes {
		fail(c, 400, "UPLOAD_TOO_LARGE", "文件超过 "+strconv.FormatInt(maxBytes>>20, 10)+"MB 上限，请压缩或只上传需要分析的章节。", "")
		return
	}
	originalName := filepath.Base(strings.TrimSpace(fileHeader.Filename))
	if originalName == "" || originalName == "." {
		originalName = "report"
	}
	ext := strings.ToLower(filepath.Ext(originalName))
	if !localTextExts[ext] && !mineruExts[ext] {
		fail(c, 400, "UNSUPPORTED_FILE", "暂不支持这种文件类型（"+ext+"）。请上传 PDF、Word、图片、Markdown、TXT 或 IPYNB。", "")
		return
	}
	src, err := fileHeader.Open()
	if err != nil {
		fail(c, 500, "INTERNAL", "读取上传文件失败："+err.Error(), "")
		return
	}
	defer src.Close()
	raw, err := io.ReadAll(io.LimitReader(src, maxBytes+1))
	if err != nil {
		fail(c, 500, "INTERNAL", "读取上传文件失败："+err.Error(), "")
		return
	}

	now := time.Now().UTC()
	m := &models.Material{
		ID:         uuid.NewString(),
		CreatedAt:  now,
		UpdatedAt:  now,
		Title:      firstNonEmptyString(strings.TrimSpace(c.PostForm("title")), strings.TrimSuffix(originalName, ext)),
		SourceName: originalName,
		FileType:   strings.TrimPrefix(ext, "."),
		Size:       int64(len(raw)),
		Status:     models.MaterialParsing,
	}
	// 保存原始文件，便于后续重新解析或核对（目录与 SQLite 数据卷一致）。
	dir := filepath.Join(s.materialDir, m.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(c, 500, "INTERNAL", "创建材料目录失败："+err.Error(), "")
		return
	}
	savedPath := filepath.Join(dir, sanitizeMaterialFileName(originalName))
	if err := os.WriteFile(savedPath, raw, 0o644); err != nil {
		fail(c, 500, "INTERNAL", "保存上传文件失败："+err.Error(), "")
		return
	}
	m.FilePath = savedPath

	// 文本类文件本地解析（不依赖外部服务）；PDF/图片/Office 走 MinerU 外部 API。
	if localTextExts[ext] {
		markdown, err := extractLocalText(ext, raw)
		if err != nil || strings.TrimSpace(markdown) == "" {
			m.Status = models.MaterialFailed
			m.Error = "未能从文件中读到文字：" + errString(err)
			if err := s.store.CreateMaterial(m); err != nil {
				fail(c, 500, "INTERNAL", "保存材料失败："+err.Error(), "")
				return
			}
			c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
			return
		}
		m.Markdown = services.NormalizeReportMarkdown(markdown)
		if err := s.store.CreateMaterial(m); err != nil {
			fail(c, 500, "INTERNAL", "保存材料失败："+err.Error(), "")
			return
		}
		go s.finalizeMaterialAsync(m.ID, markdown, "local-"+strings.TrimPrefix(ext, "."))
		c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
		return
	}

	if s.mineru == nil || !s.mineru.Available() {
		m.Status = models.MaterialFailed
		m.Error = "当前未启用 MinerU 解析服务（ZXQ_MINERU_DISABLED=true），无法解析 PDF/图片/Office 文件。请上传 Markdown、TXT、DOCX 等文本类文件，或开启 MinerU 后重试。"
		if err := s.store.CreateMaterial(m); err != nil {
			fail(c, 500, "INTERNAL", "保存材料失败："+err.Error(), "")
			return
		}
		c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
		return
	}
	if err := s.store.CreateMaterial(m); err != nil {
		fail(c, 500, "INTERNAL", "保存材料失败："+err.Error(), "")
		return
	}
	materialID := m.ID
	fileName := originalName
	filePath := savedPath
	go s.parseMaterialAsync(materialID, filePath, fileName)
	c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
}

// finalizeMaterialAsync 在后台完成证据卡抽取与材料落库；演示材料与本地文本上传共用，
// 避免大模型多块抽取阻塞 HTTP 请求而触发网关超时。
func (s *Server) finalizeMaterialAsync(materialID, markdown, parseSource string) {
	ctx, cancel := context.WithTimeout(context.Background(), materialParseTimeout+30*time.Second)
	defer cancel()
	ctx = s.withCapabilityObserver(ctx, materialID)
	m, err := s.store.GetMaterial(materialID)
	if err != nil {
		return
	}
	s.finalizeMaterial(ctx, m, markdown, parseSource)
	m.UpdatedAt = time.Now().UTC()
	_ = s.store.SaveMaterial(m)
}

func (s *Server) parseMaterialAsync(materialID, filePath, fileName string) {
	ctx, cancel := context.WithTimeout(context.Background(), materialParseTimeout+30*time.Second)
	defer cancel()
	ctx = s.withCapabilityObserver(ctx, materialID)
	m, err := s.store.GetMaterial(materialID)
	if err != nil {
		return
	}
	markdown, source, err := s.mineru.ParseFile(ctx, filePath, fileName)
	if err != nil {
		m.Status = models.MaterialFailed
		m.Error = "MinerU 解析失败：" + err.Error() + "。可以重试，或上传 Markdown、TXT、DOCX 文本类文件。"
		m.UpdatedAt = time.Now().UTC()
		_ = s.store.SaveMaterial(m)
		return
	}
	if strings.TrimSpace(markdown) == "" {
		m.Status = models.MaterialFailed
		m.Error = "MinerU 返回了空的解析结果，请检查文件或上传文本类文件。"
		m.UpdatedAt = time.Now().UTC()
		_ = s.store.SaveMaterial(m)
		return
	}
	s.finalizeMaterial(ctx, m, markdown, source)
	m.UpdatedAt = time.Now().UTC()
	_ = s.store.SaveMaterial(m)
}

// finalizeMaterial 由解析后的 Markdown 生成通用证据卡与提交草稿。
// 配置大模型时先由模型按章节抽取并做原文锚点校验，失败或无模型时退回规则抽取。
func (s *Server) finalizeMaterial(ctx context.Context, m *models.Material, markdown, parseSource string) {
	fallbackTitle := m.Title
	if strings.TrimSpace(fallbackTitle) == "" {
		fallbackTitle = m.SourceName
	}
	markdown = services.NormalizeReportMarkdown(markdown)
	card := s.materialEvidenceCard(ctx, markdown, fallbackTitle, parseSource)
	sub := services.EvidenceToSubmission(card, markdown)
	m.Markdown = markdown
	m.ParseSource = parseSource
	m.EvidenceJSON = encodeJSON(card)
	m.SubmissionJSON = encodeJSON(sub)
	m.Status = models.MaterialParsed
	m.Error = ""
	if strings.TrimSpace(card.Title) != "" && card.Title != "报告材料" {
		m.Title = card.Title
	}
	m.UpdatedAt = time.Now().UTC()
}

// materialEvidenceCard 生成证据卡；内置演示报告内容固定，抽取出的大模型证据卡按内容哈希缓存，
// 重复载入演示时直接复用，避免每次都让学生等待模型分块抽取。只缓存真正由大模型产出的结果，
// 失败回退的规则版本不缓存，便于下次重试模型。
func (s *Server) materialEvidenceCard(ctx context.Context, markdown, fallbackTitle, parseSource string) services.EvidenceCard {
	cacheable := parseSource == "builtin-demo"
	key := ""
	if cacheable {
		sum := sha256.Sum256([]byte(markdown + "\x00" + fallbackTitle))
		key = hex.EncodeToString(sum[:])
		if cached, ok := s.demoEvidence.Load(key); ok {
			if card, ok := cached.(services.EvidenceCard); ok {
				return card
			}
		}
	}
	card := services.ExtractEvidenceWithLLM(ctx, s.llm, markdown, fallbackTitle)
	if cacheable && card.ExtractionSource == "llm" {
		s.demoEvidence.Store(key, card)
	}
	return card
}

// GetMaterial 处理 GET /api/materials/:id。
func (s *Server) GetMaterial(c *gin.Context) {
	m, err := s.store.GetMaterial(c.Param("id"))
	if err != nil {
		fail(c, 404, "NOT_FOUND", "材料不存在或已被删除。", "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "material": materialDTO(m)})
}

// CreateSessionFromMaterial 处理 POST /api/materials/:id/sessions：
// 学生确认解析结果后进入对话，创建一条关联材料的学习会话。
func (s *Server) CreateSessionFromMaterial(c *gin.Context) {
	m, err := s.store.GetMaterial(c.Param("id"))
	if err != nil {
		fail(c, 404, "NOT_FOUND", "材料不存在或已被删除。", "")
		return
	}
	if m.Status != models.MaterialParsed {
		fail(c, 400, "MATERIAL_NOT_READY", "材料还没有解析完成，暂时不能进入对话。", m.Error)
		return
	}
	sess, err := s.newSessionFromMaterial(m)
	if err != nil {
		if isValidationError(err) {
			failValidation(c, err)
			return
		}
		fail(c, 500, "INTERNAL", "创建学习会话失败："+err.Error(), "")
		return
	}
	c.JSON(200, gin.H{"ok": true, "session": s.sessionDTO(sess)})
}

func (s *Server) newSessionFromMaterial(m *models.Material) (*models.Session, error) {
	var sub models.Submission
	if strings.TrimSpace(m.SubmissionJSON) != "" {
		if err := json.Unmarshal([]byte(m.SubmissionJSON), &sub); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(sub.ExperimentTitle) == "" {
		sub.ExperimentTitle = firstNonEmptyString(m.Title, "报告材料")
	}
	var ev services.EvidenceCard
	haveEv := false
	if strings.TrimSpace(m.EvidenceJSON) != "" {
		if err := json.Unmarshal([]byte(m.EvidenceJSON), &ev); err == nil {
			haveEv = true
		}
	}
	_, labels, metrics, err := analyzeMatrix(sub)
	if err != nil {
		// 解析出的矩阵不合法时不阻断会话，保留文本结果即可。
		sub.ConfusionMatrix = nil
		metrics = nil
	}
	override := ""
	if haveEv && ev.Profile != "" {
		override = ev.Profile
	}
	input := services.DiagnoseInput{
		ExperimentTitle:    sub.ExperimentTitle,
		ExperimentGoal:     sub.ExperimentGoal,
		ModelName:          sub.ModelName,
		Explanation:        sub.StudentInitialExplanation,
		Question:           sub.Question,
		DatasetDescription: sub.DatasetDescription,
		MetricsText:        sub.MetricsText,
		ExecutionLog:       sub.ExecutionLog,
		CodeSnippet:        sub.CodeSnippet,
		HaveMatrix:         metrics != nil,
		Labels:             labels,
		Metrics:            metrics,
		HaveMaterial:       true,
		TaskTypeOverride:   override,
	}
	if haveEv {
		input.Evidence = &ev
	}
	diag := services.Diagnose(input)
	now := time.Now().UTC()
	mode := ModeRule
	if m.IsDemo {
		mode = ModeDemo
	}
	sess := &models.Session{
		ID:                        uuid.NewString(),
		CreatedAt:                 now,
		UpdatedAt:                 now,
		Status:                    models.StatusDiagnosed,
		Mode:                      mode,
		LLMUsed:                   false,
		IsDemo:                    m.IsDemo,
		MaterialID:                m.ID,
		ExperimentTitle:           sub.ExperimentTitle,
		ExperimentGoal:            sub.ExperimentGoal,
		DatasetDescription:        sub.DatasetDescription,
		ModelName:                 sub.ModelName,
		CodeSnippet:               sub.CodeSnippet,
		ExecutionLog:              sub.ExecutionLog,
		ClassLabelsJSON:           encodeJSON(labels),
		MetricsText:               sub.MetricsText,
		StudentInitialExplanation: sub.StudentInitialExplanation,
		StudentQuestion:           sub.Question,
		DiagnosisJSON:             encodeJSON(diag),
		MainIssue:                 truncateForColumn(diag.MainIssue, 240),
		CategoriesCSV:             services.CategoriesCSV(diag.Categories),
		PrimaryArchetype:          diag.PrimaryArchetype,
		TeacherIntervention:       diag.TeacherIntervention,
		TransferScore:             -1,
	}
	if metrics != nil {
		sess.MatrixJSON = encodeJSON(metrics.Values)
		sess.MetricsJSON = encodeJSON(metrics)
	}
	sess.HintStateJSON = encodeJSON(models.HintState{NextLevel: 1, MaxLevel: 3, UsedLevels: []int{}})
	sess.HintsJSON = encodeJSON([]models.Hint{})
	sess.RevisionsJSON = encodeJSON([]models.Revision{})
	if err := s.store.Create(sess); err != nil {
		return nil, err
	}
	if _, err := s.addChatMessage(sess.ID, models.ChatRoleAssistant, models.ChatKindText,
		"我已读完这份材料，左侧是报告原文和证据卡。先说说你自己对这份报告结果的理解或最困惑的问题；如果只是想问报告里的内容，也可以直接提问。", nil); err != nil {
		return nil, err
	}
	return sess, nil
}

// extractLocalText 在本地解析文本类文件，不依赖外部服务。
func extractLocalText(ext string, raw []byte) (string, error) {
	switch ext {
	case ".ipynb":
		return notebookToMarkdown(raw)
	case ".tex":
		if !utf8.Valid(raw) {
			return "", errors.New("文件不是有效的 UTF-8 文本")
		}
		return latexToMarkdown(string(raw)), nil
	case ".docx":
		return docxToText(raw)
	case ".html", ".htm":
		text := stripHTMLTags(string(raw))
		return text, nil
	default:
		if !utf8.Valid(raw) {
			return "", errors.New("文件不是有效的 UTF-8 文本")
		}
		return string(raw), nil
	}
}

type notebookFile struct {
	Cells []struct {
		CellType string          `json:"cell_type"`
		Source   json.RawMessage `json:"source"`
	} `json:"cells"`
}

func notebookToMarkdown(raw []byte) (string, error) {
	var nb notebookFile
	if err := json.Unmarshal(raw, &nb); err != nil {
		return "", errors.New("不是有效的 .ipynb 文件")
	}
	var b strings.Builder
	for i, cell := range nb.Cells {
		text := cellSourceText(cell.Source)
		if strings.TrimSpace(text) == "" {
			continue
		}
		switch cell.CellType {
		case "markdown":
			b.WriteString("\n")
			b.WriteString(text)
			b.WriteString("\n")
		case "code":
			b.WriteString("\n```python\n")
			b.WriteString(text)
			b.WriteString("\n```\n")
		default:
			b.WriteString("\n")
			b.WriteString(text)
			b.WriteString("\n")
		}
		_ = i
	}
	return b.String(), nil
}

func cellSourceText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	if trimmed[0] == '[' {
		var lines []string
		if err := json.Unmarshal(trimmed, &lines); err == nil {
			return strings.Join(lines, "")
		}
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	return ""
}

// docxToText 直接读取 docx 里的 word/document.xml，保留段落换行。
func docxToText(raw []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", errors.New("不是有效的 .docx 文件")
	}
	var doc *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			doc = f
			break
		}
	}
	if doc == nil {
		return "", errors.New("docx 中没有找到正文文档")
	}
	rc, err := doc.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(io.LimitReader(rc, 16<<20))
	var b strings.Builder
	inText := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				inText++
			}
		case xml.EndElement:
			if t.Name.Local == "t" && inText > 0 {
				inText--
			}
			if t.Name.Local == "p" {
				b.WriteString("\n")
			}
		case xml.CharData:
			if inText > 0 {
				b.Write([]byte(t))
			}
		}
	}
	return b.String(), nil
}

func stripHTMLTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func sanitizeMaterialFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == string(filepath.Separator) {
		return "upload.bin"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", "\x00", "")
	return replacer.Replace(name)
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func errString(err error) string {
	if err == nil {
		return "文件内容为空或格式不支持"
	}
	return err.Error()
}
