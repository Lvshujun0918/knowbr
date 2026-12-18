package services

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"knowbr/server/internal/content"
)

const (
	evidenceChunkRunes   = 4200
	evidenceMaxChunks    = 10
	evidenceMaxKeyResult = 20
)

// evidenceExtractIn 是单块报告的证据抽取输入。
type evidenceExtractIn struct {
	Chunk    string
	Profiles string
	Part     string
}

type evidenceLLMItem struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Quote   string `json:"quote"`
	Section string `json:"section"`
}

// evidenceExtractOut 是大模型按固定 schema 返回的单块抽取结果。
type evidenceExtractOut struct {
	Title         string                    `json:"title"`
	Profile       string                    `json:"profile"`
	Goal          string                    `json:"goal"`
	CoreClaim     string                    `json:"coreClaim"`
	Method        string                    `json:"method"`
	Data          string                    `json:"data"`
	KeyResults    []evidenceLLMItem         `json:"keyResults"`
	Limitations   []string                  `json:"limitations"`
	OpenQuestions []string                  `json:"openQuestions"`
	EvidenceTypes []EvidenceTypeRef         `json:"evidenceTypes"`
	Artifacts     []string                  `json:"artifacts"`
	Claims        []EvidenceClaim           `json:"claims"`
	FieldAnchors  map[string]EvidenceAnchor `json:"fieldAnchors"`
}

var evidenceExtractCapability = CapabilitySpec[evidenceExtractIn, evidenceExtractOut]{
	Name: "evidence.extract", PromptID: PromptEvidenceExtract, PromptVersion: PromptVersionV1, Timeout: 25 * time.Second,
	BuildVars: func(in evidenceExtractIn) map[string]any {
		return map[string]any{
			"ReportPart": in.Chunk,
			"Profiles":   in.Profiles,
			"Part":       in.Part,
		}
	},
	Parse: func(raw string) (evidenceExtractOut, error) {
		var out evidenceExtractOut
		if err := unmarshalJSONBlock(raw, &out); err != nil {
			return evidenceExtractOut{}, fmt.Errorf("证据抽取结果不是有效 JSON：%w", err)
		}
		return out, nil
	},
	Validate: func(in evidenceExtractIn, out evidenceExtractOut) error {
		if strings.TrimSpace(out.Goal) == "" && strings.TrimSpace(out.CoreClaim) == "" &&
			strings.TrimSpace(out.Method) == "" && strings.TrimSpace(out.Data) == "" &&
			len(out.KeyResults) == 0 && len(out.Limitations) == 0 {
			return errors.New("模型没有抽取到任何可用证据")
		}
		return nil
	},
}

func evidenceProfilesText() string {
	parts := []string{content.TaskGeneric + "：通用项目（未匹配既有任务画像）"}
	for _, t := range content.TaskTypes {
		if t.Code == content.TaskGeneric {
			continue
		}
		parts = append(parts, t.Code+"："+t.Label)
	}
	return strings.Join(parts, "；")
}

// buildEvidenceChunks 把报告按章节切成大小适中的块；超长时优先保留含结论、结果、局限等
// 关键词的块，保持原文顺序，避免长报告尾部结论被截掉。
func buildEvidenceChunks(md string) []string {
	sections := parseMarkdownSections(md)
	var chunks []string
	var buf strings.Builder
	bufRunes := 0
	flush := func() {
		if s := strings.TrimSpace(buf.String()); s != "" {
			chunks = append(chunks, s)
		}
		buf.Reset()
		bufRunes = 0
	}
	for _, sec := range sections {
		body := strings.TrimSpace(sec.Body)
		if sec.Heading != "" {
			title := sec.Heading
			if sec.Level > 0 && sec.Level <= 6 {
				title = strings.Repeat("#", sec.Level) + " " + sec.Heading
			}
			if body != "" {
				body = title + "\n" + body
			} else {
				body = title
			}
		}
		if body == "" {
			continue
		}
		r := []rune(body)
		if len(r) > evidenceChunkRunes {
			flush()
			heading := ""
			if sec.Heading != "" {
				heading = "# " + sec.Heading + "\n"
			}
			for start := 0; start < len(r); start += evidenceChunkRunes {
				end := minInt(start+evidenceChunkRunes, len(r))
				part := strings.TrimSpace(string(r[start:end]))
				if part != "" {
					if start > 0 && heading != "" {
						part = heading + part
					}
					chunks = append(chunks, part)
				}
			}
			continue
		}
		if bufRunes > 0 && bufRunes+len(r) > evidenceChunkRunes {
			flush()
		}
		if buf.Len() > 0 {
			buf.WriteString("\n\n")
		}
		buf.WriteString(body)
		bufRunes += len(r)
	}
	flush()
	if len(chunks) == 0 {
		r := []rune(strings.TrimSpace(md))
		for start := 0; start < len(r) && len(chunks) < evidenceMaxChunks; start += evidenceChunkRunes {
			end := minInt(start+evidenceChunkRunes, len(r))
			if part := strings.TrimSpace(string(r[start:end])); part != "" {
				chunks = append(chunks, part)
			}
		}
	}
	if len(chunks) > evidenceMaxChunks {
		chunks = selectEvidenceChunks(chunks, evidenceMaxChunks)
	}
	return chunks
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func selectEvidenceChunks(chunks []string, max int) []string {
	keywords := []string{"核心", "结论", "摘要", "结果", "目标", "方法", "系统", "实现", "数据", "局限", "边界", "未来", "实验"}
	scores := make([]int, len(chunks))
	for i, c := range chunks {
		for _, k := range keywords {
			if strings.Contains(c, k) {
				scores[i]++
			}
		}
		if numberInText.MatchString(c) {
			scores[i]++
		}
	}
	picked := make([]bool, len(chunks))
	for n := 0; n < max; n++ {
		best := -1
		for i := range chunks {
			if picked[i] {
				continue
			}
			if best < 0 || scores[i] > scores[best] {
				best = i
			}
		}
		if best < 0 {
			break
		}
		picked[best] = true
	}
	out := make([]string, 0, max)
	for i, c := range chunks {
		if picked[i] {
			out = append(out, c)
		}
	}
	return out
}

var matchPunct = strings.NewReplacer(
	" ", "", "\n", "", "\t", "", "\r", "", "，", "", "。", "", "；", "", ";", "",
	"：", "", ":", "", "、", "", "（", "", "）", "", "(", "", ")", "", "“", "", "”", "",
	"\"", "", "'", "", "`", "", "*", "", "#", "", "|", "", "-", "", "_", "",
)

func normalizeForMatch(s string) string {
	return strings.ToLower(matchPunct.Replace(s))
}

// quoteInSource 检查摘录是否确实出现在原文中（忽略空白与常见标点）。
func quoteInSource(quote, source string) bool {
	q := normalizeForMatch(quote)
	if len([]rune(q)) < 4 {
		return false
	}
	return strings.Contains(normalizeForMatch(source), q)
}

// numbersGroundedInSource 检查文本中的数字是否能于原文找到（容忍 0.95 与 0.950 等写法）。
func numbersGroundedInSource(text, source string) bool {
	src := strings.NewReplacer(",", "", "，", "", " ", "", "\n", "").Replace(source)
	for _, num := range numberInText.FindAllString(text, -1) {
		if !strings.Contains(src, normalizeNumber(num)) {
			return false
		}
	}
	return true
}

var evidenceCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

func sanitizeEvidenceCode(code, label string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	c = strings.NewReplacer("-", "_", " ", "_").Replace(c)
	if evidenceCodePattern.MatchString(c) {
		return c
	}
	for _, def := range evidenceTypeDefs {
		if def.Label == label || def.Code == c {
			return def.Code
		}
	}
	if strings.TrimSpace(label) != "" {
		return fmt.Sprintf("custom_%d", len([]rune(label)))
	}
	return ""
}

// ExtractEvidenceWithLLM 用大模型按章节抽取通用证据卡；表格/混淆矩阵仍由确定性程序解析，
// 每个字段经过原文锚点与数字校验；无模型或全部调用失败时返回规则版本。
func ExtractEvidenceWithLLM(ctx context.Context, c *LLMClient, markdown, fallbackTitle string) EvidenceCard {
	md := strings.TrimSpace(NormalizeReportMarkdown(markdown))
	base := ExtractEvidence(md, fallbackTitle)
	if c == nil || !c.Available() || md == "" {
		return finalizeRuleEvidenceSource(base)
	}
	chunks := buildEvidenceChunks(md)
	if len(chunks) == 0 {
		return finalizeRuleEvidenceSource(base)
	}
	profiles := evidenceProfilesText()
	card := base
	card.KeyResults = append([]EvidenceItem{}, base.KeyResults...)
	card.Limitations = append([]string{}, base.Limitations...)
	card.OpenQuestions = append([]string{}, base.OpenQuestions...)
	card.Claims = []EvidenceClaim{}
	card.Artifacts = []string{}
	card.FieldAnchors = map[string]EvidenceAnchor{}
	card.Warnings = []string{}
	used := false
	filled := map[string]bool{}
	var lastErr error
	// 分块抽取互不依赖，并发执行缩短长报告等待；合并仍按原文分块顺序进行，保持结果确定。
	type evidenceChunkResult struct {
		index int
		out   evidenceExtractOut
		err   error
	}
	results := make([]evidenceChunkResult, len(chunks))
	if len(chunks) == 1 {
		ReportProgress(ctx, "evidence", fmt.Sprintf("正在抽取证据卡（第 1/%d 部分）…", len(chunks)))
		in := evidenceExtractIn{Chunk: chunks[0], Profiles: profiles, Part: fmt.Sprintf("第 1/%d 部分", len(chunks))}
		out, err := ExecuteCapability(ctx, c, evidenceExtractCapability, in)
		results[0] = evidenceChunkResult{index: 0, out: out, err: err}
	} else {
		ReportProgress(ctx, "evidence", fmt.Sprintf("正在并行抽取证据卡（共 %d 部分）…", len(chunks)))
		const maxConcurrent = 3
		sem := make(chan struct{}, maxConcurrent)
		resultCh := make(chan evidenceChunkResult, len(chunks))
		var wg sync.WaitGroup
		for i, chunk := range chunks {
			wg.Add(1)
			go func(i int, chunk string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				in := evidenceExtractIn{Chunk: chunk, Profiles: profiles, Part: fmt.Sprintf("第 %d/%d 部分", i+1, len(chunks))}
				out, err := ExecuteCapability(ctx, c, evidenceExtractCapability, in)
				resultCh <- evidenceChunkResult{index: i, out: out, err: err}
			}(i, chunk)
		}
		wg.Wait()
		close(resultCh)
		for res := range resultCh {
			results[res.index] = res
		}
	}
	for i, res := range results {
		if res.err != nil {
			lastErr = res.err
			continue
		}
		merged := mergeEvidenceOutput(&card, res.out, chunks[i], md, filled)
		if merged {
			used = true
		}
	}
	if !used && lastErr != nil {
		card = base
		card.ExtractionSource = "rule"
		card.ExtractionNote = "大模型证据抽取失败，已回退规则版本：" + truncate(lastErr.Error(), 180)
		return card
	}
	card.ExtractionSource = "llm"
	if len(card.Limitations) == 0 {
		card.Limitations = base.Limitations
	}
	if len(card.OpenQuestions) == 0 {
		card.OpenQuestions = base.OpenQuestions
	}
	if len(card.EvidenceTypes) == 0 {
		card.EvidenceTypes = base.EvidenceTypes
	}
	card.Profile = base.Profile
	card.ProfileLabel = base.ProfileLabel
	card.ProfileSource = base.ProfileSource
	if card.extractionProfile != "" {
		card.Profile = card.extractionProfile
		card.ProfileLabel = content.TaskTypeLabel(card.extractionProfile)
		if card.Profile == content.TaskGeneric {
			card.ProfileLabel = "通用项目"
		}
		card.ProfileSource = "llm"
	}
	card.KeyResults = dedupeEvidenceItems(card.KeyResults)
	if len(card.KeyResults) > evidenceMaxKeyResult {
		card.KeyResults = card.KeyResults[:evidenceMaxKeyResult]
	}
	card.NumericFacts = rebuildEvidenceNumericFacts(base.NumericFacts, &card)
	recomputeEvidenceMissing(&card)
	card.ExtractionModel = c.Model()
	card.ExtractionPrompt = PromptEvidenceExtract + "." + PromptVersionV1
	card.ExtractionNote = "通用字段按章节由大模型抽取，并逐项做原文锚点与数字校验；表格指标与混淆矩阵仍由程序计算。"
	if card.ProfileSource == "llm" {
		card.ExtractionNote += "任务画像由模型从既有画像/通用项目中选择。"
	}
	if len(card.Warnings) == 0 {
		card.Warnings = nil
	}
	return card
}

func finalizeRuleEvidenceSource(card EvidenceCard) EvidenceCard {
	if card.ExtractionSource == "" {
		card.ExtractionSource = "rule"
	}
	return card
}

// isValidTaskProfile 限制模型只能从既有任务画像或通用项目中选择。
func isValidTaskProfile(code string) bool {
	if code == content.TaskGeneric {
		return true
	}
	_, ok := content.TaskTypeByCode(code)
	return ok
}

// mergeEvidenceOutput 把单块模型输出合并进证据卡，返回是否有字段被采用。
func mergeEvidenceOutput(card *EvidenceCard, out evidenceExtractOut, chunk, full string, filled map[string]bool) bool {
	changed := false
	if title := strings.TrimSpace(out.Title); title != "" && (card.Title == "" || card.Title == "报告材料") {
		card.Title = truncateText(title, 120)
		changed = true
	}
	// 大模型字段优先于规则章节抽取（后者仅作为兜底）；第一个非空的模型字段生效。
	setField := func(key, value string, maxRunes int) {
		value = strings.TrimSpace(value)
		if value == "" || filled[key] {
			return
		}
		filled[key] = true
		switch key {
		case "goal":
			card.Goal = truncateText(value, maxRunes)
		case "coreClaim":
			card.CoreClaim = truncateText(value, maxRunes)
		case "method":
			card.Method = truncateText(value, maxRunes)
		case "data":
			card.Data = truncateText(value, maxRunes)
		}
		changed = true
	}
	setField("goal", out.Goal, 420)
	setField("coreClaim", out.CoreClaim, 420)
	setField("method", out.Method, 480)
	setField("data", out.Data, 360)
	if profile := strings.TrimSpace(out.Profile); profile != "" && isValidTaskProfile(profile) && card.extractionProfile == "" {
		card.extractionProfile = profile
		changed = true
	}
	for key, anchor := range out.FieldAnchors {
		if key != "goal" && key != "coreClaim" && key != "method" && key != "data" {
			continue
		}
		quote := strings.TrimSpace(anchor.Quote)
		section := truncateText(anchor.Section, 80)
		if quote == "" {
			continue
		}
		if !quoteInSource(quote, chunk) && !quoteInSource(quote, full) {
			card.Warnings = appendEvidenceWarning(card.Warnings, "字段 "+key+" 的原文锚点未在报告中找到")
			continue
		}
		if _, exists := card.FieldAnchors[key]; !exists {
			card.FieldAnchors[key] = EvidenceAnchor{Section: section, Quote: truncateText(quote, 240)}
		}
	}
	for _, item := range out.KeyResults {
		label := strings.TrimSpace(item.Label)
		value := strings.TrimSpace(item.Value)
		if label == "" || value == "" {
			continue
		}
		if len([]rune(label)) > 80 {
			label = truncateText(label, 80)
		}
		if len([]rune(value)) > 240 {
			value = truncateText(value, 240)
		}
		quote := strings.TrimSpace(item.Quote)
		section := truncateText(strings.TrimSpace(item.Section), 80)
		if quote != "" {
			if quoteInSource(quote, chunk) || quoteInSource(quote, full) {
				quote = truncateText(quote, 240)
			} else {
				card.Warnings = appendEvidenceWarning(card.Warnings, "关键结果「"+label+"」的原文锚点未在报告中找到")
				quote = ""
			}
		}
		if !numbersGroundedInSource(label+" "+value, chunk) && !numbersGroundedInSource(label+" "+value, full) {
			card.Warnings = appendEvidenceWarning(card.Warnings, "关键结果「"+label+"」含报告中没有的数值，已忽略")
			continue
		}
		itemOut := EvidenceItem{Label: label, Value: value, Quote: quote, Section: section}
		if itemOut.Source == "" {
			itemOut.Source = section
		}
		if !containsEvidenceItem(card.KeyResults, label+"："+value) {
			card.KeyResults = append(card.KeyResults, itemOut)
			changed = true
		}
	}
	for _, lim := range out.Limitations {
		if s := strings.TrimSpace(lim); s != "" && !containsString(card.Limitations, s) && len(card.Limitations) < 6 {
			card.Limitations = append(card.Limitations, truncateText(s, 240))
			changed = true
		}
	}
	for _, q := range out.OpenQuestions {
		if s := strings.TrimSpace(q); s != "" && !containsString(card.OpenQuestions, s) && len(card.OpenQuestions) < 6 {
			card.OpenQuestions = append(card.OpenQuestions, truncateText(s, 240))
			changed = true
		}
	}
	for _, et := range out.EvidenceTypes {
		label := strings.TrimSpace(et.Label)
		code := sanitizeEvidenceCode(et.Code, label)
		if code == "" && label == "" {
			continue
		}
		if label == "" {
			label = code
		}
		exists := false
		for _, cur := range card.EvidenceTypes {
			if cur.Code == code || cur.Label == label {
				exists = true
				break
			}
		}
		if !exists && len(card.EvidenceTypes) < 12 {
			card.EvidenceTypes = append(card.EvidenceTypes, EvidenceTypeRef{Code: code, Label: truncateText(label, 30)})
			changed = true
		}
	}
	for _, a := range out.Artifacts {
		if s := strings.TrimSpace(a); s != "" && !containsString(card.Artifacts, s) && len(card.Artifacts) < 10 {
			card.Artifacts = append(card.Artifacts, truncateText(s, 160))
			changed = true
		}
	}
	for _, cl := range out.Claims {
		text := strings.TrimSpace(cl.Text)
		if text == "" {
			continue
		}
		quote := strings.TrimSpace(cl.Quote)
		if quote != "" && !quoteInSource(quote, chunk) && !quoteInSource(quote, full) {
			card.Warnings = appendEvidenceWarning(card.Warnings, "核心声明锚点未在报告中找到，已保留声明但移除摘录")
			quote = ""
		}
		if !numbersGroundedInSource(text, chunk) && !numbersGroundedInSource(text, full) {
			card.Warnings = appendEvidenceWarning(card.Warnings, "核心声明含报告中没有的数值，已忽略")
			continue
		}
		if len(card.Claims) < 8 {
			card.Claims = append(card.Claims, EvidenceClaim{
				Text: truncateText(text, 240), Quote: truncateText(quote, 240),
				Section: truncateText(strings.TrimSpace(cl.Section), 80),
			})
			changed = true
		}
	}
	return changed
}

func appendEvidenceWarning(list []string, warning string) []string {
	for _, cur := range list {
		if cur == warning {
			return list
		}
	}
	if len(list) >= 12 {
		return list
	}
	return append(list, warning)
}

func containsString(list []string, s string) bool {
	for _, cur := range list {
		if cur == s {
			return true
		}
	}
	return false
}

func dedupeEvidenceItems(items []EvidenceItem) []EvidenceItem {
	seen := map[string]bool{}
	out := make([]EvidenceItem, 0, len(items))
	for _, item := range items {
		key := strings.ToLower(strings.TrimSpace(item.Label + "|" + item.Value))
		if key == "|" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	return out
}

func rebuildEvidenceNumericFacts(baseFacts []string, card *EvidenceCard) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(baseFacts)+12)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(out) >= 48 || !numberInText.MatchString(s) {
			return
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, truncateText(s, 240))
		}
	}
	for _, f := range baseFacts {
		add(f)
	}
	for _, kr := range card.KeyResults {
		add(kr.Label + "：" + kr.Value)
	}
	for _, cl := range card.Claims {
		add(cl.Text)
	}
	return out
}

func recomputeEvidenceMissing(card *EvidenceCard) {
	card.Missing = []string{}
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
}

// EvidenceCardPromptText 把证据卡整理为提示词事实块，带原文锚点，供诊断/提示/修正/迁移能力引用。
func EvidenceCardPromptText(card EvidenceCard) string {
	var b strings.Builder
	fmt.Fprintf(&b, "报告标题：%s\n", card.Title)
	fmt.Fprintf(&b, "任务画像：%s（%s）\n", card.ProfileLabel, card.Profile)
	if card.Goal != "" {
		fmt.Fprintf(&b, "实验目标：%s\n", truncateText(card.Goal, 420))
		if a, ok := card.FieldAnchors["goal"]; ok && a.Quote != "" {
			fmt.Fprintf(&b, "  └ 锚点：%s｜%s\n", a.Section, truncateText(a.Quote, 180))
		}
	}
	if card.CoreClaim != "" {
		fmt.Fprintf(&b, "核心声明：%s\n", truncateText(card.CoreClaim, 420))
		if a, ok := card.FieldAnchors["coreClaim"]; ok && a.Quote != "" {
			fmt.Fprintf(&b, "  └ 锚点：%s｜%s\n", a.Section, truncateText(a.Quote, 180))
		}
	}
	if card.Method != "" {
		fmt.Fprintf(&b, "方法/系统：%s\n", truncateText(card.Method, 480))
	}
	if card.Data != "" {
		fmt.Fprintf(&b, "数据/对象：%s\n", truncateText(card.Data, 360))
	}
	if len(card.KeyResults) > 0 {
		b.WriteString("关键结果与证据：\n")
		for i, kr := range card.KeyResults {
			if i >= 12 {
				break
			}
			fmt.Fprintf(&b, "- %s：%s", kr.Label, truncateText(kr.Value, 180))
			if kr.Section != "" {
				fmt.Fprintf(&b, "（章节：%s）", kr.Section)
			}
			if kr.Quote != "" {
				fmt.Fprintf(&b, "〔原文：%s〕", truncateText(kr.Quote, 180))
			}
			b.WriteString("\n")
		}
	}
	if len(card.Claims) > 0 {
		b.WriteString("报告核心声明摘录：\n")
		for i, cl := range card.Claims {
			if i >= 6 {
				break
			}
			fmt.Fprintf(&b, "- %s", truncateText(cl.Text, 200))
			if cl.Quote != "" {
				fmt.Fprintf(&b, "〔原文：%s〕", truncateText(cl.Quote, 160))
			}
			b.WriteString("\n")
		}
	}
	if len(card.Limitations) > 0 {
		fmt.Fprintf(&b, "报告局限：%s\n", strings.Join(truncateList(card.Limitations, 4, 180), "；"))
	}
	if len(card.OpenQuestions) > 0 {
		fmt.Fprintf(&b, "未决问题：%s\n", strings.Join(truncateList(card.OpenQuestions, 4, 180), "；"))
	}
	if len(card.EvidenceTypes) > 0 {
		labels := make([]string, 0, len(card.EvidenceTypes))
		for _, et := range card.EvidenceTypes {
			labels = append(labels, et.Label)
		}
		fmt.Fprintf(&b, "证据类型：%s\n", strings.Join(labels, "、"))
	}
	if len(card.NumericFacts) > 0 {
		fmt.Fprintf(&b, "报告中的数字事实：%s\n", strings.Join(truncateList(card.NumericFacts, 16, 160), "；"))
	}
	return strings.TrimSpace(b.String())
}

func truncateList(list []string, max int, maxRunes int) []string {
	out := make([]string, 0, minInt(max, len(list)))
	for i, s := range list {
		if i >= max {
			break
		}
		out = append(out, truncateText(s, maxRunes))
	}
	return out
}
