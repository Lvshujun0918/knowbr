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
          <UButton to="/app" color="primary" size="lg">上传报告，开始学习诊断</UButton>
          <UButton type="button" color="neutral" variant="outline" size="lg" :loading="loadingDemo" @click="tryDemo">
            {{ loadingDemo ? '正在加载演示案例…' : '体验演示案例' }}
          </UButton>
          <UButton to="/records" color="neutral" variant="ghost" size="lg">查看学习记录 / 教师反馈</UButton>
          <UButton to="/help" color="neutral" variant="ghost" size="lg">使用说明</UButton>
        </div>
        <p v-if="demoError" class="form-error" role="alert">{{ demoError }}</p>

        <dl v-if="meta?.coverage" class="hero__facts">
          <div class="hero__fact">
            <dt>任务类型</dt>
            <dd>{{ meta.coverage.taskTypeCount }}</dd>
          </div>
          <div class="hero__fact">
            <dt>典型误区规则</dt>
            <dd>{{ meta.coverage.ruleCount }}</dd>
          </div>
          <div class="hero__fact">
            <dt>演示案例</dt>
            <dd>{{ meta.coverage.caseCount }}</dd>
          </div>
        </dl>
      </div>
      <aside class="hero__side">
        <div class="card hero__panel">
          <section class="hero__panel-section">
            <h2 class="card__title">当前运行模式</h2>
            <p v-if="meta" class="hero__mode-line">
              <ModeBadge :mode="meta.mode" />
            </p>
            <p v-if="meta" class="hero__mode-notice">{{ meta.mode.notice }}</p>
            <p v-else-if="appState.metaError" class="hero__mode-notice">无法获取运行模式：{{ appState.metaError }}</p>
            <p v-else class="hero__mode-notice">正在获取运行模式…</p>
          </section>
          <section v-if="meta" class="hero__panel-section">
            <h2 class="card__title">本期聚焦</h2>
            <p class="hero__focus">{{ meta.focus }}</p>
          </section>
        </div>
      </aside>
    </section>

    <section v-if="meta?.coverage" class="card coverage-card" aria-labelledby="coverage-title">
      <div class="coverage-card__head">
        <h2 id="coverage-title" class="card__title">已覆盖的场景</h2>
        <p class="side-note">{{ meta.coverage.note }}</p>
      </div>
      <div class="tag-row coverage-tags">
        <span v-for="t in meta.coverage.taskTypes" :key="t.code" class="tag tag--category">{{ t.label }}</span>
      </div>
    </section>

    <section class="card flow-card" aria-labelledby="flow-title">
      <h2 id="flow-title" class="card__title">一轮完整的学习流程</h2>
      <ol class="flow">
        <li v-for="(step, i) in meta?.steps ?? []" :key="step.key" class="flow__item">
          <span class="flow__num" aria-hidden="true">{{ i + 1 }}</span>
          <span class="flow__title">{{ step.title }}</span>
          <span v-if="i < (meta?.steps.length ?? 0) - 1" class="flow__arrow" aria-hidden="true">→</span>
        </li>
      </ol>
    </section>

    <section class="home-grid">
      <div class="card">
        <h2 class="card__title">它能做什么</h2>
        <ul class="list">
          <li>诊断会引用你提交的混淆矩阵、指标和解释，你没提供过的数值不会自己冒出来。</li>
          <li>提示分三级，先指观察方向，再讲概念，最后才给局部示例。</li>
          <li>迁移测试换一个新情境出题，先作答，再看参考答案。</li>
          <li>一轮走完生成学习反馈，教师视图能看到摘要、共性问题和你用过的提示。</li>
        </ul>
      </div>
      <div class="card">
        <h2 class="card__title">开始前需要知道的几件事</h2>
        <ul class="list">
          <li v-for="(line, i) in meta?.honesty ?? []" :key="i">{{ line }}</li>
        </ul>
        <AlertBox v-if="meta" kind="info" title="数据保存">
          {{ meta.storage.note }}
        </AlertBox>
      </div>
    </section>
  </div>
</template>
