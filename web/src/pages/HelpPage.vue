<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { appState, ensureMeta } from '../state'
import ModeBadge from '../components/ModeBadge.vue'
import AlertBox from '../components/AlertBox.vue'

const meta = computed(() => appState.meta)

interface HelpSection {
  id: string
  label: string
  icon: string
}

const sections: HelpSection[] = [
  { id: 'quick-start', label: '快速上手', icon: 'i-lucide-lightbulb' },
  { id: 'workflow', label: '一轮学习流程', icon: 'i-lucide-workflow' },
  { id: 'formats', label: '支持的文件', icon: 'i-lucide-layers' },
  { id: 'mode', label: '运行模式与数据', icon: 'i-lucide-activity' },
  { id: 'boundaries', label: '能力与边界', icon: 'i-lucide-shield-check' },
  { id: 'faq', label: '常见问题', icon: 'i-lucide-message-square-text' },
]

const quickSteps = [
  {
    icon: 'i-lucide-upload',
    title: '上传报告',
    desc: '进入上传材料页，选择实验报告文件；上传前先去掉姓名、学号等个人信息。',
  },
  {
    icon: 'i-lucide-badge-check',
    title: '确认证据卡',
    desc: '核对解析出的证据卡与默认折叠的报告正文，确认后进入对话。',
  },
  {
    icon: 'i-lucide-search-check',
    title: '写下自己的理解',
    desc: '在首条回复里说明你对报告结果的判断与依据，系统给出诊断与追问。',
  },
  {
    icon: 'i-lucide-check',
    title: '完成一轮学习',
    desc: '按需获取提示、提交修正解释、完成迁移测试，最后查看学习摘要。',
  },
]

const fallbackSteps = [
  { key: 'submit', title: '提交材料' },
  { key: 'diagnosis', title: '学习诊断' },
  { key: 'tutoring', title: '分层辅导' },
  { key: 'transfer', title: '迁移测试' },
  { key: 'report', title: '学习反馈' },
]

const stepDetails: Record<string, { icon: string; desc: string }> = {
  submit: {
    icon: 'i-lucide-file-up',
    desc: '上传实验报告文件，系统解析成通用证据卡并显示报告正文预览。',
  },
  diagnosis: {
    icon: 'i-lucide-search-check',
    desc: '在对话里写下自己的实验解释，查看诊断卡、逐条主张与证据边界。',
  },
  tutoring: {
    icon: 'i-lucide-message-square-text',
    desc: '按需获取三级提示，提交修正后的解释并查看反馈；提示只给方向，不提前给答案。',
  },
  transfer: {
    icon: 'i-lucide-repeat-2',
    desc: '换一个新情境独立作答，提交后再查看逐维评分与参考答案。',
  },
  report: {
    icon: 'i-lucide-clipboard-check',
    desc: '生成结构化学习反馈，可导出 Markdown / TXT 供回顾，教师视图可做人工复核。',
  },
}

const steps = computed(() => meta.value?.steps?.length ? meta.value.steps : fallbackSteps)

function stepDetail(key: string): { icon: string; desc: string } {
  return stepDetails[key] ?? { icon: 'i-lucide-circle-dot', desc: '' }
}

const formats = [
  {
    icon: 'i-lucide-file-text',
    title: 'PDF / Word / 图片',
    tag: 'MinerU',
    desc: '由外部 MinerU 解析服务转换为 Markdown；未启用解析服务时无法解析此类文件。',
  },
  {
    icon: 'i-lucide-code',
    title: 'Markdown / TXT',
    tag: '本地解析',
    desc: '本地读取正文，支持 Markdown 标题、列表、表格与行内公式排版。',
  },
  {
    icon: 'i-lucide-sigma',
    title: 'LaTeX（.tex）',
    tag: '本地解析',
    desc: '提取章节、列表、表格与公式，公式使用 KaTeX 渲染；正文默认折叠。',
  },
  {
    icon: 'i-lucide-book-open-text',
    title: 'IPYNB / DOCX',
    tag: '本地解析',
    desc: '本地读取 Notebook 单元格与 Word 正文，不执行其中的代码。',
  },
]

const capabilities = [
  '引用你上传的报告正文与证据卡内容做诊断',
  '由程序重算混淆矩阵、逐类召回率、精确率与 F1',
  '提供三级提示、修正反馈与迁移测试逐维评分',
  '保存学习记录，教师视图支持人工复核与统计',
]

const boundaries = [
  '不执行你上传的实验代码或 Notebook',
  '不补出你未提供的实验结果与数值',
  '未配置模型密钥时，全部由内置规则完成',
  '不收集姓名、学号等个人信息',
]

const faqs = [
  {
    q: '报告正文为什么默认折叠？',
    a: '证据卡已经提炼了目标、数据、方法与关键结果，默认先看证据卡；需要核对原文时点击「解析出的报告正文」展开，公式、表格和标题会按排版显示。',
  },
  {
    q: '上传前需要注意什么？',
    a: '请先自行去掉姓名、学号、班级等个人信息。当前上传页只接收文件，不再提供粘贴正文入口。',
  },
  {
    q: '没有配置大模型 API Key 可以用吗？',
    a: '可以。未检测到 API Key 时，系统按规则模板模式运行，诊断、提示、迁移测试与学习反馈均可完整使用。',
  },
  {
    q: '数据保存在哪里，如何删除？',
    a: '学习记录保存在本机服务端 SQLite 数据库中。进入「学习记录」页可以删除单条记录，也可以清空全部记录。',
  },
]

const activeSection = ref('quick-start')
let observer: IntersectionObserver | null = null

function selectSection(id: string): void {
  activeSection.value = id
}

function setupObserver(): void {
  if (typeof IntersectionObserver === 'undefined') return
  observer = new IntersectionObserver(
    (entries) => {
      const visible = entries
        .filter((entry) => entry.isIntersecting)
        .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
      if (visible[0]?.target.id) activeSection.value = (visible[0].target as HTMLElement).id
    },
    { rootMargin: '-96px 0px -66% 0px', threshold: 0 },
  )
  sections.forEach((section) => {
    const el = document.getElementById(section.id)
    if (el) observer?.observe(el)
  })
}

onMounted(async () => {
  void ensureMeta()
  await nextTick()
  setupObserver()
})

onBeforeUnmount(() => {
  observer?.disconnect()
})
</script>

<template>
  <div class="page help-page">
    <header class="help-hero">
      <div class="help-hero__main">
        <p class="help-eyebrow">
          <span class="help-eyebrow__icon"><UIcon name="i-lucide-book-open" aria-hidden="true" /></span>
          HELP CENTER · 使用说明
        </p>
        <h1 class="help-title">使用说明</h1>
        <p class="help-lead">
          从上传报告到完成一轮学习，快速了解流程、支持的文件格式与系统边界。
        </p>
        <div class="help-hero__actions">
          <UButton to="/app" color="primary" size="lg" icon="i-lucide-upload">开始上传报告</UButton>
          <UButton to="/app?demo=1" color="neutral" variant="outline" size="lg" icon="i-lucide-circle-play">
            体验演示模式
          </UButton>
          <UButton to="/records" color="neutral" variant="ghost" size="lg" icon="i-lucide-clipboard-list">
            查看学习记录
          </UButton>
        </div>
      </div>
      <aside class="help-status" aria-label="当前运行模式">
        <p class="help-status__label">当前运行模式</p>
        <ModeBadge v-if="meta" :mode="meta.mode" />
        <p v-if="meta" class="help-status__notice">{{ meta.mode.notice }}</p>
        <p v-else-if="appState.metaError" class="help-status__notice">无法获取运行模式：{{ appState.metaError }}</p>
        <p v-else class="help-status__notice">正在获取运行模式…</p>
      </aside>
    </header>

    <div class="help-layout">
      <aside class="help-toc" aria-label="本页目录">
        <p class="help-toc__title">本页内容</p>
        <nav class="help-toc__nav">
          <a
            v-for="section in sections"
            :key="section.id"
            :href="`#${section.id}`"
            class="help-toc__link"
            :class="{ 'is-active': activeSection === section.id }"
            @click="selectSection(section.id)"
          >
            <UIcon :name="section.icon" aria-hidden="true" />
            {{ section.label }}
          </a>
        </nav>
      </aside>

      <div class="help-content">
        <section id="quick-start" class="help-section" aria-labelledby="help-quick-title">
          <header class="help-section__head">
            <span class="help-section__icon"><UIcon name="i-lucide-lightbulb" aria-hidden="true" /></span>
            <div>
              <h2 id="help-quick-title" class="help-section__title">快速上手</h2>
              <p class="help-section__desc">四步走完第一轮；也可以直接点「体验演示模式」，用内置演示 PDF 先看一遍完整流程。</p>
            </div>
          </header>
          <div class="quick-grid">
            <article v-for="(item, i) in quickSteps" :key="item.title" class="quick-card">
              <div class="quick-card__top">
                <span class="quick-card__num">{{ String(i + 1).padStart(2, '0') }}</span>
                <span class="quick-card__icon"><UIcon :name="item.icon" aria-hidden="true" /></span>
              </div>
              <h3 class="quick-card__title">{{ item.title }}</h3>
              <p class="quick-card__desc">{{ item.desc }}</p>
            </article>
          </div>
        </section>

        <section id="workflow" class="help-section" aria-labelledby="help-workflow-title">
          <header class="help-section__head">
            <span class="help-section__icon"><UIcon name="i-lucide-workflow" aria-hidden="true" /></span>
            <div>
              <h2 id="help-workflow-title" class="help-section__title">一轮完整的学习流程</h2>
              <p class="help-section__desc">从材料解析到学习反馈，整个流程的步骤与产出都保持可核对。</p>
            </div>
          </header>
          <ol class="help-timeline">
            <li v-for="(step, i) in steps" :key="step.key" class="help-timeline__item">
              <span class="help-timeline__marker" aria-hidden="true">
                <UIcon :name="stepDetail(step.key).icon" />
              </span>
              <div class="help-timeline__body">
                <div class="help-timeline__head">
                  <span class="help-timeline__num">{{ String(i + 1).padStart(2, '0') }}</span>
                  <h3 class="help-timeline__title">{{ step.title }}</h3>
                </div>
                <p class="help-timeline__desc">{{ stepDetail(step.key).desc }}</p>
              </div>
            </li>
          </ol>
        </section>

        <section id="formats" class="help-section" aria-labelledby="help-formats-title">
          <header class="help-section__head">
            <span class="help-section__icon"><UIcon name="i-lucide-layers" aria-hidden="true" /></span>
            <div>
              <h2 id="help-formats-title" class="help-section__title">支持的文件</h2>
              <p class="help-section__desc">PDF、Word、图片走外部 MinerU 解析，其余文本与文档类格式在本地解析。</p>
            </div>
          </header>
          <div class="format-grid">
            <article v-for="item in formats" :key="item.title" class="format-card">
              <div class="format-card__head">
                <span class="format-card__title">
                  <UIcon :name="item.icon" aria-hidden="true" />
                  {{ item.title }}
                </span>
                <span class="format-card__tag">{{ item.tag }}</span>
              </div>
              <p class="format-card__desc">{{ item.desc }}</p>
            </article>
          </div>
          <AlertBox kind="warning" title="上传前请脱敏">
            PDF、Word、图片、Markdown、LaTeX（.tex）、TXT、IPYNB、DOCX 都可上传；上传前请自行去掉姓名、学号等个人信息。
          </AlertBox>
        </section>

        <section id="mode" class="help-section" aria-labelledby="help-mode-title">
          <header class="help-section__head">
            <span class="help-section__icon"><UIcon name="i-lucide-activity" aria-hidden="true" /></span>
            <div>
              <h2 id="help-mode-title" class="help-section__title">运行模式与数据</h2>
              <p class="help-section__desc">界面会如实标注当前模式、是否调用过模型以及数据保存位置。</p>
            </div>
          </header>
          <div class="mode-panel">
            <div class="mode-panel__head">
              <div>
                <p class="mode-panel__label">当前模式</p>
                <p v-if="meta" class="mode-panel__notice">{{ meta.mode.notice }}</p>
                <p v-else class="mode-panel__notice">正在获取运行模式…</p>
              </div>
              <ModeBadge v-if="meta" :mode="meta.mode" />
            </div>
            <dl class="mode-panel__facts">
              <div>
                <dt>存储位置</dt>
                <dd>{{ meta?.storage.location ?? '服务端 SQLite（默认 data/knowbr.db）' }}</dd>
              </div>
              <div>
                <dt>数据类型</dt>
                <dd>学习记录与材料解析结果，只用于演示与教学回顾</dd>
              </div>
            </dl>
          </div>
          <AlertBox v-if="meta" kind="info" title="数据保存">
            {{ meta.storage.note }} 可在「学习记录」页删除单条记录或清空全部记录。
          </AlertBox>
        </section>

        <section id="boundaries" class="help-section" aria-labelledby="help-boundaries-title">
          <header class="help-section__head">
            <span class="help-section__icon"><UIcon name="i-lucide-shield-check" aria-hidden="true" /></span>
            <div>
              <h2 id="help-boundaries-title" class="help-section__title">能力与边界</h2>
              <p class="help-section__desc">系统能做什么、不会做什么，在使用前先说明清楚。</p>
            </div>
          </header>
          <div class="boundary-grid">
            <div class="boundary-panel">
              <p class="boundary-panel__title">
                <UIcon name="i-lucide-check" aria-hidden="true" />
                系统会做
              </p>
              <ul class="boundary-list">
                <li v-for="item in capabilities" :key="item">
                  <UIcon name="i-lucide-check" aria-hidden="true" />
                  {{ item }}
                </li>
              </ul>
            </div>
            <div class="boundary-panel boundary-panel--muted">
              <p class="boundary-panel__title">
                <UIcon name="i-lucide-x" aria-hidden="true" />
                使用边界
              </p>
              <ul class="boundary-list">
                <li v-for="item in boundaries" :key="item">
                  <UIcon name="i-lucide-x" aria-hidden="true" />
                  {{ item }}
                </li>
              </ul>
            </div>
          </div>
        </section>

        <section id="faq" class="help-section" aria-labelledby="help-faq-title">
          <header class="help-section__head">
            <span class="help-section__icon"><UIcon name="i-lucide-message-square-text" aria-hidden="true" /></span>
            <div>
              <h2 id="help-faq-title" class="help-section__title">常见问题</h2>
              <p class="help-section__desc">使用过程中最常遇到的几个问题。</p>
            </div>
          </header>
          <div class="faq-list">
            <details v-for="item in faqs" :key="item.q" class="faq-item">
              <summary class="faq-item__summary">
                <span>{{ item.q }}</span>
                <UIcon name="i-lucide-chevron-down" class="faq-item__chevron" aria-hidden="true" />
              </summary>
              <p class="faq-item__answer">{{ item.a }}</p>
            </details>
          </div>
        </section>
      </div>
    </div>

    <section class="help-cta" aria-labelledby="help-cta-title">
      <div>
        <h2 id="help-cta-title" class="help-cta__title">从一份实验报告开始</h2>
        <p class="help-cta__desc">上传报告，系统会先整理证据卡，再陪你走完诊断、辅导与迁移测试。</p>
      </div>
      <div class="help-cta__actions">
        <UButton to="/app" color="primary" size="lg" icon="i-lucide-upload">上传报告</UButton>
        <UButton to="/records" color="neutral" variant="outline" size="lg" icon="i-lucide-clipboard-list">
          学习记录
        </UButton>
      </div>
    </section>
  </div>
</template>

<style scoped>
.help-page {
  max-width: 1120px;
  padding-bottom: var(--sp-10);
}

.help-hero {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 280px;
  gap: 32px;
  align-items: start;
  margin-top: 28px;
  padding: 32px;
  border: 1px solid var(--c-line);
  border-top: 2px solid var(--c-primary);
  border-radius: var(--r-md);
  background: var(--c-surface);
}

.help-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.06em;
}

.help-eyebrow__icon {
  display: grid;
  width: 22px;
  height: 22px;
  place-items: center;
  border: 1px solid var(--c-primary-line);
  border-radius: var(--r-xs);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-size: 14px;
}

.help-title {
  margin: 12px 0 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 2.25rem;
  font-weight: 600;
  line-height: 1.15;
  letter-spacing: -0.03em;
}

.help-lead {
  max-width: 58ch;
  margin: 12px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-lead);
  line-height: 1.7;
}

.help-hero__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 24px;
}

.help-status {
  padding: 16px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.help-status__label {
  margin: 0 0 10px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.06em;
}

.help-status__notice {
  margin: 10px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  line-height: 1.7;
}

.help-layout {
  display: grid;
  grid-template-columns: 200px minmax(0, 1fr);
  gap: 32px;
  align-items: start;
  margin-top: 28px;
}

.help-toc {
  position: sticky;
  top: 88px;
}

.help-toc__title {
  margin: 0 0 10px 10px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.06em;
}

.help-toc__nav {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.help-toc__link {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border-radius: var(--r-sm);
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  font-weight: 500;
  transition: background var(--t-fast), color var(--t-fast);
}

.help-toc__link .iconify {
  flex: none;
  color: var(--c-ink-3);
  font-size: 15px;
}

.help-toc__link:hover {
  background: var(--c-surface-2);
  color: var(--c-ink);
  text-decoration: none;
}

.help-toc__link.is-active {
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  box-shadow: inset 2px 0 0 var(--c-primary);
  font-weight: 600;
}

.help-toc__link.is-active .iconify {
  color: var(--c-primary);
}

.help-content {
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-width: 0;
}

.help-section {
  padding: 24px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-md);
  background: var(--c-surface);
  scroll-margin-top: 88px;
}

.help-section__head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: 18px;
}

.help-section__icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  color: var(--c-primary);
  font-size: 16px;
}

.help-section__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1rem;
  font-weight: 600;
  letter-spacing: -0.01em;
}

.help-section__desc {
  margin: 4px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-small);
  line-height: 1.65;
}

.quick-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.quick-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  transition: border-color var(--t-fast), background var(--t-fast);
}

.quick-card:hover {
  border-color: var(--c-primary-line);
  background: var(--c-surface);
}

.quick-card__top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.quick-card__num {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.quick-card__icon {
  display: grid;
  width: 26px;
  height: 26px;
  place-items: center;
  border-radius: var(--r-xs);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-size: 15px;
}

.quick-card__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: var(--fs-small);
  font-weight: 600;
}

.quick-card__desc {
  margin: 0;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.7;
}

.help-timeline {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
}

.help-timeline__item {
  position: relative;
  display: grid;
  grid-template-columns: 32px minmax(0, 1fr);
  gap: 14px;
  padding-bottom: 20px;
}

.help-timeline__item::before {
  content: "";
  position: absolute;
  left: 15px;
  top: 34px;
  bottom: 0;
  width: 1px;
  background: var(--c-line);
}

.help-timeline__item:last-child {
  padding-bottom: 0;
}

.help-timeline__item:last-child::before {
  display: none;
}

.help-timeline__marker {
  display: grid;
  width: 32px;
  height: 32px;
  place-items: center;
  border: 1px solid var(--c-primary-line);
  border-radius: var(--r-sm);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-size: 16px;
}

.help-timeline__head {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.help-timeline__num {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.help-timeline__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: var(--fs-small);
  font-weight: 600;
}

.help-timeline__desc {
  margin: 4px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.7;
}

.format-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 14px;
}

.format-card {
  padding: 14px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.format-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.format-card__title {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
}

.format-card__title .iconify {
  color: var(--c-primary);
  font-size: 16px;
}

.format-card__tag {
  flex: none;
  padding: 2px 6px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.format-card__desc {
  margin: 8px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.65;
}

.mode-panel {
  margin-bottom: 14px;
  padding: 16px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.mode-panel__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.mode-panel__label {
  margin: 0 0 4px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.04em;
}

.mode-panel__notice {
  margin: 0;
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  line-height: 1.7;
}

.mode-panel__facts {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin: 14px 0 0;
  padding-top: 14px;
  border-top: 1px solid var(--c-line);
}

.mode-panel__facts dt {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.mode-panel__facts dd {
  margin: 4px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.65;
}

.boundary-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.boundary-panel {
  padding: 16px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.boundary-panel--muted {
  background: var(--c-surface);
}

.boundary-panel__title {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 0 10px;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
}

.boundary-panel__title .iconify {
  color: var(--c-success);
  font-size: 16px;
}

.boundary-panel--muted .boundary-panel__title .iconify {
  color: var(--c-ink-3);
}

.boundary-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
}

.boundary-list li {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.65;
}

.boundary-list li .iconify {
  flex: none;
  margin-top: 2px;
  color: var(--c-success);
  font-size: 14px;
}

.boundary-panel--muted .boundary-list li .iconify {
  color: var(--c-ink-3);
}

.faq-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.faq-item {
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.faq-item__summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 500;
  list-style: none;
  cursor: pointer;
}

.faq-item__summary::-webkit-details-marker {
  display: none;
}

.faq-item__summary:hover {
  background: var(--c-surface);
}

.faq-item__chevron {
  flex: none;
  color: var(--c-ink-3);
  font-size: 15px;
  transition: transform var(--t-fast);
}

.faq-item[open] .faq-item__chevron {
  transform: rotate(180deg);
}

.faq-item[open] .faq-item__summary {
  border-bottom: 1px solid var(--c-line);
}

.faq-item__answer {
  margin: 0;
  padding: 12px 14px 14px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.75;
}

.help-cta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  margin-top: 24px;
  padding: 24px 28px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-md);
  background: var(--c-surface);
}

.help-cta__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.125rem;
  font-weight: 600;
}

.help-cta__desc {
  margin: 6px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  line-height: 1.65;
}

.help-cta__actions {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  gap: 8px;
}

@media (max-width: 1024px) {
  .help-hero {
    grid-template-columns: minmax(0, 1fr) 250px;
    gap: 24px;
  }

  .help-layout {
    grid-template-columns: 176px minmax(0, 1fr);
    gap: 24px;
  }
}

@media (max-width: 860px) {
  .help-hero {
    grid-template-columns: minmax(0, 1fr);
    padding: 24px;
  }

  .help-status {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
  }

  .help-status__label {
    margin: 0;
  }

  .help-status__notice {
    flex-basis: 100%;
    margin-top: 0;
  }

  .help-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 16px;
  }

  .help-toc {
    position: static;
    border: 1px solid var(--c-line);
    border-radius: var(--r-sm);
    padding: 10px;
    background: var(--c-surface);
  }

  .help-toc__title {
    margin: 0 0 8px 4px;
  }

  .help-toc__nav {
    flex-direction: row;
    flex-wrap: wrap;
    gap: 4px;
  }

  .help-toc__link {
    flex: none;
    white-space: nowrap;
    padding: 6px 8px;
  }

  .help-toc__link.is-active {
    box-shadow: none;
  }
}

@media (max-width: 640px) {
  .help-title {
    font-size: 1.75rem;
  }

  .help-lead {
    font-size: var(--fs-body);
  }

  .help-section {
    padding: 18px;
  }

  .quick-grid,
  .format-grid,
  .boundary-grid,
  .mode-panel__facts {
    grid-template-columns: minmax(0, 1fr);
  }

  .help-cta {
    flex-direction: column;
    align-items: flex-start;
    padding: 20px;
  }

  .help-cta__actions {
    width: 100%;
  }
}
</style>
