<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { appState, ensureDemoCases, ensureMeta, setDraft } from '../state'
import AlertBox from '../components/AlertBox.vue'
import ModeBadge from '../components/ModeBadge.vue'

const router = useRouter()
const loadingDemo = ref(false)
const demoError = ref('')

const meta = computed(() => appState.meta)

const stepIcons: Record<string, string> = {
  submit: 'i-lucide-file-up',
  diagnosis: 'i-lucide-search-check',
  tutoring: 'i-lucide-message-square-text',
  transfer: 'i-lucide-repeat-2',
  report: 'i-lucide-clipboard-check',
}

function stepIcon(key: string): string {
  return stepIcons[key] ?? 'i-lucide-circle-dot'
}

onMounted(() => {
  void ensureMeta()
})

/** 体验演示案例：加载核心演示案例（case-imbalance），填入草稿后进入提交页。 */
async function tryDemo(): Promise<void> {
  loadingDemo.value = true
  demoError.value = ''
  try {
    await ensureDemoCases()
    const core = appState.demoCases?.find((c) => c.id === 'case-imbalance') ?? appState.demoCases?.[0]
    if (!core) {
      demoError.value = '演示案例加载失败，请确认服务端已启动后重试。'
      return
    }
    setDraft({ caseId: core.id, caseName: core.name, dataNotice: core.dataNotice, submission: core.submission })
    await router.push('/submit')
  } finally {
    loadingDemo.value = false
  }
}
</script>

<template>
  <div class="page">
    <section class="hero">
      <div class="hero__main">
        <p class="hero__course">{{ meta?.course ?? '《人工智能基础（A）》' }}</p>
        <h1 class="hero__title">{{ meta?.productName ?? '知行桥 · 人工智能基础课程教学衔接智能体' }}</h1>
        <p class="hero__tagline">
          {{ meta?.tagline ?? '先看学生提交的实验材料找问题，逐级给提示，再用一道新情境题看是否真的弄懂。' }}
        </p>
        <div class="hero__actions">
          <UButton to="/app" color="primary" size="lg" icon="i-lucide-upload" class="hero__cta">
            上传报告，开始学习诊断
          </UButton>
          <UButton
            type="button"
            color="neutral"
            variant="outline"
            size="lg"
            icon="i-lucide-circle-play"
            :loading="loadingDemo"
            @click="tryDemo"
          >
            {{ loadingDemo ? '正在加载演示案例…' : '体验演示案例' }}
          </UButton>
          <UButton to="/records" color="neutral" variant="ghost" size="lg" icon="i-lucide-clipboard-list">
            查看学习记录 / 教师反馈
          </UButton>
          <UButton to="/help" color="neutral" variant="ghost" size="lg" icon="i-lucide-book-open">
            使用说明
          </UButton>
        </div>
        <p v-if="demoError" class="form-error" role="alert">{{ demoError }}</p>

        <ul class="hero__points" aria-label="核心能力">
          <li>
            <span class="hero__point-icon"><UIcon name="i-lucide-list-checks" /></span>
            逐条主张诊断
          </li>
          <li>
            <span class="hero__point-icon"><UIcon name="i-lucide-layers" /></span>
            三级分层提示
          </li>
          <li>
            <span class="hero__point-icon"><UIcon name="i-lucide-repeat-2" /></span>
            新情境迁移测试
          </li>
        </ul>
      </div>
      <aside class="hero__side">
        <div class="card hero__panel">
          <section class="hero__panel-section">
            <h2 class="card__title title-with-icon">
              <span class="title-icon"><UIcon name="i-lucide-activity" /></span>
              当前运行模式
            </h2>
            <p v-if="meta" class="hero__mode-line">
              <ModeBadge :mode="meta.mode" />
            </p>
            <p v-if="meta" class="hero__mode-notice">{{ meta.mode.notice }}</p>
            <p v-else-if="appState.metaError" class="hero__mode-notice">无法获取运行模式：{{ appState.metaError }}</p>
            <p v-else class="hero__mode-notice">正在获取运行模式…</p>
          </section>
          <section v-if="meta" class="hero__panel-section">
            <h2 class="card__title title-with-icon">
              <span class="title-icon"><UIcon name="i-lucide-target" /></span>
              本期聚焦
            </h2>
            <p class="hero__focus">{{ meta.focus }}</p>
          </section>
        </div>
      </aside>
    </section>

    <section v-if="meta?.coverage" class="card coverage-card" aria-labelledby="coverage-title">
      <div class="coverage-card__head">
        <h2 id="coverage-title" class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-layout-grid" /></span>
          已覆盖的场景
        </h2>
        <p class="side-note">{{ meta.coverage.note }}</p>
      </div>
      <div class="tag-row coverage-tags">
        <span v-for="t in meta.coverage.taskTypes" :key="t.code" class="tag tag--category">{{ t.label }}</span>
      </div>
    </section>

    <section class="card flow-card" aria-labelledby="flow-title">
      <h2 id="flow-title" class="card__title title-with-icon">
        <span class="title-icon"><UIcon name="i-lucide-workflow" /></span>
        一轮完整的学习流程
      </h2>
      <ol class="flow">
        <li v-for="(step, i) in meta?.steps ?? []" :key="step.key" class="flow__item">
          <span class="flow__icon" aria-hidden="true"><UIcon :name="stepIcon(step.key)" /></span>
          <span class="flow__body">
            <span class="flow__num" aria-hidden="true">{{ String(i + 1).padStart(2, '0') }}</span>
            <span class="flow__title">{{ step.title }}</span>
          </span>
        </li>
      </ol>
    </section>

    <section class="home-grid">
      <div class="card">
        <h2 class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-sparkles" /></span>
          它能做什么
        </h2>
        <ul class="list">
          <li><UIcon name="i-lucide-check" class="list-icon" />诊断会引用你提交的混淆矩阵、指标和解释，你没提供过的数值不会自己冒出来。</li>
          <li><UIcon name="i-lucide-check" class="list-icon" />提示分三级，先指观察方向，再讲概念，最后才给局部示例。</li>
          <li><UIcon name="i-lucide-check" class="list-icon" />迁移测试换一个新情境出题，先作答，再看参考答案。</li>
          <li><UIcon name="i-lucide-check" class="list-icon" />一轮走完生成学习反馈，教师视图能看到摘要、共性问题和你用过的提示。</li>
        </ul>
      </div>
      <div class="card">
        <h2 class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-shield-check" /></span>
          开始前需要知道的几件事
        </h2>
        <ul class="list">
          <li v-for="(line, i) in meta?.honesty ?? []" :key="i">
            <UIcon name="i-lucide-info" class="list-icon list-icon--muted" />{{ line }}
          </li>
        </ul>
        <AlertBox v-if="meta" kind="info" title="数据保存">
          {{ meta.storage.note }}
        </AlertBox>
      </div>
    </section>
  </div>
</template>
