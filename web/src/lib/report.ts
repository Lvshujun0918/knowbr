import MarkdownIt from 'markdown-it'
import katex from 'katex'

function escapeHtml(text: string): string {
  return text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function renderMath(content: string, displayMode: boolean): string {
  const source = content.trim()
  if (source === '') return ''
  try {
    const html = katex.renderToString(source, {
      displayMode,
      throwOnError: false,
      strict: 'ignore',
      trust: false,
    })
    return displayMode ? `<div class="report-math-block">${html}</div>` : `<span class="report-math-inline">${html}</span>`
  } catch {
    return `<code class="report-math-fallback">${escapeHtml(source)}</code>`
  }
}

/* ---------------- Markdown + 公式渲染 ---------------- */

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
  typographer: false,
})

/** 行内 $...$ 公式。 */
md.inline.ruler.after('escape', 'math_inline', (state, silent) => {
  const start = state.pos
  if (state.src.charCodeAt(start) !== 0x24) return false
  if (state.src.charCodeAt(start + 1) === 0x24) return false
  let end = start + 1
  while (end < state.src.length) {
    const ch = state.src.charCodeAt(end)
    if (ch === 0x0a) return false
    if (ch === 0x24 && state.src.charCodeAt(end - 1) !== 0x5c) break
    end += 1
  }
  if (end >= state.src.length || end === start + 1) return false
  const content = state.src.slice(start + 1, end)
  if (content.trim() === '') return false
  if (!silent) {
    const token = state.push('math_inline', 'math', 0)
    token.content = content
    token.markup = '$'
  }
  state.pos = end + 1
  return true
})

/** 块级 $$...$$ 公式。 */
md.block.ruler.after('blockquote', 'math_block', (state, startLine, endLine, silent) => {
  const start = state.bMarks[startLine] + state.tShift[startLine]
  const max = state.eMarks[startLine]
  if (state.src.slice(start, start + 2) !== '$$') return false

  const firstLine = state.src.slice(start + 2, max)
  let content = ''
  let nextLine = startLine
  if (firstLine.trimEnd().endsWith('$$') && firstLine.trimEnd().length >= 2) {
    const trimmed = firstLine.trimEnd()
    content = trimmed.slice(0, -2)
  } else {
    content = firstLine
    let found = false
    for (nextLine = startLine + 1; nextLine < endLine; nextLine += 1) {
      const lineStart = state.bMarks[nextLine] + state.tShift[nextLine]
      const lineEnd = state.eMarks[nextLine]
      const line = state.src.slice(lineStart, lineEnd)
      const trimmed = line.trimEnd()
      if (trimmed.endsWith('$$')) {
        content += `\n${trimmed.slice(0, -2)}`
        found = true
        break
      }
      content += `\n${line}`
    }
    if (!found) return false
  }

  if (silent) return true
  const token = state.push('math_block', 'math', 0)
  token.block = true
  token.content = content.trim()
  token.markup = '$$'
  token.map = [startLine, nextLine + 1]
  state.line = nextLine + 1
  return true
})

md.renderer.rules.math_inline = (tokens, idx) => renderMath(tokens[idx]?.content ?? '', false)
md.renderer.rules.math_block = (tokens, idx) => renderMath(tokens[idx]?.content ?? '', true)

const defaultLinkOpen = md.renderer.rules.link_open
md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
  const token = tokens[idx]
  const href = String(token?.attrGet('href') ?? '')
  if (token && /^https?:\/\//i.test(href)) {
    token.attrSet('target', '_blank')
    token.attrSet('rel', 'noopener noreferrer')
  }
  if (defaultLinkOpen) return defaultLinkOpen(tokens, idx, options, env, self)
  return self.renderToken(tokens, idx, options)
}
md.renderer.rules.table_open = () => '<div class="report-table-wrap"><table>'
md.renderer.rules.table_close = () => '</table></div>'
md.renderer.rules.image = (tokens, idx) => {
  const token = tokens[idx]
  const src = String(token?.attrGet('src') ?? '')
  const rawAlt = (token?.children ?? [])
    .map((child) => {
      if (child.type === 'math_inline') return `$${child.content ?? ''}$`
      return child.content ?? (child.type === 'softbreak' ? ' ' : '')
    })
    .join('')
    .trim()
  const alt = escapeHtml(rawAlt)
  const caption = renderReportInline(rawAlt)
  if (/^(https?:\/\/|data:image\/)/i.test(src)) {
    return `<figure class="report-figure"><img src="${escapeHtml(src)}" alt="${alt}" loading="lazy" /><figcaption>${caption}</figcaption></figure>`
  }
  return rawAlt ? `<span class="report-figure-note">图：${caption}</span>` : ''
}

/** 把 Markdown 里的 LaTeX 公式环境与 \(...\) / \[...\] 归一成 $ / $$，再交给 markdown-it 渲染。 */
function normalizeMathDelimiters(source: string): string {
  let out = source
  out = out.replace(/\\begin\{(align\*?|eqnarray\*?)\}([\s\S]*?)\\end\{\1\}/g, (_m, _env: string, body: string) => {
    const cleaned = body.replace(/\\label\{[^{}]*\}/g, '').trim()
    return `\n$$\n\\begin{aligned}\n${cleaned}\n\\end{aligned}\n$$\n`
  })
  out = out.replace(/\\begin\{(gather\*?|multline\*?)\}([\s\S]*?)\\end\{\1\}/g, (_m, _env: string, body: string) => {
    const cleaned = body.replace(/\\label\{[^{}]*\}/g, '').trim()
    return `\n$$\n\\begin{gathered}\n${cleaned}\n\\end{gathered}\n$$\n`
  })
  out = out.replace(/\\begin\{(equation\*?|displaymath|math)\}([\s\S]*?)\\end\{\1\}/g, (_m, _env: string, body: string) => {
    const cleaned = body.replace(/\\label\{[^{}]*\}/g, '').trim()
    return `\n$$\n${cleaned}\n$$\n`
  })
  out = out
    .replace(/\\\[([\s\S]+?)\\\]/g, (_m, body: string) => `\n$$\n${body.trim()}\n$$\n`)
    .replace(/\\\(([\s\S]+?)\\\)/g, (_m, body: string) => `$${body.trim()}$`)
  return out
}

export function looksLikeLatex(source: string, fileType?: string): boolean {
  const trimmed = source.trim()
  if (trimmed === '') return false
  if (/^(?:\\documentclass|\\begin\{document\})/.test(trimmed)) return true
  // 服务端已把 .tex 转成 Markdown；Markdown 报告里也可能出现 align 等公式环境，不能只凭公式判成整篇 LaTeX。
  if (/^#{1,6}\s/m.test(trimmed)) return false
  if (/\\section\*?\{|\\begin\{(?:equation|gather|itemize|tabular)\*?\}/.test(trimmed)) return true
  return Boolean(fileType && /^\.?tex$/i.test(fileType.trim()))
}

/* ---------------- .tex 源码转可读页面 ---------------- */

interface LatexContext {
  mathTokens: string[]
  htmlTokens: string[]
}

function stashMath(source: string, ctx: LatexContext): string {
  const stash = (expr: string, display: boolean): string => {
    const index = ctx.mathTokens.length
    ctx.mathTokens.push(renderMath(expr, display))
    return `@@ZXQMATH${index}@@`
  }
  let out = source
  out = out.replace(/\\begin\{(equation|align|gather|multline|eqnarray)\*?\}([\s\S]*?)\\end\{\1\*?\}/g, (_m, env: string, body: string) => {
    const cleaned = body.replace(/\\label\{[^{}]*\}/g, '').trim()
    if (env === 'align' || env === 'eqnarray') {
      return `\n${stash(`\\begin{aligned}${cleaned}\\end{aligned}`, true)}\n`
    }
    return `\n${stash(cleaned, true)}\n`
  })
  out = out.replace(/\$\$([\s\S]+?)\$\$/g, (_m, body: string) => stash(body, true))
  out = out.replace(/\\\[([\s\S]+?)\\\]/g, (_m, body: string) => stash(body, true))
  out = out.replace(/(^|[^\\])\$([^$\n]+?)\$/g, (_m, prefix: string, body: string) => `${prefix}${stash(body, false)}`)
  out = out.replace(/\\\(([\s\S]+?)\\\)/g, (_m, body: string) => stash(body, false))
  return out
}

function extractBraced(source: string, command: string): string | null {
  const re = new RegExp(`\\\\${command}\\{([^{}]*)\\}`)
  const match = re.exec(source)
  return match ? match[1]?.trim() ?? '' : null
}

function cleanTexCell(cell: string): string {
  return escapeHtml(
    cell
      .replace(/\\(?:textbf|mathbf)\{([^{}]*)\}/g, '$1')
      .replace(/\\(?:emph|textit)\{([^{}]*)\}/g, '$1')
      .replace(/\\texttt\{([^{}]*)\}/g, '$1')
      .replace(/\\label\{[^{}]*\}/g, '')
      .replace(/\\(?:hline|toprule|midrule|bottomrule)/g, '')
      .trim(),
  )
}

function convertTables(source: string, ctx: LatexContext): string {
  return source.replace(/\\begin\{tabular\}\{[^{}]*\}([\s\S]*?)\\end\{tabular\}/g, (_m, body: string) => {
    const rows = body
      .replace(/\\(hline|toprule|midrule|bottomrule|cline\{[^{}]*\})/g, '')
      .split(/\\\\/)
      .map((row) => row.trim())
      .filter((row) => row !== '')
      .map((row) =>
        row
          .split('&')
          .map((cell) => cell.trim())
          .filter((cell) => !/^\\(hline|toprule|midrule|bottomrule)$/.test(cell)),
      )
      .filter((row) => row.length > 0)
    if (rows.length === 0) return ''
    const head = rows[0] ?? []
    const bodyRows = rows.slice(1)
    const renderRow = (cells: string[], tag: 'th' | 'td') =>
      `<tr>${cells.map((cell) => `<${tag}>${cleanTexCell(cell)}</${tag}>`).join('')}</tr>`
    const html = `<div class="report-table-wrap"><table><thead>${renderRow(head, 'th')}</thead><tbody>${bodyRows
      .map((row) => renderRow(row, 'td'))
      .join('')}</tbody></table></div>`
    const index = ctx.htmlTokens.length
    ctx.htmlTokens.push(html)
    return `\n\n@@ZXQHTML${index}@@\n\n`
  })
}

function convertLists(source: string): string {
  let out = source
  let guard = 0
  while (guard < 20) {
    guard += 1
    const next = out.replace(/\\begin\{(itemize|enumerate)\}([\s\S]*?)\\end\{\1\}/, (_match, env: string, inner: string) => {
      const tag = env === 'enumerate' ? 'ol' : 'ul'
      const items = (inner ?? '')
        .split(/\\item\b\s*/)
        .map((part) => part.trim())
        .filter((part) => part !== '')
      if (items.length === 0) return ''
      return `<${tag}>${items.map((item) => `<li>${item.replace(/\n+/g, ' ')}</li>`).join('')}</${tag}>`
    })
    if (next === out) break
    out = next
  }
  return out
}

function formatBlocks(text: string): string {
  const blocks = text
    .replace(/\r\n/g, '\n')
    .split(/\n{2,}/)
    .map((block) => block.trim())
    .filter((block) => block !== '')
  return blocks
    .map((block) => {
      if (/^<(h[1-6]|ul|ol|blockquote|div|table|figure|p|pre|header)\b/i.test(block)) {
        return block.replace(/\n/g, ' ')
      }
      return `<p>${block.replace(/\n/g, '<br>')}</p>`
    })
    .join('\n')
}

function renderLatexDocument(source: string): string {
  const ctx: LatexContext = { mathTokens: [], htmlTokens: [] }
  const title = extractBraced(source, 'title') ?? ''
  const author = extractBraced(source, 'author') ?? ''
  const date = extractBraced(source, 'date') ?? ''

  let body = source.replace(/^\uFEFF/, '')
  body = body.replace(/(^|[^\\])%.*$/gm, '$1')
  const docMatch = /\\begin\{document\}([\s\S]*?)\\end\{document\}/.exec(body)
  if (docMatch) body = docMatch[1] ?? body
  else {
    body = body.replace(/\\documentclass(?:\[[^\]]*\])?\{[^{}]*\}/g, '')
    body = body.replace(/\\usepackage(?:\[[^\]]*\])?\{[^{}]*\}/g, '')
  }

  body = stashMath(body, ctx)
  body = convertTables(body, ctx)
  body = escapeHtml(body)
  body = convertLists(body)

  body = body.replace(/\\begin\{abstract\}([\s\S]*?)\\end\{abstract\}/g, '<blockquote class="tex-abstract">$1</blockquote>')
  body = body.replace(/\\begin\{(?:quote|quotation)\}([\s\S]*?)\\end\{(?:quote|quotation)\}/g, '<blockquote>$1</blockquote>')
  body = body.replace(/\\begin\{center\}([\s\S]*?)\\end\{center\}/g, '<div class="tex-center">$1</div>')
  body = body.replace(/\\begin\{figure\*?\}([\s\S]*?)\\end\{figure\*?\}/g, (_m, inner: string) => {
    const caption = /\\caption\{([\s\S]*?)\}/.exec(inner)
    return caption ? `<figure><figcaption>${caption[1]?.trim() ?? ''}</figcaption></figure>` : ''
  })
  body = body.replace(/\\begin\{table\*?\}([\s\S]*?)\\end\{table\*?\}/g, (_m, inner: string) => {
    const caption = /\\caption\{([\s\S]*?)\}/.exec(inner)
    const withoutCaption = inner.replace(/\\caption\{[\s\S]*?\}/g, '')
    return `${caption ? `<p class="tex-caption">${caption[1]?.trim() ?? ''}</p>` : ''}${withoutCaption}`
  })
  body = body.replace(/\\section\*?\{([^{}]*)\}/g, '\n\n<h2>$1</h2>\n\n')
  body = body.replace(/\\subsection\*?\{([^{}]*)\}/g, '\n\n<h3>$1</h3>\n\n')
  body = body.replace(/\\subsubsection\*?\{([^{}]*)\}/g, '\n\n<h4>$1</h4>\n\n')
  body = body.replace(/\\paragraph\*?\{([^{}]*)\}/g, '\n\n<p class="tex-runin"><strong>$1</strong></p>\n\n')
  body = body.replace(/\\(?:textbf|mathbf)\{([^{}]*)\}/g, '<strong>$1</strong>')
  body = body.replace(/\\(?:emph|textit)\{([^{}]*)\}/g, '<em>$1</em>')
  body = body.replace(/\\texttt\{([^{}]*)\}/g, '<code>$1</code>')
  body = body.replace(/\\underline\{([^{}]*)\}/g, '<u>$1</u>')
  body = body.replace(/\\caption\{([\s\S]*?)\}/g, '<p class="tex-caption">$1</p>')
  body = body.replace(/\\ref\{([^{}]*)\}/g, '<span class="tex-ref">[$1]</span>')
  body = body.replace(/\\cite\{([^{}]*)\}/g, '<span class="tex-ref">[引用：$1]</span>')
  body = body.replace(/\\(?:maketitle|tableofcontents|centering|noindent|clearpage|newpage|smallskip|medskip|bigskip|hfill|vfill)\b/g, '')
  body = body.replace(/\\(?:label|index|vspace|hspace|setlength|usepackage|documentclass)\*?(?:\[[^\]]*\])?\{[^{}]*\}/g, '')
  body = body.replace(/\\(?:label|index)\{[^{}]*\}/g, '')
  body = body.replace(/\\(?:begin|end)\{[^{}]*\}(?:\[[^\]]*\])?/g, '')
  body = body.replace(/\\item\[([^\]]*)\]/g, '<strong>$1</strong> ')
  body = body.replace(/\\item\b/g, '• ')
  body = body.replace(/\\(?:newline|linebreak)\b/g, '<br>')
  body = body.replace(/\\par\b/g, '\n\n')
  body = body.replace(/\\\\/g, '<br>')
  body = body.replace(/\\[,;:!]/g, ' ')
  body = body.replace(/\\ /g, ' ')
  body = body.replace(/\\%/g, '%')
  body = body.replace(/\\&amp;/g, '&amp;')
  body = body.replace(/\\_/g, '_')
  body = body.replace(/\\#/g, '#')
  body = body.replace(/\\\{/g, '{')
  body = body.replace(/\\\}/g, '}')
  body = body.replace(/~/g, ' ')

  let rendered = formatBlocks(body)
  if (title) {
    const metaParts = [author, date].filter((part) => part.trim() !== '')
    rendered = `<header class="tex-title"><h1>${escapeHtml(title)}</h1>${
      metaParts.length > 0 ? `<p>${metaParts.map((part) => escapeHtml(part)).join(' · ')}</p>` : ''
    }</header>\n${rendered}`
  }
  ctx.mathTokens.forEach((html, index) => {
    rendered = rendered.split(`@@ZXQMATH${index}@@`).join(html)
  })
  ctx.htmlTokens.forEach((html, index) => {
    rendered = rendered.split(`@@ZXQHTML${index}@@`).join(html)
  })
  return rendered || `<p>${escapeHtml(source.trim())}</p>`
}

function splitFrontMatter(source: string): { meta: Record<string, string>; body: string } {
  const normalized = source.replace(/^\uFEFF/, '').replace(/\r\n/g, '\n')
  if (!normalized.startsWith('---\n')) return { meta: {}, body: normalized }
  const end = normalized.indexOf('\n---', 4)
  if (end < 0) return { meta: {}, body: normalized }
  const block = normalized.slice(4, end)
  const rest = normalized.slice(end + 4).replace(/^\n+/, '')
  const meta: Record<string, string> = {}
  for (const line of block.split('\n')) {
    const match = /^([A-Za-z0-9_-]+):\s*(.*)$/.exec(line.trim())
    if (match && match[1] && match[2] !== undefined) {
      meta[match[1]] = match[2].replace(/^["']|["']$/g, '').replace(/[。.]$/, '')
    }
  }
  return { meta, body: rest }
}

export function renderReport(content: string, fileType?: string): string {
  const source = content ?? ''
  if (source.trim() === '') return ''
  if (looksLikeLatex(source, fileType)) return renderLatexDocument(source)
  const { meta, body } = splitFrontMatter(source)
  let html = md.render(normalizeMathDelimiters(body))
  const title = meta.title?.trim()
  if (title) {
    const bylineParts = [meta.author, meta.date].filter((part) => part && part.trim() !== '')
    const byline = bylineParts.length > 0 ? `<p>${bylineParts.map((part) => escapeHtml(part)).join(' · ')}</p>` : ''
    html = `<header class="tex-title"><h1>${escapeHtml(title)}</h1>${byline}</header>\n${html}`
  }
  return html
}

export function renderReportInline(content: string): string {
  const source = (content ?? '').trim()
  if (source === '') return ''
  const normalized = normalizeMathDelimiters(source).replace(/\$\$([\s\S]+?)\$\$/g, (_m, body: string) => {
    return `$${body.replace(/\n+/g, ' ').trim()}$`
  })
  return md.renderInline(normalized)
}

/** 渲染对话卡片/气泡中的 Markdown 段落与公式（允许段落、列表、代码块与块级公式）。 */
export function renderReportText(content: string): string {
  const source = (content ?? '').replace(/\r\n/g, '\n').trim()
  if (source === '') return ''
  return md.render(normalizeMathDelimiters(source))
}
