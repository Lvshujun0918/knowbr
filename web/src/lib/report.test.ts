import { describe, expect, it } from 'vitest'
import { renderReport, renderReportInline, renderReportText } from './report'

describe('Markdown 与公式渲染', () => {
  it('行内与块级文本都渲染加粗和公式', () => {
    expect(renderReportInline('**这样**的 markdown')).toContain('<strong>这样</strong>')
    const html = renderReportText('**这样**的 markdown 与 $10^{-6}$')
    expect(html).toContain('<strong>这样</strong>')
    expect(html).toContain('katex')
    expect(html).not.toContain('**这样**')
  })

  it('支持 \\(...\\)、\\[...\\] 与行间公式', () => {
    const inline = renderReportText('取 \\(x^2\\) 与 \\[y = mx + b\\]')
    expect(inline).toContain('katex')
    expect(inline).not.toContain('\\(')
    expect(inline).not.toContain('\\[')
  })

  it('Markdown 报告中的 align* 环境转成可渲染公式', () => {
    const source = '前文\n\n\\begin{align*}\na &= b \\\\\nc &= d\n\\end{align*}\n\n后文'
    const html = renderReport(source, 'md')
    expect(html).toContain('katex')
    expect(html).not.toContain('\\begin{align*}')
    expect(html).not.toContain('\\end{align*}')
  })

  it('图片说明里的公式也会渲染', () => {
    const html = renderReport('![梯度范数 $\\|\\delta_t\\|_2$ 随时间变化](../loss.png)', 'md')
    expect(html).toContain('report-figure-note')
    expect(html).toContain('katex')
    expect(html).not.toContain('图：梯度范数 |\\delta_t|_2')
  })
})
