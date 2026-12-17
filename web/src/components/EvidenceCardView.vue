<script setup lang="ts">
import type { EvidenceCard } from '../types'

defineProps<{ evidence: EvidenceCard }>()
</script>

<template>
  <div class="evidence-card">
    <header class="evidence-card__head">
      <div>
        <p class="evidence-card__eyebrow"><UIcon name="i-lucide-id-card" /> 证据卡</p>
        <h3 class="evidence-card__title">{{ evidence.title || '未命名报告' }}</h3>
      </div>
      <span class="tag tag--category">{{ evidence.profileLabel || '通用项目' }}</span>
    </header>

    <p v-if="evidence.missing && evidence.missing.length > 0" class="evidence-card__missing">
      待补充：{{ evidence.missing.join('；') }}
    </p>

    <div v-if="evidence.evidenceTypes && evidence.evidenceTypes.length > 0" class="evidence-card__types">
      <span v-for="t in evidence.evidenceTypes" :key="t.code" class="tag evidence-card__type">{{ t.label }}</span>
    </div>

    <dl class="evidence-card__fields">
      <template v-if="evidence.goal">
        <dt>目标</dt>
        <dd>{{ evidence.goal }}</dd>
      </template>
      <template v-if="evidence.coreClaim">
        <dt>核心声明</dt>
        <dd>{{ evidence.coreClaim }}</dd>
      </template>
      <template v-if="evidence.data">
        <dt>数据 / 对象</dt>
        <dd>{{ evidence.data }}</dd>
      </template>
      <template v-if="evidence.method">
        <dt>方法 / 流程</dt>
        <dd>{{ evidence.method }}</dd>
      </template>
    </dl>

    <section v-if="evidence.keyResults && evidence.keyResults.length > 0" class="evidence-card__section">
      <h4>关键结果</h4>
      <ul class="evidence-card__list">
        <li v-for="(r, i) in evidence.keyResults" :key="i">
          <span class="evidence-card__label">{{ r.label }}</span>
          <span class="evidence-card__value">{{ r.value }}</span>
          <span v-if="r.source" class="evidence-card__source">（{{ r.source }}）</span>
        </li>
      </ul>
    </section>

    <section v-if="evidence.limitations && evidence.limitations.length > 0" class="evidence-card__section">
      <h4>报告写明的局限</h4>
      <ul class="evidence-card__list">
        <li v-for="(l, i) in evidence.limitations" :key="i">{{ l }}</li>
      </ul>
    </section>

    <section v-if="evidence.openQuestions && evidence.openQuestions.length > 0" class="evidence-card__section">
      <h4>未决问题</h4>
      <ul class="evidence-card__list">
        <li v-for="(q, i) in evidence.openQuestions" :key="i">{{ q }}</li>
      </ul>
    </section>

    <details v-if="evidence.metrics" class="evidence-card__details">
      <summary><UIcon name="i-lucide-chart-column" /> 程序重算的混淆矩阵指标</summary>
      <p class="evidence-card__metrics">
        总样本 {{ evidence.metrics.total }}，准确率 {{ (evidence.metrics.accuracy * 100).toFixed(1) }}%，宏平均 F1
        {{ evidence.metrics.macroF1.toFixed(3) }}
      </p>
      <ul class="evidence-card__list">
        <li v-for="c in evidence.metrics.classes" :key="c.index">
          {{ c.label }}：召回 {{ c.recall.toFixed(3) }} / 精确 {{ c.precision.toFixed(3) }} / F1 {{ c.f1.toFixed(3) }}
        </li>
      </ul>
    </details>

    <p v-if="evidence.sourceName" class="evidence-card__foot">
      来源文件：{{ evidence.sourceName }} · {{ evidence.reportChars }} 字符
    </p>
  </div>
</template>

<style scoped>
.evidence-card {
  display: grid;
  gap: 12px;
}
.evidence-card__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}
.evidence-card__eyebrow {
  display: flex;
  align-items: center;
  gap: 4px;
  margin: 0 0 2px;
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: var(--ls-wide);
  color: var(--c-ink-3);
}
.evidence-card__title {
  margin: 0;
  font-family: var(--font-sans);
  font-size: var(--fs-lead);
  font-weight: 700;
  line-height: var(--lh-snug);
}
.evidence-card__missing {
  margin: 0;
  padding: 10px 12px;
  border: 1px solid var(--c-warning-line);
  border-radius: var(--r-sm);
  background: var(--c-warning-bg);
  color: var(--c-warning);
  font-size: var(--fs-small);
}
.evidence-card__types {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.evidence-card__type {
  background: var(--c-surface-2);
  color: var(--c-ink-2);
}
.evidence-card__fields {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px 10px;
  margin: 0;
  font-size: var(--fs-small);
}
.evidence-card__fields dt {
  color: var(--c-ink-3);
  white-space: nowrap;
}
.evidence-card__fields dd {
  margin: 0;
  color: var(--c-ink);
  white-space: pre-wrap;
}
.evidence-card__section h4 {
  margin: 0 0 6px;
  font-size: var(--fs-caption);
  font-weight: 700;
  color: var(--c-ink-2);
}
.evidence-card__list {
  margin: 0;
  padding-left: 18px;
  display: grid;
  gap: 3px;
  font-size: var(--fs-small);
  color: var(--c-ink-2);
}
.evidence-card__label {
  color: var(--c-ink);
  font-weight: var(--fw-medium);
  margin-right: 6px;
}
.evidence-card__value {
  font-family: var(--font-mono);
}
.evidence-card__source {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}
.evidence-card__details summary {
  cursor: pointer;
  font-size: var(--fs-small);
  font-weight: 600;
  color: var(--c-primary);
}
.evidence-card__metrics {
  margin: 6px 0;
  font-size: var(--fs-small);
  color: var(--c-ink);
}
.evidence-card__foot {
  margin: 0;
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  color: var(--c-ink-3);
}
</style>
