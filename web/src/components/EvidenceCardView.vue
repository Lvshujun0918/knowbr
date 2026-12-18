<script setup lang="ts">
import { computed } from 'vue'
import type { EvidenceCard } from '../types'
import { pct } from '../lib/utils'
import { renderReportInline } from '../lib/report'

const props = defineProps<{ evidence: EvidenceCard }>()

const inline = (text: string): string => renderReportInline(text)

const outlineItems = computed(() => {
  const items = props.evidence.outline ?? []
  return items.filter((item, index) => item.trim() !== '' && !(index === 0 && item.trim() === props.evidence.title.trim()))
})

const hasFields = computed(() =>
  Boolean(props.evidence.goal || props.evidence.coreClaim || props.evidence.data || props.evidence.method),
)

const hasSideSections = computed(
  () =>
    (props.evidence.limitations?.length ?? 0) > 0 || (props.evidence.openQuestions?.length ?? 0) > 0,
)

</script>

<template>
  <article class="evidence-card">
    <header class="evidence-card__head">
      <div class="evidence-card__identity">
        <p class="evidence-card__eyebrow">
          <span class="evidence-card__eyebrow-icon"><UIcon name="i-lucide-id-card" aria-hidden="true" /></span>
          EVIDENCE CARD · 证据卡
        </p>
        <h3 class="evidence-card__title">{{ evidence.title || '未命名报告' }}</h3>
        <p v-if="evidence.sourceName || evidence.reportChars || evidence.extractionSource" class="evidence-card__origin">
          <span v-if="evidence.sourceName"><UIcon name="i-lucide-file-text" aria-hidden="true" />{{ evidence.sourceName }}</span>
          <span v-if="evidence.reportChars">{{ evidence.reportChars }} 字符</span>
          <span v-if="evidence.extractionSource" :title="evidence.extractionNote">
            <UIcon name="i-lucide-sparkles" aria-hidden="true" />
            {{ evidence.extractionSource === 'llm' ? '大模型抽取' : '规则抽取' }}
          </span>
        </p>
      </div>
      <span class="tag tag--category evidence-card__profile">{{ evidence.profileLabel || '通用项目' }}</span>
    </header>

    <div v-if="evidence.missing && evidence.missing.length > 0" class="evidence-card__missing">
      <UIcon name="i-lucide-triangle-exclamation-point" aria-hidden="true" />
      <div>
        <strong>待补充</strong>
        <span>{{ evidence.missing.join('；') }}</span>
      </div>
    </div>

    <div v-if="outlineItems.length > 0" class="evidence-card__outline">
      <span class="evidence-card__outline-label">报告结构</span>
      <ol class="evidence-card__outline-list">
        <li v-for="(item, i) in outlineItems" :key="i">{{ item }}</li>
      </ol>
    </div>

    <div v-if="evidence.evidenceTypes && evidence.evidenceTypes.length > 0" class="evidence-card__types">
      <span v-for="t in evidence.evidenceTypes" :key="t.code" class="evidence-card__type">
        <UIcon name="i-lucide-layers" aria-hidden="true" />
        {{ t.label }}
      </span>
    </div>

    <dl v-if="hasFields" class="evidence-card__fields">
      <div v-if="evidence.goal" class="evidence-card__field">
        <dt><UIcon name="i-lucide-target" aria-hidden="true" />实验目标</dt>
        <dd v-html="inline(evidence.goal)"></dd>
      </div>
      <div v-if="evidence.coreClaim" class="evidence-card__field">
        <dt><UIcon name="i-lucide-badge-check" aria-hidden="true" />核心声明</dt>
        <dd v-html="inline(evidence.coreClaim)"></dd>
      </div>
      <div v-if="evidence.data" class="evidence-card__field">
        <dt><UIcon name="i-lucide-database" aria-hidden="true" />数据与对象</dt>
        <dd v-html="inline(evidence.data)"></dd>
      </div>
      <div v-if="evidence.method" class="evidence-card__field">
        <dt><UIcon name="i-lucide-workflow" aria-hidden="true" />方法与流程</dt>
        <dd v-html="inline(evidence.method)"></dd>
      </div>
    </dl>

    <section v-if="evidence.keyResults && evidence.keyResults.length > 0" class="evidence-card__section">
      <header class="evidence-card__section-head">
        <h4><UIcon name="i-lucide-chart-column" aria-hidden="true" />关键结果</h4>
        <span class="evidence-card__count">{{ evidence.keyResults.length }} 条</span>
      </header>
      <ul class="evidence-card__results">
        <li v-for="(r, i) in evidence.keyResults" :key="i">
          <span class="evidence-card__result-mark" aria-hidden="true"></span>
          <div class="evidence-card__result-body">
            <span class="evidence-card__label" v-html="inline(r.label)"></span>
            <span class="evidence-card__value" v-html="inline(r.value)"></span>
            <span v-if="r.source" class="evidence-card__source" v-html="inline(r.source)"></span>
          </div>
        </li>
      </ul>
    </section>

    <div v-if="hasSideSections" class="evidence-card__columns">
      <section v-if="evidence.limitations && evidence.limitations.length > 0" class="evidence-card__note">
        <header class="evidence-card__section-head">
          <h4><UIcon name="i-lucide-triangle-exclamation-point" aria-hidden="true" />报告写明的局限</h4>
        </header>
        <ul class="evidence-card__list">
          <li v-for="(l, i) in evidence.limitations" :key="i" v-html="inline(l)"></li>
        </ul>
      </section>
      <section v-if="evidence.openQuestions && evidence.openQuestions.length > 0" class="evidence-card__note">
        <header class="evidence-card__section-head">
          <h4><UIcon name="i-lucide-lightbulb" aria-hidden="true" />未决问题</h4>
        </header>
        <ul class="evidence-card__list">
          <li v-for="(q, i) in evidence.openQuestions" :key="i" v-html="inline(q)"></li>
        </ul>
      </section>
    </div>

    <details v-if="evidence.metrics" class="evidence-card__metrics">
      <summary>
        <span><UIcon name="i-lucide-chart-column" aria-hidden="true" />程序重算的混淆矩阵指标</span>
        <UIcon name="i-lucide-chevron-down" class="evidence-card__metrics-chevron" aria-hidden="true" />
      </summary>
      <div class="evidence-card__metric-grid">
        <div>
          <span>总样本</span>
          <strong>{{ evidence.metrics.total }}</strong>
        </div>
        <div>
          <span>整体准确率</span>
          <strong>{{ pct(evidence.metrics.accuracy) }}</strong>
        </div>
        <div>
          <span>宏平均 F1</span>
          <strong>{{ evidence.metrics.macroF1.toFixed(3) }}</strong>
        </div>
        <div>
          <span>加权平均 F1</span>
          <strong>{{ evidence.metrics.weightedF1.toFixed(3) }}</strong>
        </div>
      </div>
      <ul class="evidence-card__class-list">
        <li v-for="c in evidence.metrics.classes" :key="c.index">
          <span class="evidence-card__class-name">{{ c.label }}</span>
          <span class="evidence-card__class-stat"><em>召回</em>{{ c.recall.toFixed(3) }}</span>
          <span class="evidence-card__class-stat"><em>精确</em>{{ c.precision.toFixed(3) }}</span>
          <span class="evidence-card__class-stat"><em>F1</em>{{ c.f1.toFixed(3) }}</span>
        </li>
      </ul>
    </details>
  </article>
</template>

<style scoped>
.evidence-card {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 20px;
  border: 1px solid var(--c-line);
  border-top: 2px solid var(--c-primary);
  border-radius: var(--r-md);
  background: var(--c-surface-2);
}

.evidence-card__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.evidence-card__identity {
  min-width: 0;
}

.evidence-card__eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 8px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.08em;
}

.evidence-card__eyebrow-icon {
  display: grid;
  width: 20px;
  height: 20px;
  place-items: center;
  border-radius: var(--r-xs);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-size: 13px;
}

.evidence-card__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.125rem;
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: -0.015em;
}

.evidence-card__origin {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
  margin: 6px 0 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.evidence-card__origin span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.evidence-card__profile {
  flex: none;
}

.evidence-card__missing {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--c-warning-line);
  border-radius: var(--r-sm);
  background: var(--c-warning-bg);
  color: var(--c-warning);
  font-size: var(--fs-small);
  line-height: 1.65;
}

.evidence-card__missing > .iconify {
  flex: none;
  margin-top: 3px;
  font-size: 15px;
}

.evidence-card__missing strong {
  margin-right: 6px;
  font-weight: 600;
}

.evidence-card__outline {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  padding: 10px 12px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
}

.evidence-card__outline-label {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.04em;
}

.evidence-card__outline-list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  margin: 0;
  padding: 0;
  counter-reset: outline;
}

.evidence-card__outline-list li {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  counter-increment: outline;
}

.evidence-card__outline-list li::before {
  content: counter(outline, decimal-leading-zero);
  color: var(--c-primary);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.evidence-card__outline-list li + li::after {
  content: "";
}

.evidence-card__outline-list li:not(:last-child) {
  margin-right: 4px;
}

.evidence-card__outline-list li:not(:last-child)::after {
  content: "→";
  margin-left: 4px;
  color: var(--c-ink-3);
}

.evidence-card__types {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.evidence-card__type {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface);
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
}

.evidence-card__type .iconify {
  color: var(--c-primary);
  font-size: 13px;
}

.evidence-card__fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 10px;
  margin: 0;
}

.evidence-card__field {
  padding: 11px 13px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
}

.evidence-card__field dt {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-bottom: 5px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.03em;
}

.evidence-card__field dt .iconify {
  color: var(--c-primary);
  font-size: 14px;
}

.evidence-card__field dd {
  margin: 0;
  color: var(--c-ink);
  font-size: var(--fs-small);
  line-height: 1.7;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.evidence-card__field dd :deep(.katex),
.evidence-card__label :deep(.katex),
.evidence-card__value :deep(.katex),
.evidence-card__source :deep(.katex) {
  font-size: 1em;
}

.evidence-card__section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 8px;
}

.evidence-card__section-head h4 {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: var(--c-ink-2);
  font-family: var(--font-sans);
  font-size: var(--fs-caption);
  font-weight: 600;
  letter-spacing: 0.01em;
}

.evidence-card__section-head h4 .iconify {
  color: var(--c-primary);
  font-size: 15px;
}

.evidence-card__count {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.evidence-card__results {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 8px;
}

.evidence-card__results > li {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
}

.evidence-card__result-mark {
  width: 2px;
  min-height: 18px;
  flex: none;
  align-self: stretch;
  background: var(--c-primary-line);
}

.evidence-card__result-body {
  min-width: 0;
}

.evidence-card__label {
  margin-right: 6px;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.evidence-card__value {
  color: var(--c-ink);
  font-family: var(--font-mono);
  font-size: var(--fs-small);
  font-weight: 500;
  overflow-wrap: anywhere;
}

.evidence-card__source {
  display: block;
  margin-top: 2px;
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  line-height: 1.6;
}

.evidence-card__columns {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 10px;
}

.evidence-card__note {
  padding: 12px 14px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
}

.evidence-card__note .evidence-card__section-head {
  margin-bottom: 6px;
}

.evidence-card__list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  line-height: 1.7;
}

.evidence-card__list > li {
  position: relative;
  padding-left: 12px;
}

.evidence-card__list > li::before {
  content: "";
  position: absolute;
  left: 0;
  top: 0.72em;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--c-primary-line);
}

.evidence-card__metrics {
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
}

.evidence-card__metrics summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 11px 13px;
  list-style: none;
  cursor: pointer;
}

.evidence-card__metrics summary::-webkit-details-marker {
  display: none;
}

.evidence-card__metrics summary > span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--c-primary);
  font-size: var(--fs-small);
  font-weight: 600;
}

.evidence-card__metrics-chevron {
  color: var(--c-ink-3);
  font-size: 15px;
  transition: transform var(--t-fast);
}

.evidence-card__metrics[open] .evidence-card__metrics-chevron {
  transform: rotate(180deg);
}

.evidence-card__metrics[open] summary {
  border-bottom: 1px solid var(--c-line);
}

.evidence-card__metrics[open] {
  padding-bottom: 12px;
}

.evidence-card__metric-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(110px, 1fr));
  gap: 8px;
  padding: 12px 13px 0;
}

.evidence-card__metric-grid > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 9px 10px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface-2);
}

.evidence-card__metric-grid span {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
}

.evidence-card__metric-grid strong {
  color: var(--c-primary-strong);
  font-family: var(--font-heading);
  font-size: 1.25rem;
  font-weight: 600;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}

.evidence-card__class-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin: 10px 13px 0;
}

.evidence-card__class-list li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
  padding-top: 6px;
  border-top: 1px solid var(--c-line);
  font-size: var(--fs-caption);
}

.evidence-card__class-name {
  min-width: 64px;
  color: var(--c-ink);
  font-weight: 600;
}

.evidence-card__class-stat {
  color: var(--c-ink);
  font-family: var(--font-mono);
  font-variant-numeric: tabular-nums;
}

.evidence-card__class-stat em {
  margin-right: 4px;
  color: var(--c-ink-3);
  font-family: var(--font-sans);
  font-style: normal;
}

@media (max-width: 640px) {
  .evidence-card {
    padding: 16px;
  }

  .evidence-card__fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
