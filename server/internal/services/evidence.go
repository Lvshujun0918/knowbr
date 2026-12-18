package services

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"knowbr/server/internal/content"
	"knowbr/server/internal/models"
)

// EvidenceItem 是证据卡里的一条结果或指标，带来源章节与可回链的原文摘录。
type EvidenceItem struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Source  string `json:"source,omitempty"`
	Quote   string `json:"quote,omitempty"`
	Section string `json:"section,omitempty"`
}

// EvidenceTypeRef 是证据类型标签：分类指标、训练过程、问答样例、系统设计等。
type EvidenceTypeRef struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// EvidenceAnchor 记录一个字段在报告中的章节与原文摘录，供回链核对。
type EvidenceAnchor struct {
	Section string `json:"section,omitempty"`
	Quote   string `json:"quote,omitempty"`
}

// EvidenceClaim 是报告自身的核心声明与原文锚点。
type EvidenceClaim struct {
	Text    string `json:"text"`
	Quote   string `json:"quote,omitempty"`
	Section string `json:"section,omitempty"`
}

// EvidenceCard 是从报告里抽取的通用证据卡。
// 它不假设项目属于哪一类任务：通用字段（目标、核心声明、方法、数据、结果、局限）
// 对所有项目都有；分类指标、混淆矩阵等专项内容只在报告里确实出现时填入。
type EvidenceCard struct {
	Title         string            `json:"title"`
	Profile       string            `json:"profile"`
	ProfileLabel  string            `json:"profileLabel"`
	ProfileSource string            `json:"profileSource"`
	Goal          string            `json:"goal"`
	CoreClaim     string            `json:"coreClaim"`
	Method        string            `json:"method"`
	Data          string            `json:"data"`
	KeyResults    []EvidenceItem    `json:"keyResults"`
	Limitations   []string          `json:"limitations"`
	OpenQuestions []string          `json:"openQuestions"`
	Outline       []string          `json:"outline"`
	EvidenceTypes []EvidenceTypeRef `json:"evidenceTypes"`
	Missing       []string          `json:"missing"`
	NumericFacts  []string          `json:"numericFacts"`
	Metrics       *MatrixMetrics    `json:"metrics,omitempty"`
	ClassLabels   []string          `json:"classLabels,omitempty"`
	MatrixValues  [][]float64       `json:"matrixValues,omitempty"`
	// 以下字段记录大模型抽取的附加证据与可追溯信息；规则版本保持为空（omitempty）。
	Claims           []EvidenceClaim           `json:"claims,omitempty"`
	Artifacts        []string                  `json:"artifacts,omitempty"`
	FieldAnchors     map[string]EvidenceAnchor `json:"fieldAnchors,omitempty"`
	ExtractionSource string                    `json:"extractionSource,omitempty"`
	ExtractionModel  string                    `json:"extractionModel,omitempty"`
	ExtractionPrompt string                    `json:"extractionPrompt,omitempty"`
	ExtractionNote   string                    `json:"extractionNote,omitempty"`
	Warnings         []string                  `json:"warnings,omitempty"`
	ReportChars      int                       `json:"reportChars"`
	SourceName       string                    `json:"sourceName,omitempty"`
	ParseSource      string                    `json:"parseSource,omitempty"`
	GeneratedAt      string                    `json:"generatedAt"`

	// extractionProfile 是合并阶段暂存模型选择的画像，不对外序列化。
	extractionProfile string
}

type mdSection struct {
	Level   int
	Heading string
	Body    string
}

type mdTable struct {
	Header  []string
	Rows    [][]string
	Context string
}

type mdLine struct {
	Text    string
	Heading string
}

var (
	mdATXHeading   = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
	mdCNHeading    = regexp.MustCompile(`^([一二三四五六七八九十]+)[、.．]\s*(.{1,60})$`)
	mdCodeFence    = regexp.MustCompile("^\\s*```")
	mdTableSepCell = regexp.MustCompile(`^:?-{2,}:?$`)
	mdImage        = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink         = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdCodeBlock    = regexp.MustCompile("(?s)```[^\\n]*\\n(.*?)```")
	mdListMarker   = regexp.MustCompile(`^(?:[-*+]\s+|\d+[.、)]\s*)`)
	mdFrontTitle   = regexp.MustCompile(`(?m)^title:\s*["']?([^"'\n]+)["']?\s*$`)
	modelNameRegex = regexp.MustCompile(`(?i)\b(ResNet-?\d+|MobileNetV\d(?:-Small)?|CloudCNN|SimpleCNN|(?:[A-Za-z0-9]+)?CNN|MLP|LSTM|GRU|Transformer|BERT|LLaMA[\w-]*|Qwen[\w-]*|KNN|SVM|XGBoost|Random\s*Forest)\b`)
	// 数字匹配把千分位写法（2,100 / 2，100）视为一个整体，避免和纯数字写法（2100）核对时误判。
	numberInText = regexp.MustCompile(`\d{1,3}(?:[,，]\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?`)
)

var evidenceTypeDefs = []struct {
	Code  string
	Label string
	Words []string
}{
	{"classification_metrics", "分类指标", []string{"混淆矩阵", "准确率", "accuracy", "精确率", "precision", "召回率", "recall", "f1", "宏平均"}},
	{"training_dynamics", "训练过程", []string{"loss", "损失", "梯度", "grad_norm", "学习率", "epoch", "收敛", "梯度裁剪", "梯度爆炸"}},
	{"model_comparison", "模型对比", []string{"对比", "比较", "模型架构", "参数量", "baseline", "基线", "resnet", "mobilenet", "模型性能"}},
	{"numerical_verification", "数值验证", []string{"梯度检查", "数值梯度", "相对误差", "单元测试", "numerical gradient"}},
	{"ablation", "消融实验", []string{"消融", "ablation"}},
	{"qualitative_cases", "问答/案例样例", []string{"问答", "样例", "示例", "案例分析", "生成文本", "温度采样", "对话示例", "输出对比"}},
	{"corpus_retrieval", "语料与检索", []string{"语料", "检索", "向量", "chromadb", "embedding", "分块", "rag", "知识库"}},
	{"llm_adaptation", "大模型适配/微调", []string{"微调", "lora", "llama-factory", "指令数据", "llm", "大语言模型", "大模型"}},
	{"system_design", "系统与流程设计", []string{"系统架构", "系统流程", "模块", "应用框架", "技术方案", "整体流程", "pipeline"}},
	{"code_implementation", "代码实现", []string{"从零", "numpy", "autograd", "手写", "实现", "源代码", "代码清单"}},
	{"data_analysis", "数据与可视化", []string{"数据集", "特征工程", "可视化", "分布", "相关性", "用户研究", "问卷"}},
	{"generic", "通用文档证据", nil},
}

var resultKeywords = []string{
	"准确率", "accuracy", "精确率", "precision", "召回率", "recall", "f1", "宏平均",
	"mae", "mse", "rmse", "r²", "r2", "loss", "损失", "误差", "收敛", "梯度范数",
	"梯度检查", "相对误差", "参数量", "耗时", "延迟", "准确", "%", "得分", "成功率",
	"通过率", "命中率", "bleu", "rouge", "perplexity", "准确度",
}

var tableResultHints = []string{"结果", "评估", "指标", "性能", "实验", "对比", "消融", "训练", "测试", "验证", "数据集", "样例", "样例结果"}
var limitKeywords = []string{"局限", "边界", "不足", "限制", "仅适用", "不能", "无法", "存在误判", "风险", "缺点", "取决于"}
var openKeywords = []string{"未来工作", "展望", "下一步", "待解决", "未解决", "后续", "可以进一步", "需要进一步"}

var (
	htmlTableRe = regexp.MustCompile(`(?is)<table[^>]*>(.*?)</table>`)
	htmlRowRe   = regexp.MustCompile(`(?is)<tr[^>]*>(.*?)</tr>`)
	htmlCellRe  = regexp.MustCompile(`(?is)<t[dh][^>]*>(.*?)</t[dh]>`)
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]+>`)
)

// NormalizeReportMarkdown 把 MinerU 等解析器输出的 HTML 表格转成 Markdown 表格，
// 让证据卡抽取、报告预览和后续表格解析共用同一种结构；不修改其他正文。
func NormalizeReportMarkdown(md string) string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	md = strings.ReplaceAll(md, "\r", "\n")
	return htmlTableRe.ReplaceAllStringFunc(md, func(block string) string {
		rowMatches := htmlRowRe.FindAllStringSubmatch(block, -1)
		if len(rowMatches) == 0 {
			return strings.TrimSpace(htmlTagRe.ReplaceAllString(html.UnescapeString(block), " "))
		}
		rows := make([][]string, 0, len(rowMatches))
		width := 0
		for _, rm := range rowMatches {
			cellMatches := htmlCellRe.FindAllStringSubmatch(rm[1], -1)
			if len(cellMatches) == 0 {
				continue
			}
			row := make([]string, 0, len(cellMatches))
			for _, cm := range cellMatches {
				cell := html.UnescapeString(cm[1])
				cell = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(cell, " ")
				cell = htmlTagRe.ReplaceAllString(cell, " ")
				cell = strings.Join(strings.Fields(cell), " ")
				cell = strings.ReplaceAll(cell, "|", "/")
				row = append(row, cell)
			}
			if len(row) > width {
				width = len(row)
			}
			rows = append(rows, row)
		}
		if len(rows) == 0 || width == 0 {
			return strings.TrimSpace(htmlTagRe.ReplaceAllString(html.UnescapeString(block), " "))
		}
		for i := range rows {
			for len(rows[i]) < width {
				rows[i] = append(rows[i], "")
			}
		}
		lines := make([]string, 0, len(rows)+1)
		lines = append(lines, "| "+strings.Join(rows[0], " | ")+" |")
		seps := make([]string, width)
		for i := range seps {
			seps[i] = "---"
		}
		lines = append(lines, "| "+strings.Join(seps, " | ")+" |")
		for _, row := range rows[1:] {
			lines = append(lines, "| "+strings.Join(row, " | ")+" |")
		}
		return "\n\n" + strings.Join(lines, "\n") + "\n\n"
	})
}

// ExtractEvidence 从解析后的 Markdown 报告里抽取通用证据卡。
// 规则完全确定性，不依赖大模型；缺少的字段留空并写入 Missing，由学生在确认卡里检查。
func ExtractEvidence(markdown, fallbackTitle string) EvidenceCard {
	md := NormalizeReportMarkdown(markdown)
	md = strings.TrimSpace(md)

	frontTitle := ""
	if strings.HasPrefix(md, "---") {
		if end := strings.Index(md[3:], "\n---"); end >= 0 {
			block := md[3 : 3+end]
			if m := mdFrontTitle.FindStringSubmatch(block); len(m) == 2 {
				frontTitle = strings.TrimSpace(m[1])
			}
		}
	}

	sections := parseMarkdownSections(md)
	outline := make([]string, 0, len(sections))
	for _, s := range sections {
		if s.Heading != "" {
			outline = append(outline, s.Heading)
		}
	}
	title := pickEvidenceTitle(frontTitle, sections, fallbackTitle)
	card := EvidenceCard{
		Title:         title,
		SourceName:    fallbackTitle,
		KeyResults:    []EvidenceItem{},
		Limitations:   []string{},
		OpenQuestions: []string{},
		Outline:       outline,
		EvidenceTypes: []EvidenceTypeRef{},
		Missing:       []string{},
		NumericFacts:  []string{},
		ReportChars:   len([]rune(md)),
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if card.SourceName == "" {
		card.SourceName = title
	}

	if s, ok := pickSection(sections, []string{"核心声明", "核心结论", "主要结论", "摘要", "abstract", "结论", "总结"}); ok {
		card.CoreClaim = condenseText(s.Body, 420)
	}
	if s, ok := pickSection(sections, []string{"实验目的", "实验目标", "研究目的", "研究目标", "目标", "目的"}); ok {
		card.Goal = condenseText(s.Body, 320)
	}
	if card.Goal == "" && card.CoreClaim != "" {
		card.Goal = condenseText(card.CoreClaim, 200)
	}
	if s, ok := pickSection(sections, []string{"方法", "原理", "系统", "实现", "设计", "流程", "实验设置", "技术方案", "方案"}); ok {
		card.Method = condenseText(s.Body, 360)
	}
	if s, ok := pickSection(sections, []string{"数据", "材料", "语料", "数据集", "样本", "研究对象", "对象"}); ok {
		card.Data = condenseText(s.Body, 300)
	}

	// 表格：混淆矩阵与结果表
	tables := parseMarkdownTables(md)
	for _, tb := range tables {
		if vals, labels, ok := tryConfusionMatrix(tb); ok {
			if metrics, err := ComputeMetrics(vals, labels); err == nil {
				card.Metrics = metrics
				card.MatrixValues = vals
				card.ClassLabels = metrics.Labels
				card.KeyResults = append(card.KeyResults,
					EvidenceItem{Label: "总样本", Value: trimNum(metrics.Total), Source: tb.Context},
					EvidenceItem{Label: "整体准确率", Value: fmt.Sprintf("%.3f（%.1f%%）", metrics.Accuracy, metrics.Accuracy*100), Source: tb.Context},
					EvidenceItem{Label: "宏平均 F1", Value: fmt.Sprintf("%.3f", metrics.MacroF1), Source: tb.Context},
				)
				break
			}
		}
	}
	if card.Metrics != nil {
		for _, c := range card.Metrics.Classes {
			if len(card.KeyResults) >= 9 {
				break
			}
			card.KeyResults = append(card.KeyResults, EvidenceItem{
				Label:  c.Label + " 召回率 / 精确率 / F1",
				Value:  fmt.Sprintf("%.3f / %.3f / %.3f", c.Recall, c.Precision, c.F1),
				Source: "混淆矩阵计算",
			})
		}
	}

	// 结果表行
	tableItems := 0
	for _, tb := range tables {
		if tryConfusionMatrixOK(tb) {
			continue
		}
		if !tableLooksLikeResult(tb) {
			continue
		}
		for _, row := range tb.Rows {
			if tableItems >= 6 || len(card.KeyResults) >= 12 {
				break
			}
			if !rowHasNumber(row) {
				continue
			}
			label := "结果"
			vals := row
			if len(row) > 1 && !hasNumberInCell(row[0]) && strings.TrimSpace(row[0]) != "" {
				label = strings.TrimSpace(row[0])
				vals = row[1:]
			}
			value := strings.TrimSpace(strings.Join(vals, " / "))
			if value == "" {
				continue
			}
			card.KeyResults = append(card.KeyResults, EvidenceItem{Label: label, Value: value, Source: tb.Context})
			tableItems++
		}
	}

	// 正文中的数值结果行
	for _, ln := range collectResultLines(md) {
		if len(card.KeyResults) >= 12 {
			break
		}
		if containsEvidenceItem(card.KeyResults, ln.Text) {
			continue
		}
		card.KeyResults = append(card.KeyResults, EvidenceItem{
			Label:  "结果描述",
			Value:  truncateText(ln.Text, 220),
			Source: ln.Heading,
		})
	}

	if s, ok := pickSection(sections, []string{"局限", "边界", "不足", "限制", "未来工作", "展望", "讨论"}); ok {
		card.Limitations = extractBullets(condenseText(s.Body, 900), 4)
	}
	if len(card.Limitations) == 0 {
		card.Limitations = scanLinesWithKeywords(md, limitKeywords, 3)
	}
	if s, ok := pickSection(sections, []string{"未来工作", "展望", "待解决", "未解决", "下一步"}); ok {
		card.OpenQuestions = extractBullets(condenseText(s.Body, 700), 4)
	}
	if len(card.OpenQuestions) == 0 {
		card.OpenQuestions = scanLinesWithKeywords(md, openKeywords, 3)
	}

	// 证据类型标签
	low := strings.ToLower(md)
	for _, def := range evidenceTypeDefs {
		if def.Words == nil {
			continue
		}
		for _, w := range def.Words {
			if strings.Contains(low, strings.ToLower(w)) {
				card.EvidenceTypes = append(card.EvidenceTypes, EvidenceTypeRef{Code: def.Code, Label: def.Label})
				break
			}
		}
	}
	if len(card.EvidenceTypes) == 0 {
		card.EvidenceTypes = append(card.EvidenceTypes, EvidenceTypeRef{Code: "generic", Label: "通用文档证据"})
	}

	// 数值事实：既有结果条目的值，也有含数字的关键行，用于后续对话核对数字出处。
	seenFact := map[string]bool{}
	addFact := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(card.NumericFacts) >= 30 {
			return
		}
		if !numberInText.MatchString(s) {
			return
		}
		s = truncateText(s, 240)
		if seenFact[s] {
			return
		}
		seenFact[s] = true
		card.NumericFacts = append(card.NumericFacts, s)
	}
	for _, kr := range card.KeyResults {
		addFact(kr.Label + "：" + kr.Value)
	}
	for _, ln := range collectResultLines(md) {
		addFact(ln.Text)
	}

	// 任务画像自动识别：用通用证据构造诊断输入，复用既有任务类型信号；
	// 信号不足时落到「通用项目」，不强行归类为分类指标实验。
	modelNames := detectModelNames(md)
	codeBlock := firstCodeBlock(md)
	diagIn := DiagnoseInput{
		ExperimentTitle:    card.Title,
		ExperimentGoal:     card.Goal,
		DatasetDescription: card.Data,
		ModelName:          strings.Join(modelNames, " "),
		CodeSnippet:        condenseText(codeBlock, 1200),
		ExecutionLog:       strings.Join(card.NumericFacts, "\n"),
		MetricsText:        evidenceMetricsText(card),
		HaveMatrix:         card.Metrics != nil,
		Metrics:            card.Metrics,
	}
	profile := DetectTaskType(diagIn)
	if shouldUseGenericProfile(md, card) {
		profile = content.TaskGeneric
	}
	if profile == "" {
		profile = content.TaskGeneric
	}
	card.Profile = profile
	card.ProfileSource = "auto"
	if profile == content.TaskGeneric {
		card.ProfileLabel = "通用项目"
	} else {
		card.ProfileLabel = content.TaskTypeLabel(profile)
	}

	// 通用完整度：不套用分类指标要求，只列通用缺项。
	if card.Goal == "" && len(card.KeyResults) == 0 && card.CoreClaim == "" {
		card.Missing = append(card.Missing, "报告中的实验目标、核心结论或结果证据")
	} else {
		if card.Goal == "" && card.CoreClaim == "" {
			card.Missing = append(card.Missing, "实验目标或研究问题")
		}
		if card.CoreClaim == "" && len(card.KeyResults) == 0 {
			card.Missing = append(card.Missing, "报告中的明确结论或结果证据")
		}
	}
	if card.ReportChars < 80 {
		card.Missing = append(card.Missing, "报告正文过短，能抽取的证据有限")
	}
	return card
}

// shouldUseGenericProfile 处理既有任务画像未覆盖、但会被关键词误吸的场景：
// RAG / Agent / 大模型微调报告里常出现“预处理、语料、检索”等词，容易被归到数据预处理或序列建模。
// 如果同时没有混淆矩阵、也没有 loss/梯度等训练过程证据，就按通用项目处理，避免套错规则。
func shouldUseGenericProfile(md string, card EvidenceCard) bool {
	low := strings.ToLower(md)
	llmApp := false
	for _, w := range []string{"rag", "检索增强", "agentic", "工具调用", "向量数据库", "chromadb", "lora", "llama-factory", "大模型微调", "大语言模型微调", "llm 微调"} {
		if strings.Contains(low, w) {
			llmApp = true
			break
		}
	}
	if !llmApp || card.Metrics != nil {
		return false
	}
	for _, w := range []string{"loss", "梯度范数", "grad_norm", "训练损失", "epoch", "学习率"} {
		if strings.Contains(low, w) {
			return false
		}
	}
	return true
}

// EvidenceToSubmission 把证据卡映射为既有诊断管线的提交结构。
// 学生解释留给对话首条回复填写，这里不替学生下结论。
func EvidenceToSubmission(card EvidenceCard, markdown string) models.Submission {
	sub := models.Submission{
		ExperimentTitle:           card.Title,
		ExperimentGoal:            card.Goal,
		DatasetDescription:        card.Data,
		ModelName:                 strings.Join(detectModelNames(markdown), "、"),
		CodeSnippet:               condenseText(firstCodeBlock(markdown), 1500),
		ExecutionLog:              truncateText(strings.Join(card.NumericFacts, "\n"), 4000),
		MetricsText:               evidenceMetricsText(card),
		StudentInitialExplanation: "",
	}
	if card.Metrics != nil && len(card.MatrixValues) > 0 {
		sub.ConfusionMatrix = card.MatrixValues
		sub.ClassLabels = card.ClassLabels
	}
	if sub.ExperimentTitle == "" {
		sub.ExperimentTitle = "报告材料"
	}
	return sub
}

// EvidenceSummaryLines 生成可写入诊断证据的简短条目。
func EvidenceSummaryLines(card EvidenceCard) []string {
	out := make([]string, 0, 8)
	if card.CoreClaim != "" {
		out = append(out, "报告核心声明："+truncateText(card.CoreClaim, 160))
	}
	count := 0
	for _, kr := range card.KeyResults {
		if count >= 4 {
			break
		}
		line := kr.Label + "：" + kr.Value
		if kr.Source != "" {
			line += "（来源：" + kr.Source + "）"
		}
		out = append(out, "报告结果："+truncateText(line, 200))
		count++
	}
	if card.Metrics != nil {
		for i, f := range MatrixFacts(card.Metrics) {
			if i >= 3 {
				break
			}
			out = append(out, f)
		}
	}
	if len(card.Limitations) > 0 {
		out = append(out, "报告已写明的局限："+truncateText(card.Limitations[0], 140))
	}
	return out
}

func evidenceMetricsText(card EvidenceCard) string {
	parts := make([]string, 0, len(card.KeyResults)+1)
	if card.CoreClaim != "" {
		parts = append(parts, card.CoreClaim)
	}
	for _, kr := range card.KeyResults {
		parts = append(parts, kr.Label+"："+kr.Value)
	}
	return truncateText(strings.Join(parts, "；"), 2000)
}

func parseMarkdownSections(md string) []mdSection {
	lines := strings.Split(md, "\n")
	var sections []mdSection
	current := mdSection{Level: 0, Heading: ""}
	inFence := false
	flush := func() {
		if current.Heading != "" || strings.TrimSpace(current.Body) != "" {
			current.Body = strings.TrimSpace(current.Body)
			sections = append(sections, current)
		}
	}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if mdCodeFence.MatchString(line) {
			inFence = !inFence
			current.Body += raw + "\n"
			continue
		}
		if !inFence {
			if m := mdATXHeading.FindStringSubmatch(line); len(m) == 3 {
				flush()
				current = mdSection{Level: len(m[1]), Heading: strings.TrimSpace(m[2])}
				continue
			}
			if m := mdCNHeading.FindStringSubmatch(line); len(m) == 3 {
				flush()
				current = mdSection{Level: 2, Heading: strings.TrimSpace(m[1]) + "、" + strings.TrimSpace(m[2])}
				continue
			}
		}
		current.Body += raw + "\n"
	}
	flush()
	return sections
}

func pickEvidenceTitle(frontTitle string, sections []mdSection, fallback string) string {
	genericWords := []string{"实验目的", "实验原理", "方法", "摘要", "背景", "结果", "结论", "目录", "引言", "附录", "参考文献"}
	if frontTitle != "" {
		return frontTitle
	}
	for _, s := range sections {
		if s.Level == 1 && s.Heading != "" {
			if isGenericHeading(s.Heading, genericWords) {
				continue
			}
			return truncateText(s.Heading, 120)
		}
	}
	for _, s := range sections {
		if s.Heading != "" && !isGenericHeading(s.Heading, genericWords) {
			return truncateText(s.Heading, 120)
		}
	}
	fallback = strings.TrimSpace(fallback)
	if fallback == "" {
		return "报告材料"
	}
	// 去掉扩展名与常见的副本后缀
	if i := strings.LastIndex(fallback, "."); i > 0 {
		fallback = fallback[:i]
	}
	fallback = strings.TrimSuffix(fallback, "(1)")
	return fallback
}

func isGenericHeading(h string, words []string) bool {
	for _, w := range words {
		if strings.Contains(h, w) && len([]rune(h)) <= 12 {
			return true
		}
	}
	return false
}

func pickSection(sections []mdSection, words []string) (mdSection, bool) {
	for _, w := range words {
		lw := strings.ToLower(w)
		for _, s := range sections {
			if s.Heading == "" {
				continue
			}
			if strings.Contains(strings.ToLower(s.Heading), lw) {
				return s, true
			}
		}
	}
	return mdSection{}, false
}

func stripListMarker(line string) string {
	line = strings.TrimSpace(line)
	return strings.TrimSpace(mdListMarker.ReplaceAllString(line, ""))
}

func condenseText(s string, maxRunes int) string {
	s = mdImage.ReplaceAllString(s, "")
	s = mdLink.ReplaceAllString(s, "$1")
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || mdCodeFence.MatchString(line) {
			continue
		}
		line = stripListMarker(line)
		if line == "" {
			continue
		}
		cleaned = append(cleaned, line)
	}
	return truncateText(strings.Join(cleaned, "\n"), maxRunes)
}

func truncateText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return string(r[:maxRunes])
	}
	cut := trimDanglingMath(strings.TrimSpace(string(r[:maxRunes-1])))
	return cut + "…"
}

// trimDanglingMath 去掉截断点处未闭合的公式，避免界面上残留半截 $...$ 或 \(...\)。
func trimDanglingMath(s string) string {
	dollars := 0
	lastDollar := -1
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || (i > 0 && s[i-1] == '\\') {
			continue
		}
		if i+1 < len(s) && s[i+1] == '$' {
			i++
			continue
		}
		dollars++
		lastDollar = i
	}
	if dollars%2 == 1 && lastDollar > 0 {
		s = strings.TrimSpace(s[:lastDollar])
	}
	if idx := strings.LastIndex(s, `\[`); idx >= 0 && !strings.Contains(s[idx:], `\]`) {
		s = strings.TrimSpace(s[:idx])
	}
	if idx := strings.LastIndex(s, `\(`); idx >= 0 && !strings.Contains(s[idx:], `\)`) {
		s = strings.TrimSpace(s[:idx])
	}
	return strings.TrimRight(s, "，。；、：: ,;")
}

func parseMarkdownTables(md string) []mdTable {
	lines := strings.Split(md, "\n")
	var tables []mdTable
	inFence := false
	lastHeading := ""
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if mdCodeFence.MatchString(line) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := mdATXHeading.FindStringSubmatch(line); len(m) == 3 {
			lastHeading = strings.TrimSpace(m[2])
			continue
		}
		if !strings.Contains(line, "|") {
			continue
		}
		// 收集连续的表格行
		start := i
		var block []string
		for i < len(lines) && strings.Contains(strings.TrimSpace(lines[i]), "|") && !mdCodeFence.MatchString(strings.TrimSpace(lines[i])) {
			block = append(block, strings.TrimSpace(lines[i]))
			i++
		}
		i--
		if len(block) < 2 {
			continue
		}
		sepIdx := -1
		for idx := 0; idx < len(block) && idx < 3; idx++ {
			cells := splitTableRow(block[idx])
			if len(cells) == 0 {
				continue
			}
			ok := true
			for _, c := range cells {
				if !mdTableSepCell.MatchString(c) && c != "" {
					ok = false
					break
				}
			}
			if ok {
				sepIdx = idx
				break
			}
		}
		if sepIdx < 1 {
			continue
		}
		header := splitTableRow(block[sepIdx-1])
		rows := make([][]string, 0, len(block)-sepIdx-1)
		for _, b := range block[sepIdx+1:] {
			cells := splitTableRow(b)
			if len(cells) == 0 {
				continue
			}
			rows = append(rows, cells)
		}
		if len(rows) == 0 {
			continue
		}
		ctx := lastHeading
		if ctx == "" && start > 0 {
			ctx = strings.TrimSpace(lines[start-1])
		}
		tables = append(tables, mdTable{Header: header, Rows: rows, Context: ctx})
	}
	return tables
}

func splitTableRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	if line == "" {
		return nil
	}
	parts := strings.Split(line, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

func numericCell(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "，", "")
	if s == "" || strings.ContainsAny(s, "%％") {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

func hasNumberInCell(s string) bool {
	_, ok := numericCell(s)
	return ok
}

func rowHasNumber(row []string) bool {
	for _, c := range row {
		if numberInText.MatchString(c) {
			return true
		}
	}
	return false
}

func tryConfusionMatrixOK(tb mdTable) bool {
	_, _, ok := tryConfusionMatrix(tb)
	return ok
}

// tryConfusionMatrix 识别「列头为预测类别、首列为真实类别」的方阵表格。
// 需要上下文出现「混淆/confusion」，避免把普通结果表误当矩阵。
func tryConfusionMatrix(tb mdTable) ([][]float64, []string, bool) {
	lowCtx := strings.ToLower(tb.Context + " " + strings.Join(tb.Header, " "))
	if !strings.Contains(lowCtx, "混淆") && !strings.Contains(lowCtx, "confusion") {
		return nil, nil, false
	}
	if len(tb.Header) < 3 || len(tb.Rows) < 2 {
		return nil, nil, false
	}
	// 形式一：| 真实\预测 | A | B | C |
	n := len(tb.Header) - 1
	if n >= 2 && len(tb.Rows) >= n {
		values := make([][]float64, 0, n)
		labels := make([]string, 0, n)
		for _, h := range tb.Header[1 : n+1] {
			labels = append(labels, strings.TrimSpace(h))
		}
		ok := true
		for r := 0; r < n; r++ {
			row := tb.Rows[r]
			if len(row) < n+1 {
				ok = false
				break
			}
			vals := make([]float64, 0, n)
			for c := 0; c < n; c++ {
				v, num := numericCell(row[c+1])
				if !num {
					ok = false
					break
				}
				vals = append(vals, v)
			}
			if !ok {
				break
			}
			values = append(values, vals)
		}
		if ok {
			return values, labels, true
		}
	}
	// 形式二：|  | 0 | 1 | 0 |（首列是行标签，表头数值）且下方全数值方阵
	if len(tb.Header) == n+1 && n >= 2 && len(tb.Rows) >= n {
		values := make([][]float64, 0, n)
		ok := true
		for r := 0; r < n; r++ {
			row := tb.Rows[r]
			if len(row) < n {
				ok = false
				break
			}
			vals := make([]float64, 0, n)
			for c := 0; c < n; c++ {
				v, num := numericCell(row[c])
				if !num {
					ok = false
					break
				}
				vals = append(vals, v)
			}
			if !ok {
				break
			}
			values = append(values, vals)
		}
		if ok {
			return values, nil, true
		}
	}
	return nil, nil, false
}

func tableLooksLikeResult(tb mdTable) bool {
	text := strings.ToLower(tb.Context + " " + strings.Join(tb.Header, " "))
	for _, h := range tableResultHints {
		if strings.Contains(text, strings.ToLower(h)) {
			return true
		}
	}
	// 表头本身包含指标名称也算结果表
	for _, c := range tb.Header {
		lc := strings.ToLower(c)
		for _, kw := range []string{"准确率", "accuracy", "f1", "召回", "精确", "loss", "mae", "rmse", "得分", "结果", "指标"} {
			if strings.Contains(lc, kw) {
				return true
			}
		}
	}
	return false
}

func collectResultLines(md string) []mdLine {
	lines := strings.Split(md, "\n")
	var out []mdLine
	heading := ""
	inFence := false
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if mdCodeFence.MatchString(trimmed) {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := mdATXHeading.FindStringSubmatch(trimmed); len(m) == 3 {
			heading = strings.TrimSpace(m[2])
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "$$") || strings.HasPrefix(trimmed, "\\") {
			continue
		}
		if !numberInText.MatchString(trimmed) {
			continue
		}
		low := strings.ToLower(trimmed)
		matched := false
		for _, kw := range resultKeywords {
			if strings.Contains(low, strings.ToLower(kw)) {
				matched = true
				break
			}
		}
		if !matched && (strings.Contains(trimmed, "达到") || strings.Contains(trimmed, "取得") || strings.Contains(trimmed, "结果显示") || strings.Contains(trimmed, "表明")) {
			matched = true
		}
		if !matched {
			continue
		}
		text := stripListMarker(trimmed)
		text = mdLink.ReplaceAllString(text, "$1")
		if len([]rune(text)) < 4 {
			continue
		}
		out = append(out, mdLine{Text: text, Heading: heading})
		if len(out) >= 30 {
			break
		}
	}
	return out
}

func containsEvidenceItem(items []EvidenceItem, text string) bool {
	low := strings.ToLower(text)
	for _, it := range items {
		if strings.Contains(low, strings.ToLower(truncateText(it.Value, 30))) {
			return true
		}
	}
	return false
}

func extractBullets(text string, max int) []string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, max)
	for _, line := range lines {
		line = stripListMarker(line)
		if len([]rune(line)) < 4 {
			continue
		}
		out = append(out, truncateText(line, 180))
		if len(out) >= max {
			break
		}
	}
	return out
}

func scanLinesWithKeywords(md string, keywords []string, max int) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(md, "\n") {
		line := strings.TrimSpace(raw)
		if len([]rune(line)) < 6 || strings.HasPrefix(line, "|") {
			continue
		}
		line = stripListMarker(line)
		low := strings.ToLower(line)
		for _, kw := range keywords {
			if strings.Contains(low, strings.ToLower(kw)) {
				if !seen[line] {
					seen[line] = true
					out = append(out, truncateText(line, 180))
				}
				break
			}
		}
		if len(out) >= max {
			break
		}
	}
	return out
}

func detectModelNames(md string) []string {
	matches := modelNameRegex.FindAllString(md, -1)
	seen := map[string]bool{}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		key := strings.ToLower(strings.TrimSpace(m))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, strings.TrimSpace(m))
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func firstCodeBlock(md string) string {
	if m := mdCodeBlock.FindStringSubmatch(md); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// evidenceNumberSet 汇总证据卡里出现过的数字，用于核对学生的表述是否有报告依据。
// 0.95 与 95% 视为同一个数值，避免因为写法不同误判为编造。
func evidenceNumberSet(card *EvidenceCard) map[string]bool {
	set := map[string]bool{}
	if card == nil {
		return set
	}
	addText := func(s string) {
		for _, n := range numberInText.FindAllString(s, -1) {
			addNumberVariants(set, n)
		}
	}
	addText(card.CoreClaim)
	addText(card.Goal)
	addText(card.Method)
	addText(card.Data)
	for _, kr := range card.KeyResults {
		addText(kr.Label)
		addText(kr.Value)
	}
	for _, f := range card.NumericFacts {
		addText(f)
	}
	for _, l := range card.Limitations {
		addText(l)
	}
	return set
}

// numberSeparators 去掉千分位逗号，使 2,100、2，100 与 2100 在数值核对时等价。
var numberSeparators = strings.NewReplacer(",", "", "，", "")

func normalizeNumber(raw string) string {
	return numberSeparators.Replace(raw)
}

func addNumberVariants(set map[string]bool, raw string) {
	norm := normalizeNumber(raw)
	set[raw] = true
	set[norm] = true
	v, err := strconv.ParseFloat(norm, 64)
	if err != nil {
		return
	}
	forms := []string{
		strconv.FormatFloat(v, 'f', -1, 64),
		strconv.FormatFloat(v*100, 'f', -1, 64),
		strconv.FormatFloat(v/100, 'f', -1, 64),
		fmt.Sprintf("%.1f", v),
		fmt.Sprintf("%.2f", v),
		fmt.Sprintf("%.3f", v),
		fmt.Sprintf("%.0f", v*100),
		fmt.Sprintf("%.1f", v*100),
	}
	for _, f := range forms {
		f = strings.TrimRight(strings.TrimRight(f, "0"), ".")
		if f != "" && f != "-" {
			set[f] = true
		}
	}
}

func numberInEvidence(n string, set map[string]bool) bool {
	norm := normalizeNumber(n)
	if set[n] || set[norm] {
		return true
	}
	if v, err := strconv.ParseFloat(norm, 64); err == nil {
		for _, f := range []string{
			strconv.FormatFloat(v, 'f', -1, 64),
			strconv.FormatFloat(v*100, 'f', -1, 64),
			strconv.FormatFloat(v/100, 'f', -1, 64),
		} {
			f = strings.TrimRight(strings.TrimRight(f, "0"), ".")
			if set[f] {
				return true
			}
		}
	}
	return false
}

// analyzeGenericClaims 是通用项目画像下的主张分析：
// 不套用具体任务的规则，只核对学生的表述是否引用了报告结果、数值是否有出处、是否给出理由。
func analyzeGenericClaims(in DiagnoseInput) []Claim {
	text := strings.TrimSpace(in.Explanation)
	if text == "" {
		return []Claim{}
	}
	set := evidenceNumberSet(in.Evidence)
	var claims []Claim
	for _, sentence := range claimSentenceSplitter.Split(text, -1) {
		sentence = strings.TrimSpace(sentence)
		if len([]rune(sentence)) < 2 {
			continue
		}
		nums := numberInText.FindAllString(sentence, -1)
		var missing []string
		for _, n := range nums {
			if len(n) == 1 {
				continue
			}
			if !numberInEvidence(n, set) {
				missing = append(missing, n)
			}
		}
		hasEvidence := len(nums) > 0 && len(missing) == 0
		low := strings.ToLower(sentence)
		if !hasEvidence {
			for _, kw := range []string{"结果", "数据", "表", "图", "报告", "准确率", "误差", "样例", "实验", "对比", "指标"} {
				if strings.Contains(low, kw) {
					hasEvidence = true
					break
				}
			}
		}
		hasReasoning := false
		for _, kw := range []string{"因为", "由于", "所以", "因此", "说明", "表明", "可见", "意味着", "依据", "导致"} {
			if strings.Contains(low, kw) {
				hasReasoning = true
				break
			}
		}
		claim := Claim{
			Quote:            sentence,
			KnowledgePoint:   "结论与报告证据的对应",
			TaskType:         content.TaskGeneric,
			Evidence:         "学生原话：" + sentence,
			EvidenceBoundary: "只核对了这句话与报告解析结果的对应关系，未验证推理本身是否正确，也未把它当作掌握度结论。",
		}
		switch {
		case len(missing) > 0:
			claim.Status = ClaimInsufficient
			claim.Judgment = fmt.Sprintf("这句话里的数值「%s」在报告解析结果中没有找到出处。", missing[0])
			claim.Reason = "报告的通用证据卡与数值事实里都没有出现这个数字；可能是笔误、来自报告之外的记忆，或报告图片中的数字未被解析。系统不会替学生补全。"
			claim.NextQuestion = "请指出这个数字来自报告的哪一页、哪张表或哪张图；如果报告里没有，请改为引用报告中出现过的结果。"
			claim.Signals = []string{"NUMBER_NOT_IN_REPORT"}
		case hasEvidence && hasReasoning:
			claim.Status = ClaimMastered
			claim.Judgment = "这句话把报告中的结果与结论联系起来了。"
			claim.Reason = "表述中引用了报告里的结果/数据，并给出了因果或解释性连接词。"
			claim.NextQuestion = "请再补一句：这个结论在什么条件下可能不成立？报告里有没有写到这一点？"
			claim.Signals = []string{"EVIDENCE_AND_REASONING"}
		case hasEvidence:
			claim.Status = ClaimPartial
			claim.Judgment = "这句话引用了报告中的结果或证据，但还没有说明它为什么能支持结论。"
			claim.Reason = "有证据引用，缺少把证据与结论连起来的理由。"
			claim.NextQuestion = "请说明：这项结果为什么能支持你的结论？如果它变了，结论会怎样改变？"
			claim.Signals = []string{"EVIDENCE_ONLY"}
		default:
			claim.Status = ClaimPartial
			claim.Judgment = "这句话还没有对应到报告里的具体结果或图表。"
			claim.Reason = "表述比较概括，系统在报告解析结果里没有找到与它对应的具体数值或证据引用。"
			claim.NextQuestion = "请从报告里指出一项支持你判断的结果（表格、图表、指标或样例）。"
			claim.Signals = []string{"NO_EVIDENCE_REF"}
		}
		claims = append(claims, claim)
		if len(claims) >= 4 {
			break
		}
	}
	for i := range claims {
		claims[i].ID = fmt.Sprintf("C%d", i+1)
		claims[i].StatusLabel = ClaimStatusLabel(claims[i].Status)
	}
	return claims
}
