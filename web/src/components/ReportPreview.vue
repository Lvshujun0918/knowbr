<script setup lang="ts">
import { computed } from 'vue'
import { looksLikeLatex, renderReport } from '../lib/report'

const props = withDefaults(
  defineProps<{
    content: string
    fileType?: string
    title?: string
    defaultOpen?: boolean
    maxHeight?: string
  }>(),
  { fileType: '', title: '当前报告', defaultOpen: false, maxHeight: '62vh' },
)

const rendered = computed(() => renderReport(props.content, props.fileType))
const isLatex = computed(() => looksLikeLatex(props.content, props.fileType))
const charCount = computed(() => Array.from(props.content ?? '').length)
const isTexFile = computed(() => /^\.?tex$/i.test((props.fileType ?? '').trim()))
const formatLabel = computed(() => (isLatex.value || isTexFile.value ? 'LaTeX 排版' : 'Markdown 排版'))
const summaryIcon = computed(() => (isLatex.value || isTexFile.value ? 'i-lucide-sigma' : 'i-lucide-scroll-text'))
</script>

<template>
  <details class="report-details card" :open="props.defaultOpen">
    <summary class="report-summary">
      <span class="report-summary__icon"><UIcon :name="summaryIcon" aria-hidden="true" /></span>
      <span class="report-summary__text">
        <span class="report-summary__title">{{ props.title }}</span>
        <span class="report-summary__meta">{{ charCount }} 字符 · {{ formatLabel }}</span>
      </span>
      <span class="report-summary__hint" aria-hidden="true">展开</span>
      <UIcon name="i-lucide-chevron-down" class="report-summary__chevron" aria-hidden="true" />
    </summary>
    <div class="report-body" :style="{ maxHeight: props.maxHeight }">
      <div class="report-rendered" v-html="rendered"></div>
    </div>
  </details>
</template>

<style scoped>
.report-details {
  padding: 0;
  overflow: hidden;
  background: var(--c-surface);
}

.report-summary {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 14px 16px;
  list-style: none;
  cursor: pointer;
  transition: background var(--t-fast);
}

.report-summary::-webkit-details-marker {
  display: none;
}

.report-summary:hover {
  background: var(--c-surface-2);
}

.report-summary__icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
  border: 1px solid var(--c-primary-line);
  border-radius: var(--r-sm);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-size: 16px;
}

.report-summary__text {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}

.report-summary__title {
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: var(--fs-small);
  font-weight: 600;
}

.report-summary__meta {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.report-summary__hint {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.report-details[open] .report-summary__hint {
  display: none;
}

.report-summary__chevron {
  flex: none;
  color: var(--c-ink-3);
  font-size: 16px;
  transition: transform var(--t-fast);
}

.report-details[open] .report-summary {
  border-bottom: 1px solid var(--c-line);
}

.report-details[open] .report-summary__chevron {
  transform: rotate(180deg);
}

.report-body {
  overflow: auto;
  padding: 18px 20px 22px;
  background: var(--c-surface);
}

.report-rendered {
  color: var(--c-ink-2);
  font-size: 0.875rem;
  line-height: 1.8;
  overflow-wrap: anywhere;
}

.report-rendered :deep(h1),
.report-rendered :deep(h2),
.report-rendered :deep(h3),
.report-rendered :deep(h4) {
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: -0.015em;
}

.report-rendered :deep(h1) {
  margin: 0 0 14px;
  font-size: 1.375rem;
}

.report-rendered :deep(h2) {
  margin: 22px 0 10px;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--c-line);
  font-size: 1.0625rem;
}

.report-rendered :deep(h3) {
  margin: 18px 0 8px;
  font-size: 0.9375rem;
}

.report-rendered :deep(h4) {
  margin: 14px 0 6px;
  font-size: 0.875rem;
}

.report-rendered :deep(p) {
  margin: 10px 0;
}

.report-rendered :deep(ul),
.report-rendered :deep(ol) {
  margin: 10px 0;
  padding-left: 22px;
}

.report-rendered :deep(li) {
  margin: 4px 0;
}

.report-rendered :deep(ul > li) {
  list-style: disc;
}

.report-rendered :deep(ol > li) {
  list-style: decimal;
}

.report-rendered :deep(blockquote) {
  margin: 12px 0;
  padding: 8px 14px;
  border-left: 2px solid var(--c-primary-line);
  background: var(--c-surface-2);
  color: var(--c-ink-2);
}

.report-rendered :deep(code) {
  padding: 2px 5px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface-2);
  color: var(--c-ink);
  font-family: var(--font-mono);
  font-size: 0.8125rem;
}

.report-rendered :deep(pre) {
  margin: 12px 0;
  padding: 12px 14px;
  overflow-x: auto;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  line-height: 1.65;
}

.report-rendered :deep(pre code) {
  padding: 0;
  border: 0;
  background: transparent;
}

.report-rendered :deep(.report-table-wrap) {
  margin: 12px 0;
  overflow-x: auto;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
}

.report-rendered :deep(table) {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
}

.report-rendered :deep(th),
.report-rendered :deep(td) {
  padding: 7px 10px;
  border-bottom: 1px solid var(--c-line);
  border-right: 1px solid var(--c-line);
  text-align: left;
  vertical-align: top;
}

.report-rendered :deep(th:last-child),
.report-rendered :deep(td:last-child) {
  border-right: 0;
}

.report-rendered :deep(thead th) {
  background: var(--c-surface-2);
  color: var(--c-ink-2);
  font-weight: 600;
  white-space: nowrap;
}

.report-rendered :deep(tbody tr:last-child td) {
  border-bottom: 0;
}

.report-rendered :deep(.report-figure) {
  margin: 14px 0;
  text-align: center;
}

.report-rendered :deep(.report-figure img) {
  max-width: 100%;
  height: auto;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
}

.report-rendered :deep(.report-figure figcaption),
.report-rendered :deep(.report-figure-note) {
  display: block;
  margin-top: 6px;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.6;
}

.report-rendered :deep(a) {
  color: var(--c-primary);
  text-decoration: underline;
  text-underline-offset: 3px;
}

.report-rendered :deep(.report-math-block) {
  margin: 14px 0;
  overflow-x: auto;
  overflow-y: hidden;
  padding: 4px 0;
}

.report-rendered :deep(.report-math-inline) {
  color: var(--c-ink);
}

.report-rendered :deep(.report-math-fallback) {
  color: var(--c-danger);
}

.report-rendered :deep(.tex-title) {
  margin-bottom: 18px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--c-line);
  text-align: center;
}

.report-rendered :deep(.tex-title h1) {
  margin: 0;
}

.report-rendered :deep(.tex-title p) {
  margin: 6px 0 0;
  color: var(--c-ink-3);
  font-size: 0.8125rem;
}

.report-rendered :deep(.tex-caption) {
  margin: 12px 0 6px;
  color: var(--c-ink-3);
  font-size: 0.8125rem;
  text-align: center;
}

.report-rendered :deep(.tex-runin) {
  margin: 12px 0 4px;
}

.report-rendered :deep(.tex-ref) {
  color: var(--c-primary);
  font-family: var(--font-mono);
  font-size: 0.75rem;
}

.report-rendered :deep(.tex-abstract) {
  border-left-color: var(--c-info-line);
}
</style>
