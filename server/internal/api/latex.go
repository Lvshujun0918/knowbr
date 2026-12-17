package api

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	texCommentRe   = regexp.MustCompile(`(?m)(^|[^\\])%.*$`)
	texDocRe       = regexp.MustCompile(`(?s)\\begin\{document\}(.*?)\\end\{document\}`)
	texTitleRe     = regexp.MustCompile(`\\title\{([^{}]*)\}`)
	texAuthorRe    = regexp.MustCompile(`\\author\{([^{}]*)\}`)
	texDateRe      = regexp.MustCompile(`\\date\{([^{}]*)\}`)
	texMathEnvRe   = regexp.MustCompile(`(?s)\\begin\{(equation|align|gather|multline|eqnarray)\*?\}(.*?)\\end\{(?:equation|align|gather|multline|eqnarray)\*?\}`)
	texDisplayRe   = regexp.MustCompile(`(?s)\$\$(.+?)\$\$`)
	texBracketRe   = regexp.MustCompile(`(?s)\\\[(.+?)\\\]`)
	texInlineRe    = regexp.MustCompile(`(^|[^\\])\$([^$\n]+?)\$`)
	texParenRe     = regexp.MustCompile(`(?s)\\\((.+?)\\\)`)
	texTabularRe   = regexp.MustCompile(`(?s)\\begin\{tabular\}\{[^{}]*\}(.*?)\\end\{tabular\}`)
	texTableEnvRe  = regexp.MustCompile(`(?s)\\begin\{table\*?\}(?:\[[^\]]*\])?(.*?)\\end\{table\*?\}`)
	texFigureEnvRe = regexp.MustCompile(`(?s)\\begin\{figure\*?\}(?:\[[^\]]*\])?(.*?)\\end\{figure\*?\}`)
	texItemizeRe   = regexp.MustCompile(`(?s)\\begin\{itemize\}(.*?)\\end\{itemize\}`)
	texEnumerateRe = regexp.MustCompile(`(?s)\\begin\{enumerate\}(.*?)\\end\{enumerate\}`)
	texCaptionRe   = regexp.MustCompile(`(?s)\\caption\{([^{}]*)\}`)
	texAbstractRe  = regexp.MustCompile(`(?s)\\begin\{abstract\}(.*?)\\end\{abstract\}`)
	texQuoteRe     = regexp.MustCompile(`(?s)\\begin\{(?:quote|quotation)\}(.*?)\\end\{(?:quote|quotation)\}`)
	texCenterRe    = regexp.MustCompile(`(?s)\\begin\{center\}(.*?)\\end\{center\}`)
	texCleanRe     = regexp.MustCompile(`\\(?:hline|toprule|midrule|bottomrule|cline\{[^{}]*\})`)
	texMathSpaceRe = regexp.MustCompile(`\\[,;:! ]`)
)

type texMathStash struct {
	items []string
}

func (s *texMathStash) put(rendered string) string {
	index := len(s.items)
	s.items = append(s.items, rendered)
	return "@@ZXQMATH" + strconv.Itoa(index) + "@@"
}

func (s *texMathStash) restore(input string) string {
	out := input
	for i, item := range s.items {
		out = strings.ReplaceAll(out, "@@ZXQMATH"+strconv.Itoa(i)+"@@", item)
	}
	return out
}

func stashTexMath(source string, stash *texMathStash) string {
	out := texMathEnvRe.ReplaceAllStringFunc(source, func(match string) string {
		m := texMathEnvRe.FindStringSubmatch(match)
		if len(m) < 3 {
			return match
		}
		env, body := m[1], strings.TrimSpace(m[2])
		body = regexp.MustCompile(`\\label\{[^{}]*\}`).ReplaceAllString(body, "")
		if env == "align" || env == "eqnarray" {
			body = `\begin{aligned}` + body + `\end{aligned}`
		}
		return "\n\n" + stash.put("$$\n"+body+"\n$$") + "\n\n"
	})
	out = texDisplayRe.ReplaceAllStringFunc(out, func(match string) string {
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "$$"), "$$"))
		return stash.put("$$\n" + body + "\n$$")
	})
	out = texBracketRe.ReplaceAllStringFunc(out, func(match string) string {
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, `\[`), `\]`))
		return stash.put("$$\n" + body + "\n$$")
	})
	out = texInlineRe.ReplaceAllStringFunc(out, func(match string) string {
		m := texInlineRe.FindStringSubmatch(match)
		if len(m) < 3 {
			return match
		}
		return m[1] + stash.put("$"+strings.TrimSpace(m[2])+"$")
	})
	out = texParenRe.ReplaceAllStringFunc(out, func(match string) string {
		body := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, `\(`), `\)`))
		return stash.put("$" + body + "$")
	})
	return out
}

func texCleanCell(cell string) string {
	out := strings.TrimSpace(cell)
	out = regexp.MustCompile(`\\(?:textbf|mathbf)\{([^{}]*)\}`).ReplaceAllString(out, `**$1**`)
	out = regexp.MustCompile(`\\(?:emph|textit)\{([^{}]*)\}`).ReplaceAllString(out, `*$1*`)
	out = regexp.MustCompile(`\\texttt\{([^{}]*)\}`).ReplaceAllString(out, "`$1`")
	out = regexp.MustCompile(`\\label\{[^{}]*\}`).ReplaceAllString(out, "")
	out = texCleanRe.ReplaceAllString(out, "")
	out = strings.ReplaceAll(out, "|", "/")
	out = strings.Join(strings.Fields(out), " ")
	return out
}

func texConvertTables(source string) string {
	return texTabularRe.ReplaceAllStringFunc(source, func(match string) string {
		m := texTabularRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return ""
		}
		body := texCleanRe.ReplaceAllString(m[1], "")
		rawRows := strings.Split(body, `\\`)
		rows := make([][]string, 0, len(rawRows))
		for _, raw := range rawRows {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			parts := strings.Split(raw, "&")
			row := make([]string, 0, len(parts))
			for _, cell := range parts {
				row = append(row, texCleanCell(cell))
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			return ""
		}
		width := 0
		for _, row := range rows {
			if len(row) > width {
				width = len(row)
			}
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

func texConvertList(inner, marker string) string {
	parts := strings.Split(inner, `\item`)
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		text := strings.TrimSpace(strings.ReplaceAll(part, "\n", " "))
		if text != "" {
			out = append(out, marker+text)
		}
	}
	return "\n\n" + strings.Join(out, "\n") + "\n\n"
}

func texBlockquote(inner string) string {
	lines := strings.Split(strings.TrimSpace(inner), "\n")
	for i := range lines {
		lines[i] = "> " + strings.TrimSpace(lines[i])
	}
	return "\n\n" + strings.Join(lines, "\n") + "\n\n"
}

func texConvertCaption(inner string) string {
	if m := regexp.MustCompile(`(?s)\\caption\{([^{}]*)\}`).FindStringSubmatch(inner); len(m) == 2 {
		rest := regexp.MustCompile(`(?s)\\caption\{[^{}]*\}`).ReplaceAllString(inner, "")
		return "\n\n*" + strings.TrimSpace(m[1]) + "*\n\n" + rest
	}
	return inner
}

// latexToMarkdown 把 .tex 报告源码转成可读 Markdown：
// 保留公式为 $...$ / $$...$$，章节转标题，列表转 Markdown 列表，tabular 转 Markdown 表格。
func latexToMarkdown(raw string) string {
	source := strings.TrimPrefix(raw, "\uFEFF")
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = texCommentRe.ReplaceAllString(source, "$1")

	title := ""
	if m := texTitleRe.FindStringSubmatch(source); len(m) == 2 {
		title = strings.TrimSpace(m[1])
	}
	author := ""
	if m := texAuthorRe.FindStringSubmatch(source); len(m) == 2 {
		author = strings.TrimSpace(m[1])
	}
	date := ""
	if m := texDateRe.FindStringSubmatch(source); len(m) == 2 {
		date = strings.TrimSpace(m[1])
	}

	body := source
	if m := texDocRe.FindStringSubmatch(source); len(m) == 2 {
		body = m[1]
	} else {
		body = regexp.MustCompile(`\\documentclass(?:\[[^\]]*\])?\{[^{}]*\}`).ReplaceAllString(body, "")
		body = regexp.MustCompile(`\\usepackage(?:\[[^\]]*\])?\{[^{}]*\}`).ReplaceAllString(body, "")
	}

	stash := &texMathStash{}
	body = stashTexMath(body, stash)
	body = texConvertTables(body)
	body = texTableEnvRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texTableEnvRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return ""
		}
		return texConvertCaption(m[1])
	})
	body = texFigureEnvRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texFigureEnvRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return ""
		}
		if cap := regexp.MustCompile(`(?s)\\caption\{([^{}]*)\}`).FindStringSubmatch(m[1]); len(cap) == 2 {
			return "\n\n*" + strings.TrimSpace(cap[1]) + "*\n\n"
		}
		return ""
	})
	body = texAbstractRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texAbstractRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return match
		}
		return texBlockquote(m[1])
	})
	body = texQuoteRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texQuoteRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return match
		}
		return texBlockquote(m[1])
	})
	body = texCenterRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texCenterRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return match
		}
		return "\n\n" + strings.TrimSpace(m[1]) + "\n\n"
	})
	body = texItemizeRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texItemizeRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return match
		}
		return texConvertList(m[1], "- ")
	})
	body = texEnumerateRe.ReplaceAllStringFunc(body, func(match string) string {
		m := texEnumerateRe.FindStringSubmatch(match)
		if len(m) < 2 {
			return match
		}
		parts := strings.Split(m[1], `\item`)
		out := make([]string, 0, len(parts))
		idx := 1
		for _, part := range parts {
			text := strings.TrimSpace(strings.ReplaceAll(part, "\n", " "))
			if text == "" {
				continue
			}
			out = append(out, strconv.Itoa(idx)+". "+text)
			idx++
		}
		return "\n\n" + strings.Join(out, "\n") + "\n\n"
	})

	body = regexp.MustCompile(`\\section\*?\{([^{}]*)\}`).ReplaceAllString(body, "\n\n## $1\n\n")
	body = regexp.MustCompile(`\\subsection\*?\{([^{}]*)\}`).ReplaceAllString(body, "\n\n### $1\n\n")
	body = regexp.MustCompile(`\\subsubsection\*?\{([^{}]*)\}`).ReplaceAllString(body, "\n\n#### $1\n\n")
	body = regexp.MustCompile(`\\paragraph\*?\{([^{}]*)\}`).ReplaceAllString(body, "\n\n**$1**\n\n")
	body = regexp.MustCompile(`\\(?:textbf|mathbf)\{([^{}]*)\}`).ReplaceAllString(body, "**$1**")
	body = regexp.MustCompile(`\\(?:emph|textit)\{([^{}]*)\}`).ReplaceAllString(body, "*$1*")
	body = regexp.MustCompile(`\\texttt\{([^{}]*)\}`).ReplaceAllString(body, "`$1`")
	body = regexp.MustCompile(`\\underline\{([^{}]*)\}`).ReplaceAllString(body, "$1")
	body = texCaptionRe.ReplaceAllString(body, "\n\n*$1*\n\n")
	body = regexp.MustCompile(`\\ref\{([^{}]*)\}`).ReplaceAllString(body, "[$1]")
	body = regexp.MustCompile(`\\cite\{([^{}]*)\}`).ReplaceAllString(body, "[引用：$1]")
	body = regexp.MustCompile(`\\(?:maketitle|tableofcontents|centering|noindent|clearpage|newpage|smallskip|medskip|bigskip|hfill|vfill)\b`).ReplaceAllString(body, "")
	body = regexp.MustCompile(`\\(?:label|index)\{[^{}]*\}`).ReplaceAllString(body, "")
	body = regexp.MustCompile(`\\(?:vspace|hspace|setlength|usepackage|documentclass)\*?(?:\[[^\]]*\])?\{[^{}]*\}`).ReplaceAllString(body, "")
	body = regexp.MustCompile(`\\(?:begin|end)\{[^{}]*\}(?:\[[^\]]*\])?`).ReplaceAllString(body, "")
	body = regexp.MustCompile(`\\item\[([^\]]*)\]`).ReplaceAllString(body, "**$1** ")
	body = strings.ReplaceAll(body, `\item`, "- ")
	body = regexp.MustCompile(`\\(?:newline|linebreak)\b`).ReplaceAllString(body, "\n")
	body = strings.ReplaceAll(body, `\par`, "\n\n")
	body = strings.ReplaceAll(body, `\\`, "\n")
	body = texMathSpaceRe.ReplaceAllString(body, " ")
	body = strings.ReplaceAll(body, `\%`, "%")
	body = strings.ReplaceAll(body, `\&`, "&")
	body = strings.ReplaceAll(body, `\_`, "_")
	body = strings.ReplaceAll(body, `\#`, "#")
	body = strings.ReplaceAll(body, `\{`, "{")
	body = strings.ReplaceAll(body, `\}`, "}")
	body = strings.ReplaceAll(body, "~", " ")

	body = regexp.MustCompile(`[ \t]+\n`).ReplaceAllString(body, "\n")
	body = regexp.MustCompile(`\n{3,}`).ReplaceAllString(body, "\n\n")
	body = strings.TrimSpace(body)

	if title != "" {
		meta := make([]string, 0, 2)
		if author != "" {
			meta = append(meta, author)
		}
		if date != "" {
			meta = append(meta, date)
		}
		header := "# " + title + "\n\n"
		if len(meta) > 0 {
			header += "*" + strings.Join(meta, " · ") + "*\n\n"
		}
		body = header + body
	}
	return stash.restore(body)
}
