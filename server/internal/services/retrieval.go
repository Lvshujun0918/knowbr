package services

import "strings"

// 本文件是轻量的报告检索（RAG 的检索一步）：按问题文本的字符二元组相似度
// 从上传报告里挑出最相关的原文行，供回答、提示与诊断引用。检索不依赖向量服务，
// 后续可替换为 embedding 实现而不改动调用方。

func questionBigrams(q string) []string {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\t', '，', '。', '？', '?', '！', '!', '、', '；', ';', '：', ':', '（', '）', '(', ')', '"', '\'', '“', '”':
			return -1
		}
		return r
	}, strings.ToLower(q))
	rs := []rune(clean)
	if len(rs) < 2 {
		if len(rs) == 1 {
			return []string{string(rs)}
		}
		return nil
	}
	out := make([]string, 0, len(rs)-1)
	for i := 0; i+1 < len(rs); i++ {
		out = append(out, string(rs[i:i+2]))
	}
	return out
}

// RetrieveReportLines 按查询词从报告里召回最相关的若干行，保持原文顺序返回。
func RetrieveReportLines(report, query string, max int) []string {
	if strings.TrimSpace(report) == "" || max <= 0 {
		return nil
	}
	tokens := questionBigrams(query)
	if len(tokens) == 0 {
		return nil
	}
	type scored struct {
		line  string
		score int
		order int
	}
	var candidates []scored
	for i, raw := range strings.Split(report, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "$$") || strings.HasPrefix(line, "```") || line == "" {
			continue
		}
		if strings.HasPrefix(line, "|") {
			// 表格行也是报告证据：把竖线换成空格，保留单元格文本。
			cells := strings.Split(strings.Trim(line, "|"), "|")
			parts := make([]string, 0, len(cells))
			sepOnly := true
			for _, c := range cells {
				c = strings.TrimSpace(c)
				if c != "" && strings.Trim(c, ":- ") != "" {
					sepOnly = false
				}
				if c != "" {
					parts = append(parts, c)
				}
			}
			if sepOnly {
				continue
			}
			line = strings.Join(parts, " ")
		}
		if len([]rune(line)) < 4 {
			continue
		}
		line = strings.TrimLeft(line, "#-*+ ")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		score := 0
		for _, tok := range tokens {
			if strings.Contains(low, tok) {
				score++
			}
		}
		if score > 0 {
			if strings.ContainsAny(line, "0123456789") {
				score++
			}
			candidates = append(candidates, scored{line: truncate(line, 180), score: score, order: i})
		}
	}
	// 选择得分最高的几行，保持原文顺序；不把重叠的相邻行重复输出。
	best := make([]scored, 0, len(candidates))
	for _, c := range candidates {
		dup := false
		for _, b := range best {
			if b.line == c.line {
				dup = true
				break
			}
		}
		if !dup {
			best = append(best, c)
		}
	}
	for i := 0; i < len(best); i++ {
		for j := i + 1; j < len(best); j++ {
			if best[j].score > best[i].score || (best[j].score == best[i].score && best[j].order < best[i].order) {
				best[i], best[j] = best[j], best[i]
			}
		}
	}
	if len(best) > max {
		best = best[:max]
	}
	for i := 0; i < len(best); i++ {
		for j := i + 1; j < len(best); j++ {
			if best[j].order < best[i].order {
				best[i], best[j] = best[j], best[i]
			}
		}
	}
	out := make([]string, 0, len(best))
	for _, b := range best {
		out = append(out, b.line)
	}
	return out
}

// RetrieveReportExcerpt 返回给大模型的报告摘录：相关片段在前，报告开头在后。
func RetrieveReportExcerpt(report, query string, maxRunes int) string {
	report = strings.TrimSpace(report)
	if report == "" {
		return ""
	}
	if len([]rune(report)) <= maxRunes {
		return report
	}
	lines := RetrieveReportLines(report, query, 16)
	var b strings.Builder
	b.WriteString("【与问题相关的报告片段】\n")
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\n")
	}
	b.WriteString("【报告开头摘录】\n")
	b.WriteString(truncate(report, maxRunes/2))
	return truncate(b.String(), maxRunes)
}
