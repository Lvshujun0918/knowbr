<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { appState, ensureMeta } from '../state'
import { vReveal } from '../directives/reveal'
import ModeBadge from '../components/ModeBadge.vue'

const meta = computed(() => appState.meta)

const stepIcons: Record<string, string> = {
  submit: 'i-lucide-file-up',
  diagnosis: 'i-lucide-search-check',
  tutoring: 'i-lucide-message-square-text',
  transfer: 'i-lucide-repeat-2',
  report: 'i-lucide-clipboard-check',
}

const stepDescs: Record<string, string> = {
  submit: '上传报告，系统先解析成证据卡。',
  diagnosis: '核对证据完备性，把解释拆成逐条主张。',
  tutoring: '按需获取三级提示，提交修正后的解释。',
  transfer: '换新情境独立作答，再看评分与参考。',
  report: '生成学习反馈摘要，支持导出与教师复核。',
}

function stepIcon(key: string): string {
  return stepIcons[key] ?? 'i-lucide-circle-dot'
}

function stepDesc(key: string): string {
  return stepDescs[key] ?? ''
}

const features = [
  {
    icon: 'i-lucide-stethoscope',
    title: '逐条主张诊断',
    desc: '把学生的解释拆成一条条主张，分别说明判断、理由、证据边界与下一步追问。',
  },
  {
    icon: 'i-lucide-layers',
    title: '三级分层提示',
    desc: '先给观察方向，再讲概念，最后才给局部示例；答案不提前给。',
  },
  {
    icon: 'i-lucide-repeat-2',
    title: '新情境迁移测试',
    desc: '换一个新情境出题，先独立作答，再查看逐维评分与参考答案。',
  },
  {
    icon: 'i-lucide-chart-column',
    title: '程序重算指标',
    desc: '混淆矩阵与逐类召回率、精确率、F1 由程序计算，不交给大模型。',
  },
  {
    icon: 'i-lucide-messages-square',
    title: '对话式学习记录',
    desc: '报告原文与证据卡留在左侧，诊断、提示和修正沿时间线展开。',
  },
  {
    icon: 'i-lucide-graduation-cap',
    title: '教师复核视图',
    desc: '查看教师摘要、共性问题、迁移题去重与运行质量，记录人工复核结论。',
  },
]

const titleParts = computed(() => {
  const raw = meta.value?.productName ?? '知行桥 · 人工智能基础课程教学衔接智能体'
  const [brand = '知行桥', ...rest] = raw.split('·').map((part) => part.trim())
  return { brand, sub: rest.join(' · ') }
})

type PreviewKey = 'evidence' | 'claims' | 'hints'
const activePreview = ref<PreviewKey>('evidence')
const previewTabs: { key: PreviewKey; label: string; icon: string }[] = [
  { key: 'evidence', label: '证据卡', icon: 'i-lucide-id-card' },
  { key: 'claims', label: '主张诊断', icon: 'i-lucide-list-tree' },
  { key: 'hints', label: '三级提示', icon: 'i-lucide-lightbulb' },
]
const previewOrder: PreviewKey[] = ['evidence', 'claims', 'hints']
/** 与 .preview-window 的 --preview-cycle-duration 保持一致。 */
const PREVIEW_INTERVAL = 5200

const motionQuery =
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-reduced-motion: reduce)')
    : null
const prefersReducedMotion = ref(motionQuery?.matches ?? false)
const previewUserPaused = ref(false)
const previewHovered = ref(false)
const previewFocused = ref(false)
const previewDocumentHidden = ref(
  typeof document !== 'undefined' && document.visibilityState === 'hidden',
)
const previewCycleToken = ref(0)

let previewTimer: number | undefined
let previewStartedAt = 0
let previewRemaining = PREVIEW_INTERVAL

const previewCycleActive = computed(
  () =>
    !prefersReducedMotion.value &&
    !previewUserPaused.value &&
    !previewHovered.value &&
    !previewFocused.value &&
    !previewDocumentHidden.value,
)

function clearPreviewTimer(): void {
  if (previewTimer === undefined) return
  window.clearTimeout(previewTimer)
  previewTimer = undefined
}

function stopPreviewTimer(): void {
  if (previewTimer === undefined) return
  previewRemaining = Math.max(0, previewRemaining - (Date.now() - previewStartedAt))
  clearPreviewTimer()
}

function startPreviewTimer(): void {
  clearPreviewTimer()
  if (!previewCycleActive.value) return
  previewStartedAt = Date.now()
  previewTimer = window.setTimeout(advancePreview, Math.max(120, previewRemaining))
}

function advancePreview(): void {
  const current = previewOrder.indexOf(activePreview.value)
  activePreview.value = previewOrder[(current + 1) % previewOrder.length] ?? 'evidence'
  previewCycleToken.value += 1
  previewRemaining = PREVIEW_INTERVAL
  startPreviewTimer()
}

function selectPreview(key: PreviewKey): void {
  activePreview.value = key
  previewCycleToken.value += 1
  previewRemaining = PREVIEW_INTERVAL
  clearPreviewTimer()
  startPreviewTimer()
}

function togglePreviewCycle(): void {
  previewUserPaused.value = !previewUserPaused.value
  if (!previewUserPaused.value) previewHovered.value = false
}

function onPreviewMouseEnter(): void {
  previewHovered.value = true
}

function onPreviewMouseLeave(): void {
  previewHovered.value = false
}

function onPreviewFocusIn(event: FocusEvent): void {
  const target = event.target
  if (!(target instanceof HTMLElement)) return
  const isCycleToggle = target.closest('.preview-cycle-toggle') !== null
  previewFocused.value = !isCycleToggle && target.matches(':focus-visible')
}

function onPreviewFocusOut(event: FocusEvent): void {
  const next = event.relatedTarget
  if (
    next instanceof Node &&
    event.currentTarget instanceof Node &&
    event.currentTarget.contains(next)
  ) {
    return
  }
  previewFocused.value = false
}

function onVisibilityChange(): void {
  previewDocumentHidden.value = document.visibilityState === 'hidden'
}

function onMotionPreferenceChange(event: MediaQueryListEvent): void {
  prefersReducedMotion.value = event.matches
}

watch(previewCycleActive, (active) => {
  if (active) startPreviewTimer()
  else stopPreviewTimer()
})

onMounted(() => {
  void ensureMeta()
  document.addEventListener('visibilitychange', onVisibilityChange)
  motionQuery?.addEventListener('change', onMotionPreferenceChange)
  if (previewCycleActive.value) startPreviewTimer()
})

onBeforeUnmount(() => {
  clearPreviewTimer()
  document.removeEventListener('visibilitychange', onVisibilityChange)
  motionQuery?.removeEventListener('change', onMotionPreferenceChange)
})
</script>

<template>
  <div class="page page--home">
    <section class="hero">
      <div class="hero__main">
        <p class="hero__pill">
          <UIcon name="i-lucide-graduation-cap" aria-hidden="true" />
          {{ meta?.course ?? '《人工智能基础（A）》' }}
        </p>
        <h1 class="hero__title">
          <span class="hero__title-line">
            <span class="hero__title-brand">{{ titleParts.brand }}</span>
          </span>
          <span v-if="titleParts.sub" class="hero__title-line">
            <span class="hero__title-accent">{{ titleParts.sub }}</span>
          </span>
        </h1>
        <p class="hero__tagline">
          {{ meta?.tagline ?? '先看学生提交的实验材料找问题，逐级给提示，再用一道新情境题看是否真的弄懂。' }}
        </p>
        <div class="hero__actions">
          <UButton to="/app" color="primary" size="xl" icon="i-lucide-upload">
            上传报告，开始学习诊断
          </UButton>
          <UButton to="/app?demo=1" color="neutral" variant="outline" size="xl" icon="i-lucide-circle-play">
            体验演示模式
          </UButton>
        </div>
        <div class="hero__links">
          <UButton to="/records" color="neutral" variant="ghost" size="sm" icon="i-lucide-clipboard-list">
            查看学习记录
          </UButton>
          <UButton to="/teacher" color="neutral" variant="ghost" size="sm" icon="i-lucide-graduation-cap">
            教师视图
          </UButton>
          <UButton to="/help" color="neutral" variant="ghost" size="sm" icon="i-lucide-book-open">
            使用说明
          </UButton>
        </div>
      </div>

      <aside class="hero__preview" aria-label="诊断工作台预览">
        <div
          class="preview-window"
          :class="{
            'is-cycling': !prefersReducedMotion,
            'is-cycle-paused': !previewCycleActive,
          }"
          @mouseenter="onPreviewMouseEnter"
          @mouseleave="onPreviewMouseLeave"
          @focusin="onPreviewFocusIn"
          @focusout="onPreviewFocusOut"
        >
          <div class="preview-window__bar">
            <span class="preview-dots" aria-hidden="true"><i></i><i></i><i></i></span>
            <span class="preview-title">诊断工作台 · 示例预览</span>
            <span class="preview-badge">
              <ModeBadge v-if="meta" :mode="meta.mode" />
            </span>
            <button
              v-if="!prefersReducedMotion"
              type="button"
              class="preview-cycle-toggle"
              :aria-label="previewUserPaused ? '继续自动轮播' : '暂停自动轮播'"
              :title="previewUserPaused ? '继续自动轮播' : '暂停自动轮播'"
              @click="togglePreviewCycle"
            >
              <UIcon :name="previewUserPaused ? 'i-lucide-play' : 'i-lucide-pause'" aria-hidden="true" />
            </button>
          </div>
          <div class="preview-tabs" role="tablist" aria-label="预览内容切换">
            <button
              v-for="tab in previewTabs"
              :key="tab.key"
              type="button"
              role="tab"
              class="preview-tab"
              :class="{ 'is-active': activePreview === tab.key }"
              :aria-selected="activePreview === tab.key"
              @click="selectPreview(tab.key)"
            >
              <UIcon :name="tab.icon" aria-hidden="true" />
              {{ tab.label }}
              <span
                v-if="tab.key === activePreview && !prefersReducedMotion"
                :key="previewCycleToken"
                class="preview-tab__progress"
                aria-hidden="true"
              />
            </button>
          </div>
          <div class="preview-body" role="tabpanel" aria-live="polite">
            <Transition name="preview-switch" mode="out-in">
              <div v-if="activePreview === 'evidence'" key="evidence" class="preview-pane">
                <div class="preview-card">
                  <div class="preview-card__head">
                    <span class="tag tag--category">证据卡</span>
                    <span class="preview-mono">云图分类实验报告</span>
                  </div>
                  <dl class="preview-kv">
                    <div>
                      <dt>数据</dt>
                      <dd>类别 A 900 · 类别 B 90 · 类别 C 10</dd>
                    </div>
                    <div>
                      <dt>矩阵</dt>
                      <dd>900 0 0 / 90 0 0 / 10 0 0</dd>
                    </div>
                    <div>
                      <dt>声明</dt>
                      <dd>准确率 0.90，模型可以直接交付使用。</dd>
                    </div>
                  </dl>
                  <p class="preview-note">
                    <UIcon name="i-lucide-chart-column" aria-hidden="true" />
                    总样本 1000 · 准确率 90.0% · 宏平均 F1 0.316
                  </p>
                </div>
              </div>

              <div v-else-if="activePreview === 'claims'" key="claims" class="preview-pane">
                <ul class="preview-claims">
                  <li>
                    <span class="tag tag--danger">存在错误</span>
                    <div>
                      <strong>整体准确率可以代表模型效果</strong>
                      <p>类别 B、C 的召回率为 0，整体准确率被多数类拉高。</p>
                    </div>
                  </li>
                  <li>
                    <span class="tag tag--warning">部分掌握</span>
                    <div>
                      <strong>评价指标选择</strong>
                      <p>只看了整体准确率，缺少逐类召回率与精确率。</p>
                    </div>
                  </li>
                  <li>
                    <span class="tag tag--neutral">证据不足</span>
                    <div>
                      <strong>训练与验证划分</strong>
                      <p>报告没有说明数据如何划分，暂不能判断是否过拟合。</p>
                    </div>
                  </li>
                </ul>
              </div>

              <div v-else key="hints" class="preview-pane">
                <ol class="preview-hints">
                  <li class="preview-hint">
                    <span class="preview-level">1</span>
                    <div>
                      <strong>观察方向</strong>
                      <p>不要只看整体准确率，观察矩阵中类别 B、C 所在的行与列。</p>
                    </div>
                    <UIcon name="i-lucide-eye" aria-hidden="true" />
                  </li>
                  <li class="preview-hint">
                    <span class="preview-level">2</span>
                    <div>
                      <strong>概念解释</strong>
                      <p>逐类召回率看每个真实类别有多少被正确找出。</p>
                    </div>
                    <UIcon name="i-lucide-book-open" aria-hidden="true" />
                  </li>
                  <li class="preview-hint is-locked">
                    <span class="preview-level">3</span>
                    <div>
                      <strong>局部示例</strong>
                      <p>前两级提示仍不足时，才给出一个局部示例。</p>
                    </div>
                    <UIcon name="i-lucide-lock" aria-hidden="true" />
                  </li>
                </ol>
              </div>
            </Transition>
          </div>
          <div class="preview-foot">
            <span><UIcon name="i-lucide-shield-check" aria-hidden="true" /> 数字由程序重算</span>
            <span>规则模板 / 大模型双模式</span>
          </div>
        </div>
      </aside>
    </section>

    <section class="home-section" aria-labelledby="features-title">
      <header class="section-head" v-reveal>
        <h2 id="features-title" class="section-title">它能做什么</h2>
        <p class="section-desc">围绕一份实验报告，完成诊断、分层辅导、迁移测试与学习反馈。</p>
      </header>
      <ul class="feature-grid">
        <li v-for="(f, i) in features" :key="f.title" class="feature-item" v-reveal="{ delay: i * 70 }">
          <UIcon :name="f.icon" class="feature-icon" aria-hidden="true" />
          <h3 class="feature-title">{{ f.title }}</h3>
          <p class="feature-desc">{{ f.desc }}</p>
        </li>
      </ul>
    </section>

    <section class="home-section" aria-labelledby="flow-title">
      <header class="section-head" v-reveal>
        <h2 id="flow-title" class="section-title">一轮完整的学习流程</h2>
        <p class="section-desc">从提交材料到学习反馈，五步走完一个闭环。</p>
      </header>
      <ol class="flow" v-reveal:line>
        <li v-for="(step, i) in meta?.steps ?? []" :key="step.key" class="flow__item" v-reveal="{ delay: i * 80 }">
          <span class="flow__top">
            <span class="flow__num" aria-hidden="true">{{ String(i + 1).padStart(2, '0') }}</span>
            <span class="flow__icon" aria-hidden="true"><UIcon :name="stepIcon(step.key)" /></span>
          </span>
          <span class="flow__title">{{ step.title }}</span>
          <p class="flow__desc">{{ stepDesc(step.key) }}</p>
        </li>
      </ol>
    </section>

    <section v-if="meta?.coverage" class="home-section" aria-labelledby="coverage-title">
      <header class="section-head" v-reveal>
        <h2 id="coverage-title" class="section-title">已覆盖的专项场景</h2>
        <p class="section-desc">{{ meta.coverage.note }}</p>
      </header>
      <div class="tag-row coverage-tags">
        <span v-for="(t, i) in meta.coverage.taskTypes" :key="t.code" class="tag tag--category" v-reveal="{ delay: i * 45 }">{{ t.label }}</span>
      </div>
    </section>

    <section class="home-cta" aria-labelledby="cta-title">
      <img class="home-cta__mark" src="/favicon.svg?v=2" alt="" width="46" height="46" aria-hidden="true" v-reveal />
      <p class="home-cta__eyebrow" v-reveal="{ delay: 70 }">知行桥</p>
      <h2 id="cta-title" class="section-title" v-reveal="{ delay: 130 }">从一份实验报告开始</h2>
      <p class="section-desc" v-reveal="{ delay: 190 }">上传一份实验报告，走完诊断、辅导与迁移测试。</p>
      <div class="hero__actions" v-reveal="{ delay: 250 }">
        <UButton to="/app" color="primary" size="xl" icon="i-lucide-upload">
          上传报告，开始学习诊断
        </UButton>
        <UButton to="/app?demo=1" color="neutral" variant="outline" size="xl" icon="i-lucide-circle-play">
          体验演示模式
        </UButton>
      </div>
    </section>
  </div>
</template>
