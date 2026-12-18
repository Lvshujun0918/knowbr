<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, ApiError, demoReportUrl } from '../api/client'
import { errorMessage } from '../lib/utils'
import type { Material } from '../types'
import AlertBox from '../components/AlertBox.vue'
import EvidenceCardView from '../components/EvidenceCardView.vue'
import ReportPreview from '../components/ReportPreview.vue'

const route = useRoute()
const router = useRouter()

const selectedFile = ref<File | null>(null)
const fileInputKey = ref(0)
const material = ref<Material | null>(null)
const busy = ref(false)
const actionProgress = ref('')
const actionError = ref('')
const confirming = ref(false)
const demoLoading = ref(false)
const demoProgress = ref('')
const dragActive = ref(false)

const LOCAL_PARSE_EXTS = new Set(['md', 'markdown', 'txt', 'tex', 'py', 'ipynb', 'docx', 'json', 'csv', 'log', 'html', 'htm'])

const parseElapsedMs = ref(0)
const tipIndex = ref(0)

let pollTimer: ReturnType<typeof setInterval> | null = null
let clockTimer: ReturnType<typeof setInterval> | null = null
let tipTimer: ReturnType<typeof setInterval> | null = null

const PARSE_TIPS = [
  'PDF 需要先识别版面、表格与公式，通常要 10–30 秒；Markdown、TXT、DOCX 可以本地即时解析。',
  '解析完成后先显示证据卡与折叠的报告正文，确认后才会创建学习会话。',
  '可以提前想一想：这份报告最核心的结论是什么？进入对话后会请你先说说自己的理解。',
  '上传前请先去掉姓名、学号等个人信息；系统只保存报告内容与学习记录。',
]

const isParsing = computed(() => material.value?.status === 'parsing')
const isParsed = computed(() => material.value?.status === 'parsed')
const isFailed = computed(() => material.value?.status === 'failed')
const isDemo = computed(() => material.value?.isDemo === true)
const evidence = computed(() => material.value?.evidence ?? null)

const elapsedSeconds = computed(() => parseElapsedMs.value / 1000)
const elapsedLabel = computed(() => `${elapsedSeconds.value.toFixed(1)} 秒`)
const isLocalParse = computed(() => LOCAL_PARSE_EXTS.has(fileExt(material.value?.sourceName || material.value?.fileType || '')))
const parseHint = computed(() => {
  if (isLocalParse.value) return '本地解析完成后会继续抽取证据卡，通常几秒内完成。'
  return elapsedSeconds.value >= 30
    ? '页数较多或服务排队时会久一些，仍在解析中，请稍候…'
    : '正在识别页面文字、表格与公式，通常需要 10–30 秒。'
})
const currentTip = computed(() => PARSE_TIPS[tipIndex.value % PARSE_TIPS.length] ?? PARSE_TIPS[0])
const parseHeadline = computed(() => (isLocalParse.value ? '正在整理报告内容与证据卡' : 'MinerU 正在识别版面与公式'))
const parsingPillLabel = computed(() => (isLocalParse.value ? '本地解析中' : 'MinerU 解析中'))
const parseStepTitle = computed(() => (isLocalParse.value ? '本地解析报告正文' : 'MinerU 解析版面与文字'))
const parseStepDesc = computed(() => (isLocalParse.value ? '正在提取文本、表格与公式并整理结构' : '正在识别页面、表格、公式与插图'))
const demoLoadingDesc = computed(() => demoProgress.value || '正在准备报告正文与证据卡，通常几秒内完成。')

const selectedFileKind = computed(() => describeFile(selectedFile.value?.name ?? '', selectedFile.value?.type ?? ''))
const materialKind = computed(() => describeFile(material.value?.sourceName ?? '', material.value?.fileType ?? ''))
const materialBadge = computed(() => fileBadge(material.value?.fileType || material.value?.sourceName || ''))
const materialSize = computed(() => formatBytes(material.value?.size ?? 0))
const intakeStage = computed(() => (isParsed.value ? 1 : 0))

function fileExt(value: string): string {
  const clean = value.split('?')[0]?.split('#')[0] ?? ''
  const base = clean.split('/').pop() ?? clean
  const idx = base.lastIndexOf('.')
  return idx >= 0 ? base.slice(idx + 1).toLowerCase() : base.toLowerCase()
}

function describeFile(name: string, type: string): string {
  const ext = fileExt(name) || fileExt(type || '')
  const map: Record<string, string> = {
    pdf: 'PDF 文档',
    doc: 'Word 文档',
    docx: 'Word 文档',
    md: 'Markdown',
    markdown: 'Markdown',
    tex: 'LaTeX 源文件',
    txt: '纯文本',
    py: 'Python 代码',
    ipynb: 'Jupyter Notebook',
    png: 'PNG 图片',
    jpg: 'JPG 图片',
    jpeg: 'JPEG 图片',
    webp: 'WebP 图片',
    json: 'JSON 数据',
    csv: 'CSV 数据',
  }
  return map[ext] ?? (ext ? `${ext.toUpperCase()} 文件` : '报告文件')
}

function fileBadge(value: string): string {
  const ext = fileExt(value)
  const map: Record<string, string> = {
    pdf: 'PDF',
    doc: 'DOC',
    docx: 'DOCX',
    md: 'MD',
    markdown: 'MD',
    tex: 'TEX',
    txt: 'TXT',
    py: 'PY',
    ipynb: 'IPYNB',
    png: 'IMG',
    jpg: 'IMG',
    jpeg: 'IMG',
    webp: 'IMG',
    json: 'JSON',
    csv: 'CSV',
  }
  return map[ext] ?? (ext ? ext.toUpperCase().slice(0, 4) : 'FILE')
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${Math.ceil(bytes / 1024)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

function parseSourceLabel(source: string): string {
  if (source.startsWith('local-')) return '本地解析'
  const map: Record<string, string> = {
    mineru: 'MinerU 云端解析',
    local: '本地解析',
    'builtin-demo': '内置演示',
  }
  return map[source] ?? source
}

function stopWaitingTimers(): void {
  if (clockTimer) {
    clearInterval(clockTimer)
    clockTimer = null
  }
  if (tipTimer) {
    clearInterval(tipTimer)
    tipTimer = null
  }
}

function stopPolling(): void {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
  stopWaitingTimers()
}

function startPolling(id: string): void {
  stopPolling()
  parseElapsedMs.value = 0
  tipIndex.value = 0
  clockTimer = setInterval(() => {
    parseElapsedMs.value += 100
  }, 100)
  tipTimer = setInterval(() => {
    tipIndex.value += 1
  }, 4200)
  pollTimer = setInterval(() => {
    void refreshMaterial(id)
  }, 1500)
}

async function refreshMaterial(id: string): Promise<void> {
  try {
    const res = await api.getMaterial(id)
    if (!material.value || material.value.id !== id) return
    material.value = res.material
    if (res.material.status !== 'parsing') {
      stopPolling()
      demoLoading.value = false
    }
  } catch (err) {
    stopPolling()
    demoLoading.value = false
    actionError.value = errorMessage(err)
  }
}

function acceptFile(file: File | null | undefined): void {
  if (!file) return
  selectedFile.value = file
  actionError.value = ''
}

function onFileChange(e: Event): void {
  const input = e.target as HTMLInputElement
  acceptFile(input.files && input.files.length > 0 ? input.files[0] : null)
}

function clearSelectedFile(): void {
  selectedFile.value = null
  fileInputKey.value += 1
  actionError.value = ''
}

function onDrop(e: DragEvent): void {
  dragActive.value = false
  const file = e.dataTransfer?.files?.[0]
  if (file) acceptFile(file)
}

async function uploadFile(): Promise<void> {
  actionError.value = ''
  actionProgress.value = ''
  if (!selectedFile.value) {
    actionError.value = '请先选择一个报告文件。'
    return
  }
  busy.value = true
  material.value = null
  stopPolling()
  try {
    const res = await api.createMaterialFile(selectedFile.value, '', (progress) => {
      if (progress.message) actionProgress.value = progress.message
    })
    material.value = res.material
    if (res.material.status === 'parsing') startPolling(res.material.id)
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    busy.value = false
    actionProgress.value = ''
  }
}

async function confirmMaterial(): Promise<void> {
  if (!material.value || material.value.status !== 'parsed') return
  actionError.value = ''
  confirming.value = true
  try {
    const res = await api.createSessionFromMaterial(material.value.id)
    await router.push(`/chat/${res.session.id}`)
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    confirming.value = false
  }
}

function resetMaterial(): void {
  stopPolling()
  material.value = null
  actionError.value = ''
  demoProgress.value = ''
  selectedFile.value = null
  dragActive.value = false
  fileInputKey.value += 1
}

const selectedDemo = computed(() => route.query.demo === 'rnn' ? 'rnn' : 'classification')
const demoLabel = computed(() => selectedDemo.value === 'classification' ? '校园报修工单三分类' : 'RNN 序列建模')

async function loadDemoMaterial(): Promise<void> {
  const demo = selectedDemo.value
  resetMaterial()
  demoLoading.value = true
  try {
    const res = await api.createDemoMaterial(demo, (progress) => {
      if (demo === selectedDemo.value && progress.message) demoProgress.value = progress.message
    })
    if (demo !== selectedDemo.value || !route.query.demo) return
    material.value = res.material
    if (res.material.status === 'parsing') {
      demoProgress.value = '正在抽取证据卡…'
      startPolling(res.material.id)
    } else {
      demoLoading.value = false
    }
  } catch (err) {
    if (demo === selectedDemo.value && route.query.demo) {
      actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
      demoLoading.value = false
    }
  } finally {
    if (demo === selectedDemo.value && material.value?.status !== 'parsing') demoLoading.value = false
  }
}

function exitDemo(): void {
  void router.replace('/app')
}

function syncDemo(): void {
  if (route.query.demo === '1' || route.query.demo === 'classification' || route.query.demo === 'rnn') {
    void loadDemoMaterial()
  } else {
    demoLoading.value = false
    resetMaterial()
  }
}

watch(() => route.query.demo, syncDemo)
onMounted(syncDemo)

onBeforeUnmount(stopPolling)
</script>

<template>
  <div class="page upload-page">
    <header class="page-head upload-head">
      <div class="upload-head__copy">
        <p class="upload-eyebrow">
          <span class="upload-eyebrow__mark" aria-hidden="true"></span>
          MATERIAL INTAKE · 报告接入
        </p>
        <h1 class="page-title">
          <span class="page-title__icon"><UIcon name="i-lucide-upload" /></span>
          上传报告材料
        </h1>
        <p class="page-lead">
          上传实验报告，系统先解析成证据卡，确认后进入对话。
          PDF、Word、图片由外部 MinerU 服务解析；Markdown、LaTeX（.tex）、TXT、IPYNB、DOCX 可本地解析并排版预览。
        </p>
      </div>
      <ol class="intake-rail" aria-label="学习流程">
        <li :class="{ 'is-active': intakeStage === 0, 'is-done': intakeStage > 0 }">
          <span class="intake-rail__index">01</span>
          <span>上传解析</span>
        </li>
        <li :class="{ 'is-active': intakeStage === 1, 'is-done': intakeStage > 1 }">
          <span class="intake-rail__index">02</span>
          <span>确认证据卡</span>
        </li>
        <li>
          <span class="intake-rail__index">03</span>
          <span>进入对话</span>
        </li>
      </ol>
    </header>

    <AlertBox v-if="actionError" kind="warning" title="上传或解析没有完成">
      {{ actionError }}
    </AlertBox>

    <section v-if="demoLoading" class="card demo-loading" aria-live="polite" aria-busy="true">
      <div class="demo-loading__icon" aria-hidden="true">
        <UIcon name="i-lucide-file-text" />
      </div>
      <div class="demo-loading__body">
        <p class="demo-loading__eyebrow">BUILT-IN DEMO · 内置演示</p>
        <h2 class="demo-loading__title">正在载入《{{ demoLabel }}》演示报告</h2>
        <p class="demo-loading__desc">{{ demoLoadingDesc }}</p>
        <div class="demo-loading__bar" aria-hidden="true"><span></span></div>
      </div>
    </section>

    <template v-else-if="!material">
      <div class="upload-workbench">
        <section class="card upload-deck">
          <div class="upload-deck__head">
            <div>
              <h2 class="card__title title-with-icon">
                <span class="title-icon"><UIcon name="i-lucide-file-up" /></span>
                上传报告文件
              </h2>
              <p class="card__desc">
                上传实验报告或课程论文，系统会先解析成证据卡，确认后再进入对话。上传前请自行去掉姓名、学号等个人信息。
              </p>
            </div>
            <span class="upload-deck__counter">01 / 03</span>
          </div>

          <div class="dropzone-shell">
            <label
              class="dropzone"
              :class="{ 'is-dragging': dragActive, 'has-file': !!selectedFile }"
              for="upload-file"
              @dragenter.prevent="dragActive = true"
              @dragover.prevent="dragActive = true"
              @dragleave.prevent="dragActive = false"
              @drop.prevent="onDrop"
            >
              <input
                :key="fileInputKey"
                id="upload-file"
                class="dropzone__input"
                type="file"
                accept=".pdf,.docx,.doc,.txt,.md,.markdown,.py,.ipynb,.json,.csv,.tex,.png,.jpg,.jpeg,.webp"
                @change="onFileChange"
              />
              <template v-if="!selectedFile">
                <span class="dropzone__icon" aria-hidden="true"><UIcon name="i-lucide-cloud-upload" /></span>
                <strong class="dropzone__title">
                  {{ dragActive ? '松开即可选择这份报告' : '拖拽报告到此处，或点击选择文件' }}
                </strong>
                <span class="dropzone__hint">支持 PDF、Word、图片、Markdown、LaTeX、TXT、IPYNB、DOCX</span>
                <span class="dropzone__local">
                  <UIcon name="i-lucide-zap" aria-hidden="true" />
                  Markdown / TXT / DOCX 本地解析，上传后立即可见
                </span>
              </template>
              <template v-else>
                <span class="dropzone__file-icon" aria-hidden="true">{{ fileBadge(selectedFile.name) }}</span>
                <span class="dropzone__file-info">
                  <strong>{{ selectedFile.name }}</strong>
                  <span>{{ selectedFileKind }} · {{ formatBytes(selectedFile.size) }} · 点击可更换文件</span>
                </span>
                <span class="dropzone__ready" aria-hidden="true">
                  <UIcon name="i-lucide-check" />
                  已选择
                </span>
              </template>
            </label>
            <button
              v-if="selectedFile"
              type="button"
              class="dropzone-clear"
              aria-label="移除已选文件"
              title="移除已选文件"
              @click="clearSelectedFile"
            >
              <UIcon name="i-lucide-x" aria-hidden="true" />
            </button>
          </div>

          <div class="upload-deck__actions">
            <UButton
              type="button"
              color="primary"
              size="lg"
              icon="i-lucide-upload"
              :disabled="busy || !selectedFile"
              :loading="busy"
              @click="uploadFile"
            >
              {{ busy ? '正在上传…' : '上传并解析' }}
            </UButton>
            <p class="upload-deck__hint">
              {{ busy && actionProgress ? actionProgress : '解析不了 PDF / 图片时，可以改用 Markdown、TXT 或 DOCX 文本类文件。' }}
            </p>
          </div>
        </section>

        <aside class="upload-side" aria-label="解析方式与流程说明">
          <section class="upload-side__panel">
            <header class="upload-side__head">
              <span class="upload-side__eyebrow">PARSING ROUTE</span>
              <h2 class="upload-side__title">解析方式</h2>
            </header>
            <ul class="route-list">
              <li class="route-item">
                <span class="route-item__icon"><UIcon name="i-lucide-zap" aria-hidden="true" /></span>
                <div class="route-item__body">
                  <div class="route-item__title-row">
                    <strong>本地即时解析</strong>
                    <span class="route-item__time">秒开</span>
                  </div>
                  <p>Markdown、LaTeX（.tex）、TXT、PY、IPYNB、DOCX</p>
                </div>
              </li>
              <li class="route-item">
                <span class="route-item__icon route-item__icon--blue"><UIcon name="i-lucide-scan-text" aria-hidden="true" /></span>
                <div class="route-item__body">
                  <div class="route-item__title-row">
                    <strong>MinerU 云端解析</strong>
                    <span class="route-item__time">约 10–30 秒</span>
                  </div>
                  <p>PDF、图片、Word，识别版面、表格与公式</p>
                </div>
              </li>
            </ul>
            <div class="upload-side__note">
              <UIcon name="i-lucide-shield-check" aria-hidden="true" />
              <span>报告会保存在本机服务端，上传前请先自行去除姓名、学号等个人信息。</span>
            </div>
          </section>

          <section class="upload-side__panel upload-flow">
            <header class="upload-side__head">
              <span class="upload-side__eyebrow">AFTER UPLOAD</span>
              <h2 class="upload-side__title">接下来会发生什么</h2>
            </header>
            <ol class="flow-list">
              <li>
                <span class="flow-list__step">01</span>
                <div>
                  <strong>生成证据卡</strong>
                  <p>抽取实验目标、核心声明、方法与关键结果。</p>
                </div>
              </li>
              <li>
                <span class="flow-list__step">02</span>
                <div>
                  <strong>确认报告与证据</strong>
                  <p>检查证据卡和折叠的报告正文，确认后创建会话。</p>
                </div>
              </li>
              <li>
                <span class="flow-list__step">03</span>
                <div>
                  <strong>进入对话诊断</strong>
                  <p>说说自己的理解，获取诊断、提示与迁移测试。</p>
                </div>
              </li>
            </ol>
          </section>
        </aside>
      </div>
    </template>

    <template v-else>
      <AlertBox v-if="isDemo" kind="info" title="演示模式">
        当前报告：{{ demoLabel }}。演示记录单独标注，仅用于教学演示。
        <UButton :to="selectedDemo === 'classification' ? '/app?demo=rnn' : '/app?demo=classification'" color="primary" variant="link" size="sm" :disabled="confirming">
          {{ selectedDemo === 'classification' ? '切换到 RNN 报告' : '切换到三分类报告' }}
        </UButton>
      </AlertBox>

      <section v-if="isParsing" class="card parsing-studio" aria-live="polite" aria-busy="true">
        <header class="parsing-head">
          <div class="parsing-head__id">
            <span class="file-tile" aria-hidden="true">{{ materialBadge }}</span>
            <div>
              <h2 class="card__title">{{ material.title || material.sourceName || '正在解析报告' }}</h2>
              <p class="material-status__meta">
                {{ material.sourceName }} · {{ materialKind }} · {{ materialSize }}
              </p>
            </div>
          </div>
          <span class="parsing-pill">
            <span class="parsing-pill__dot" aria-hidden="true"></span>
            {{ parsingPillLabel }}
          </span>
        </header>

        <div class="parsing-grid">
          <div class="scanner-wrap" aria-hidden="true">
            <div class="scanner">
              <div class="scan-sheet">
                <span class="scan-corner scan-corner--tl"></span>
                <span class="scan-corner scan-corner--tr"></span>
                <span class="scan-corner scan-corner--bl"></span>
                <span class="scan-corner scan-corner--br"></span>
                <div class="scan-sheet__head">
                  <span class="scan-sheet__tag">{{ materialBadge }}</span>
                  <div class="scan-sheet__meta">
                    <i></i>
                    <i></i>
                  </div>
                </div>
                <div class="scan-sheet__rule"></div>
                <div class="scan-sheet__title-line"></div>
                <div class="scan-sheet__lines">
                  <span v-for="n in 9" :key="n" :style="{ '--i': n }"></span>
                </div>
                <div class="scan-sheet__figures">
                  <span></span>
                  <span></span>
                  <span></span>
                </div>
                <div class="scan-beam">
                  <span class="scan-beam__tag">OCR</span>
                </div>
              </div>
            </div>
            <p class="scanner__caption">
              <span class="scanner__caption-dot"></span>
              版面识别 · 文字抽取 · 表格与公式解析
            </p>
          </div>

          <div class="parsing-side">
            <div class="parsing-status">
              <p class="upload-side__eyebrow">PARSING PIPELINE</p>
              <h3 class="parsing-title">{{ parseHeadline }}</h3>
              <p class="parsing-desc">{{ parseHint }}</p>
            </div>

            <ol class="parse-steps">
              <li class="parse-step is-done">
                <span class="parse-step__marker" aria-hidden="true"><UIcon name="i-lucide-check" /></span>
                <div class="parse-step__body">
                  <strong>文件已提交</strong>
                  <span>{{ material.sourceName }} · {{ materialSize }}</span>
                </div>
                <span class="parse-step__aside">完成</span>
              </li>
              <li class="parse-step is-active">
                <span class="parse-step__marker" aria-hidden="true"><span class="parse-step__pulse"></span></span>
                <div class="parse-step__body">
                  <strong>{{ parseStepTitle }}</strong>
                  <span>{{ parseStepDesc }}</span>
                </div>
                <span class="parse-step__aside parse-step__timer">{{ elapsedLabel }}</span>
              </li>
              <li class="parse-step">
                <span class="parse-step__marker" aria-hidden="true"></span>
                <div class="parse-step__body">
                  <strong>抽取证据卡</strong>
                  <span>生成实验目标、核心声明与关键结果</span>
                </div>
                <span class="parse-step__aside">下一步</span>
              </li>
            </ol>

            <div class="parsing-progress" role="progressbar" aria-label="报告解析进行中">
              <span></span>
            </div>

            <div class="parsing-tip">
              <span class="parsing-tip__icon" aria-hidden="true"><UIcon name="i-lucide-lightbulb" /></span>
              <Transition name="tip-swap" mode="out-in">
                <p :key="tipIndex">{{ currentTip }}</p>
              </Transition>
            </div>

            <div class="parsing-actions">
              <UButton type="button" color="neutral" variant="ghost" size="sm" icon="i-lucide-rotate-ccw" @click="resetMaterial">
                取消等待，重新选择
              </UButton>
              <span class="parsing-actions__meta">离开页面不会中断后台解析，但当前等待进度不会保留</span>
            </div>
          </div>
        </div>
      </section>

      <template v-else>
        <section class="card material-status" :class="{ 'material-status--failed': isFailed }">
          <div class="material-status__row">
            <div class="material-status__id">
              <span class="file-tile" aria-hidden="true">{{ materialBadge }}</span>
              <div class="material-status__copy">
                <h2 class="card__title title-with-icon">
                  {{ material.title || '报告材料' }}
                  <span v-if="isDemo" class="tag tag--demo">演示报告</span>
                </h2>
                <p class="card__desc material-status__meta">
                  {{ material.sourceName }} · {{ materialKind }} · {{ materialSize }}
                  <template v-if="material.parseSource"> · {{ parseSourceLabel(material.parseSource) }}</template>
                </p>
                <div v-if="isParsed || isFailed" class="material-status__chips">
                  <span v-if="isParsed" class="status-chip status-chip--success">
                    <UIcon name="i-lucide-circle-check" aria-hidden="true" />
                    解析完成
                  </span>
                  <span v-if="isParsed && evidence" class="status-chip">
                    <UIcon name="i-lucide-id-card" aria-hidden="true" />
                    证据卡已生成
                  </span>
                  <span v-if="isParsed && evidence?.keyResults?.length" class="status-chip status-chip--muted">
                    {{ evidence.keyResults.length }} 条关键结果
                  </span>
                  <span v-if="isFailed" class="status-chip status-chip--danger">
                    <UIcon name="i-lucide-triangle-alert" aria-hidden="true" />
                    解析失败
                  </span>
                </div>
              </div>
            </div>
            <div class="material-status__actions">
              <UButton v-if="isDemo" :href="demoReportUrl(selectedDemo)" target="_blank" color="neutral" variant="outline" size="sm" icon="i-lucide-file-text">
                查看内置 PDF
              </UButton>
              <UButton type="button" color="neutral" variant="ghost" size="sm" icon="i-lucide-rotate-ccw" @click="isDemo ? exitDemo() : resetMaterial()">
                {{ isDemo ? '上传自己的报告' : '重新上传' }}
              </UButton>
            </div>
          </div>

          <div v-if="isFailed" class="material-status__failed">
            <span class="material-failure__icon" aria-hidden="true"><UIcon name="i-lucide-triangle-alert" /></span>
            <div>
              <p class="form-error" role="alert">{{ material.error || '解析失败。' }}</p>
              <p class="field__hint">
                可以换个文件重试，或上传 Markdown、TXT、DOCX 文本类文件；PDF / 图片解析依赖 MinerU 服务是否可用。
              </p>
            </div>
          </div>
        </section>

        <div v-if="isParsed" class="confirm-grid">
          <section class="card confirm-panel">
            <div class="confirm-panel__head">
              <div>
                <h2 class="card__title title-with-icon">
                  <span class="title-icon"><UIcon name="i-lucide-badge-check" /></span>
                  解析出的证据卡
                </h2>
                <p class="card__desc">
                  通用证据卡不假设项目属于哪类任务；如果报告没有被归入既有任务画像，会按“通用项目”核对你的表述与报告证据。
                </p>
              </div>
              <span class="confirm-panel__step">02 / 03</span>
            </div>
            <EvidenceCardView v-if="evidence" :evidence="evidence" />
            <p v-else class="state-inline">本次没有抽取到证据卡。</p>
            <div class="confirm-actions">
              <UButton type="button" color="primary" size="lg" icon="i-lucide-message-square-text" :loading="confirming" @click="confirmMaterial">
                {{ confirming ? '正在进入对话…' : '确认并进入对话' }}
              </UButton>
              <span class="confirm-actions__hint">确认后可以随时在对话页返回查看这份报告。</span>
            </div>
          </section>

          <ReportPreview
            :content="material.markdown ?? ''"
            :file-type="material.fileType"
            title="解析出的报告正文"
          />
        </div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.upload-page {
  display: grid;
  gap: var(--sp-4);
}

.upload-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--sp-6);
  margin-bottom: var(--sp-2);
}

.upload-head__copy {
  min-width: 0;
}

.upload-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 10px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: var(--ls-wide);
  text-transform: uppercase;
}

.upload-eyebrow__mark {
  width: 6px;
  height: 6px;
  background: var(--c-primary);
}

.intake-rail {
  display: flex;
  flex: none;
  align-items: center;
  gap: 0;
  margin: 0 0 4px;
  padding: 0;
  list-style: none;
  border: 1px solid var(--c-line);
  background: var(--c-surface);
  border-radius: var(--r-sm);
  overflow: hidden;
}

.intake-rail li {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 8px 13px;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.4;
  border-left: 1px solid var(--c-line);
}

.intake-rail li:first-child {
  border-left: 0;
}

.intake-rail__index {
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  color: var(--c-ink-3);
}

.intake-rail li.is-active {
  background: var(--c-surface-2);
  color: var(--c-ink);
  font-weight: 600;
}

.intake-rail li.is-active .intake-rail__index {
  color: var(--c-primary);
}

.intake-rail li.is-done {
  color: var(--c-ink-2);
}

.intake-rail li.is-done .intake-rail__index {
  color: var(--c-success);
}

.demo-loading {
  display: flex;
  align-items: center;
  gap: 18px;
  animation: cardRise 360ms var(--ease-out) both;
}

.demo-loading__icon {
  display: grid;
  width: 48px;
  height: 48px;
  flex: none;
  place-items: center;
  border: 1px solid var(--c-primary-line);
  border-radius: var(--r-sm);
  background: var(--c-primary-soft);
  color: var(--c-primary);
  font-size: 22px;
}

.demo-loading__body {
  flex: 1;
  min-width: 0;
}

.demo-loading__eyebrow {
  margin: 0 0 4px;
  color: var(--c-primary-strong);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  font-weight: 600;
  letter-spacing: 0.08em;
}

.demo-loading__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.05rem;
  font-weight: 600;
  letter-spacing: -0.01em;
}

.demo-loading__desc {
  margin: 4px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-small);
  line-height: 1.6;
}

.demo-loading__bar {
  height: 3px;
  margin-top: 12px;
  overflow: hidden;
  border-radius: 999px;
  background: var(--c-surface-3);
}

.demo-loading__bar span {
  display: block;
  width: 32%;
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
  animation: progressSweep 1.6s var(--ease-in-out) infinite;
}

.upload-workbench {
  display: grid;
  grid-template-columns: minmax(0, 1.45fr) minmax(290px, 0.8fr);
  gap: var(--sp-5);
  align-items: start;
}

.upload-deck {
  padding: var(--sp-6);
}

.upload-deck__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-4);
}

.upload-deck__counter,
.confirm-panel__step {
  flex: none;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.04em;
}

.dropzone-shell {
  position: relative;
}

.dropzone {
  position: relative;
  display: flex;
  min-height: 300px;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: var(--sp-7) var(--sp-5);
  border: 1px dashed var(--c-line-strong);
  background: var(--c-surface-2);
  border-radius: var(--r-sm);
  text-align: center;
  cursor: pointer;
  transition: border-color var(--t-fast), background var(--t-fast), transform var(--t-fast);
}

.dropzone:hover,
.dropzone:focus-within {
  border-color: var(--c-primary-line);
  background: var(--c-primary-soft);
}

.dropzone:focus-within {
  outline: 2px solid var(--c-primary-line);
  outline-offset: 2px;
}

.dropzone.is-dragging {
  border-color: var(--c-primary);
  border-style: solid;
  background: var(--c-primary-soft);
  box-shadow: inset 0 0 0 1px var(--c-primary-line);
}

.dropzone__input {
  position: absolute;
  width: 1px;
  height: 1px;
  opacity: 0;
  pointer-events: none;
}

.dropzone__icon {
  display: grid;
  width: 54px;
  height: 54px;
  place-items: center;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
  color: var(--c-primary);
  font-size: 25px;
  transition: transform var(--t-base), border-color var(--t-fast);
}

.dropzone:hover .dropzone__icon,
.dropzone.is-dragging .dropzone__icon {
  border-color: var(--c-primary-line);
  transform: translateY(-2px);
}

.dropzone__title {
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.0625rem;
  font-weight: 600;
  letter-spacing: -0.01em;
}

.dropzone__hint {
  color: var(--c-ink-3);
  font-size: var(--fs-small);
}

.dropzone__local {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-top: 6px;
  padding: 4px 8px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface);
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
}

.dropzone__local .iconify {
  color: var(--c-primary);
}

.dropzone.has-file {
  min-height: 132px;
  flex-direction: row;
  align-items: center;
  justify-content: flex-start;
  gap: 14px;
  padding: var(--sp-5);
  border-style: solid;
  background: var(--c-surface);
  text-align: left;
}

.dropzone.has-file:hover {
  background: var(--c-surface-2);
}

.dropzone__file-icon,
.file-tile {
  display: grid;
  width: 44px;
  height: 52px;
  flex: none;
  place-items: center;
  border: 1px solid var(--c-line-strong);
  border-radius: 3px;
  background: var(--c-surface-2);
  color: var(--c-primary);
  font-family: var(--font-mono);
  font-size: 9px;
  font-weight: 600;
  letter-spacing: 0.03em;
}

.dropzone__file-info {
  display: grid;
  gap: 4px;
  min-width: 0;
}

.dropzone__file-info strong {
  overflow: hidden;
  color: var(--c-ink);
  font-size: var(--fs-body);
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dropzone__file-info span {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.dropzone__ready {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: auto;
  padding: 3px 8px;
  border: 1px solid var(--c-success-line);
  border-radius: var(--r-xs);
  background: var(--c-success-bg);
  color: var(--c-success);
  font-size: var(--fs-caption);
  white-space: nowrap;
}

.dropzone-clear {
  position: absolute;
  top: 10px;
  right: 10px;
  display: grid;
  width: 26px;
  height: 26px;
  place-items: center;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface);
  color: var(--c-ink-3);
  cursor: pointer;
  transition: border-color var(--t-fast), color var(--t-fast), background var(--t-fast);
}

.dropzone-clear:hover {
  border-color: var(--c-danger-line);
  background: var(--c-danger-bg);
  color: var(--c-danger);
}

.upload-deck__actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--sp-3);
  margin-top: var(--sp-5);
}

.upload-deck__hint {
  margin: 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.upload-side {
  display: grid;
  gap: var(--sp-4);
}

.upload-side__panel {
  padding: var(--sp-5);
  border: 1px solid var(--c-line);
  border-radius: var(--r-md);
  background: var(--c-surface);
}

.upload-side__head {
  display: grid;
  gap: 4px;
  margin-bottom: var(--sp-4);
}

.upload-side__eyebrow {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: var(--ls-wide);
}

.upload-side__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1rem;
  font-weight: 600;
  letter-spacing: -0.01em;
}

.route-list,
.flow-list {
  display: grid;
  gap: 0;
  margin: 0;
  padding: 0;
  list-style: none;
}

.route-item {
  display: flex;
  gap: 11px;
  padding: 12px 0;
  border-top: 1px solid var(--c-line);
}

.route-item:first-child {
  padding-top: 0;
  border-top: 0;
}

.route-item:last-child {
  padding-bottom: 0;
}

.route-item__icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface-2);
  color: var(--c-ink-2);
  font-size: 14px;
}

.route-item__icon--blue {
  border-color: var(--c-primary-line);
  background: var(--c-primary-soft);
  color: var(--c-primary);
}

.route-item__body {
  min-width: 0;
  flex: 1;
}

.route-item__title-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.route-item__title-row strong {
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
}

.route-item__time {
  flex: none;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.route-item__body p {
  margin: 4px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.55;
}

.upload-side__note {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin-top: var(--sp-4);
  padding-top: var(--sp-3);
  border-top: 1px solid var(--c-line);
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.6;
}

.upload-side__note .iconify {
  flex: none;
  margin-top: 2px;
  color: var(--c-success);
  font-size: 14px;
}

.flow-list {
  gap: 13px;
}

.flow-list li {
  display: flex;
  gap: 11px;
}

.flow-list__step {
  flex: none;
  color: var(--c-primary);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  line-height: 1.9;
}

.flow-list strong {
  display: block;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
}

.flow-list p {
  margin: 3px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.55;
}

/* ---------- MinerU 解析等待 ---------- */
.parsing-studio {
  padding: var(--sp-6);
  animation: cardRise 360ms var(--ease-out) both;
}

@keyframes cardRise {
  from {
    opacity: 0;
    transform: translateY(6px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

.parsing-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-4);
  padding-bottom: var(--sp-4);
  border-bottom: 1px solid var(--c-line);
}

.parsing-head__id {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.parsing-head__id h2 {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.material-status__meta {
  font-family: var(--font-mono);
  font-size: var(--fs-caption);
}

.parsing-head .material-status__meta {
  margin: 4px 0 0;
  color: var(--c-ink-3);
}

.parsing-pill {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 6px;
  padding: 4px 9px;
  border: 1px solid var(--c-primary-line);
  border-radius: var(--r-xs);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-size: var(--fs-caption);
  font-weight: 600;
}

.parsing-pill__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--c-primary);
  animation: dotBlink 1.4s ease-in-out infinite;
}

@keyframes dotBlink {
  0%, 100% {
    opacity: 0.35;
    transform: scale(0.8);
  }
  50% {
    opacity: 1;
    transform: scale(1);
  }
}

.parsing-grid {
  display: grid;
  grid-template-columns: minmax(250px, 0.84fr) minmax(0, 1.16fr);
  gap: var(--sp-6);
  align-items: center;
  padding-top: var(--sp-5);
}

.scanner-wrap {
  display: grid;
  gap: 10px;
  justify-items: center;
  min-width: 0;
}

.scanner {
  position: relative;
  width: min(100%, 300px);
  padding: 18px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.scanner::before {
  content: "";
  position: absolute;
  inset: 8px;
  border: 1px solid var(--c-line);
  border-radius: 3px;
  pointer-events: none;
}

.scan-sheet {
  position: relative;
  display: flex;
  min-height: 292px;
  flex-direction: column;
  gap: 11px;
  padding: 22px 20px 18px;
  overflow: hidden;
  border: 1px solid var(--c-line-strong);
  border-radius: 3px;
  background: var(--c-surface);
  box-shadow: 0 5px 16px rgba(16, 24, 40, 0.08);
}

.dark .scan-sheet {
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.35);
}

.scan-corner {
  position: absolute;
  width: 9px;
  height: 9px;
  border-color: var(--c-primary);
  border-style: solid;
  opacity: 0.7;
}

.scan-corner--tl {
  top: 9px;
  left: 9px;
  border-width: 1px 0 0 1px;
}

.scan-corner--tr {
  top: 9px;
  right: 9px;
  border-width: 1px 1px 0 0;
}

.scan-corner--bl {
  bottom: 9px;
  left: 9px;
  border-width: 0 0 1px 1px;
}

.scan-corner--br {
  right: 9px;
  bottom: 9px;
  border-width: 0 1px 1px 0;
}

.scan-sheet__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.scan-sheet__tag {
  padding: 2px 5px;
  border: 1px solid var(--c-line-strong);
  border-radius: 2px;
  color: var(--c-primary);
  font-family: var(--font-mono);
  font-size: 9px;
  font-weight: 600;
  letter-spacing: 0.04em;
}

.scan-sheet__meta {
  display: grid;
  gap: 4px;
  width: 56px;
}

.scan-sheet__meta i {
  display: block;
  height: 3px;
  border-radius: 1px;
  background: var(--c-surface-3);
}

.scan-sheet__meta i:last-child {
  width: 65%;
  margin-left: auto;
}

.scan-sheet__rule {
  height: 1px;
  background: var(--c-line);
}

.scan-sheet__title-line {
  width: 52%;
  height: 8px;
  border-radius: 1px;
  background: var(--c-ink-2);
  opacity: 0.65;
}

.scan-sheet__lines {
  display: grid;
  gap: 8px;
}

.scan-sheet__lines span {
  display: block;
  height: 4px;
  width: 88%;
  border-radius: 1px;
  background: var(--c-surface-3);
  animation: scanLinePulse 2.4s ease-in-out infinite;
  animation-delay: calc(var(--i) * -0.26s);
}

.scan-sheet__lines span:nth-child(2n) {
  width: 96%;
}

.scan-sheet__lines span:nth-child(3n) {
  width: 72%;
}

.scan-sheet__lines span:nth-child(5) {
  width: 61%;
}

.scan-sheet__figures {
  display: grid;
  grid-template-columns: 1fr 1fr 1fr;
  gap: 7px;
  margin-top: 3px;
}

.scan-sheet__figures span {
  height: 44px;
  border: 1px solid var(--c-line);
  border-radius: 2px;
  background: var(--c-surface-2);
  animation: scanFigurePulse 2.8s ease-in-out infinite;
  animation-delay: calc(var(--i) * -0.5s);
}

.scan-sheet__figures span:nth-child(2) {
  animation-delay: -0.8s;
}

.scan-sheet__figures span:nth-child(3) {
  animation-delay: -1.3s;
}

@keyframes scanLinePulse {
  0%, 100% {
    background: var(--c-surface-3);
  }
  45% {
    background: var(--c-primary-line);
  }
}

@keyframes scanFigurePulse {
  0%, 100% {
    border-color: var(--c-line);
  }
  50% {
    border-color: var(--c-primary-line);
  }
}

.scan-beam {
  position: absolute;
  left: 12px;
  right: 12px;
  top: 9%;
  height: 2px;
  background: var(--c-primary);
  box-shadow: 0 0 0 1px var(--c-primary-soft), 0 0 12px 2px var(--c-primary-soft);
  animation: scanSweep 4.2s var(--ease-in-out) infinite;
}

.scan-beam__tag {
  position: absolute;
  top: -17px;
  right: 0;
  padding: 1px 4px;
  border: 1px solid var(--c-primary-line);
  border-radius: 2px;
  background: var(--c-surface);
  color: var(--c-primary-strong);
  font-family: var(--font-mono);
  font-size: 8px;
  letter-spacing: 0.08em;
}

@keyframes scanSweep {
  0% {
    top: 9%;
    opacity: 0;
  }
  6% {
    opacity: 1;
  }
  47% {
    top: 87%;
    opacity: 1;
  }
  50% {
    top: 9%;
    opacity: 0;
  }
  56% {
    opacity: 1;
  }
  97% {
    top: 87%;
    opacity: 1;
  }
  100% {
    top: 9%;
    opacity: 0;
  }
}

.scanner__caption {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.02em;
}

.scanner__caption-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--c-primary);
  animation: dotBlink 1.4s ease-in-out infinite;
}

.parsing-side {
  min-width: 0;
}

.parsing-status {
  display: grid;
  gap: 4px;
}

.parsing-title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: var(--fs-h2);
  font-weight: 600;
  letter-spacing: -0.015em;
}

.parsing-desc {
  margin: 0;
  color: var(--c-ink-3);
  font-size: var(--fs-small);
  line-height: 1.6;
}

.parse-steps {
  display: grid;
  gap: 0;
  margin: var(--sp-4) 0 0;
  padding: 0;
  list-style: none;
  border-top: 1px solid var(--c-line);
}

.parse-step {
  position: relative;
  display: flex;
  align-items: flex-start;
  gap: 11px;
  padding: 12px 0;
  border-bottom: 1px solid var(--c-line);
}

.parse-step__marker {
  position: relative;
  display: grid;
  width: 20px;
  height: 20px;
  flex: none;
  place-items: center;
  margin-top: 1px;
  border: 1px solid var(--c-line-strong);
  border-radius: 50%;
  background: var(--c-surface);
  color: var(--c-ink-3);
  font-size: 11px;
}

.parse-step.is-done .parse-step__marker {
  border-color: var(--c-success-line);
  background: var(--c-success-bg);
  color: var(--c-success);
}

.parse-step.is-active .parse-step__marker {
  border-color: var(--c-primary);
  background: var(--c-primary-soft);
}

.parse-step__pulse {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--c-primary);
}

.parse-step.is-active .parse-step__marker::after {
  content: "";
  position: absolute;
  inset: -4px;
  border: 1px solid var(--c-primary-line);
  border-radius: 50%;
  animation: stepPing 1.8s var(--ease-out) infinite;
}

@keyframes stepPing {
  0% {
    opacity: 0.75;
    transform: scale(0.75);
  }
  100% {
    opacity: 0;
    transform: scale(1.35);
  }
}

.parse-step__body {
  display: grid;
  gap: 2px;
  min-width: 0;
  flex: 1;
}

.parse-step__body strong {
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
}

.parse-step:not(.is-done):not(.is-active) .parse-step__body strong {
  color: var(--c-ink-2);
}

.parse-step__body span {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.5;
}

.parse-step__aside {
  flex: none;
  padding-top: 2px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.parse-step.is-done .parse-step__aside {
  color: var(--c-success);
}

.parse-step__timer {
  color: var(--c-primary-strong);
  font-variant-numeric: tabular-nums;
}

.parsing-progress {
  height: 3px;
  margin-top: var(--sp-3);
  overflow: hidden;
  border-radius: 999px;
  background: var(--c-surface-3);
}

.parsing-progress span {
  display: block;
  width: 34%;
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
  animation: progressSweep 1.8s var(--ease-in-out) infinite;
}

@keyframes progressSweep {
  from {
    transform: translateX(-110%);
  }
  to {
    transform: translateX(310%);
  }
}

.parsing-tip {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-height: 54px;
  margin-top: var(--sp-4);
  padding: 10px 12px;
  border-left: 2px solid var(--c-primary-line);
  background: var(--c-surface-2);
}

.parsing-tip__icon {
  flex: none;
  margin-top: 1px;
  color: var(--c-primary);
  font-size: 14px;
}

.parsing-tip p {
  margin: 0;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.65;
}

.tip-swap-enter-active,
.tip-swap-leave-active {
  transition: opacity 200ms var(--ease-out), transform 200ms var(--ease-out);
}

.tip-swap-enter-from {
  opacity: 0;
  transform: translateY(4px);
}

.tip-swap-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.parsing-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: var(--sp-4);
}

.parsing-actions__meta {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

/* ---------- 解析结果 / 失败 ---------- */
.material-status {
  padding: var(--sp-5) var(--sp-6);
}

.material-status__row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-4);
}

.material-status__id {
  display: flex;
  align-items: flex-start;
  gap: 13px;
  min-width: 0;
}

.file-tile {
  width: 38px;
  height: 46px;
  font-size: 8px;
}

.material-status__copy {
  min-width: 0;
}

.material-status__copy .card__title {
  font-size: var(--fs-body);
}

.material-status__copy .card__desc {
  margin: 4px 0 0;
}

.material-status__actions {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}

.material-status__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 9px;
}

.status-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface-2);
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.6;
}

.status-chip--success {
  border-color: var(--c-success-line);
  background: var(--c-success-bg);
  color: var(--c-success);
}

.status-chip--muted {
  color: var(--c-ink-3);
}

.status-chip--danger {
  border-color: var(--c-danger-line);
  background: var(--c-danger-bg);
  color: var(--c-danger);
}

.material-status--failed {
  border-color: var(--c-danger-line);
}

.material-status__failed {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-top: var(--sp-4);
  padding-top: var(--sp-4);
  border-top: 1px solid var(--c-line);
}

.material-failure__icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
  border-radius: var(--r-xs);
  background: var(--c-danger-bg);
  color: var(--c-danger);
  font-size: 15px;
}

.material-status__failed .form-error {
  margin: 0;
}

.material-status__failed .field__hint {
  margin: 4px 0 0;
}

.confirm-grid {
  display: grid;
  gap: var(--sp-4);
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  animation: cardRise 360ms var(--ease-out) both;
}

.confirm-panel__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-4);
}

.confirm-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--sp-3);
  margin-top: var(--sp-4);
}

.confirm-actions__hint {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

@media (max-width: 1020px) {
  .upload-workbench {
    grid-template-columns: minmax(0, 1fr);
  }

  .upload-side {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 820px) {
  .upload-head {
    display: block;
  }

  .intake-rail {
    display: inline-flex;
    margin-top: var(--sp-4);
  }

  .parsing-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--sp-4);
  }

  .scanner {
    width: min(100%, 270px);
  }

  .scan-sheet {
    min-height: 250px;
  }
}

@media (max-width: 640px) {
  .upload-deck,
  .upload-side__panel,
  .parsing-studio,
  .material-status {
    padding: var(--sp-4);
  }

  .upload-side {
    grid-template-columns: minmax(0, 1fr);
  }

  .intake-rail {
    width: 100%;
    justify-content: space-between;
  }

  .intake-rail li {
    flex: 1;
    justify-content: center;
    padding: 7px 6px;
  }

  .dropzone {
    min-height: 240px;
    padding: var(--sp-5) var(--sp-4);
  }

  .dropzone.has-file {
    min-height: 112px;
    padding: var(--sp-4);
  }

  .dropzone__ready {
    display: none;
  }

  .upload-deck__actions {
    align-items: stretch;
  }

  .upload-deck__actions :deep(button) {
    width: 100%;
  }

  .parsing-head,
  .material-status__row {
    flex-direction: column;
  }

  .parsing-pill {
    align-self: flex-start;
  }

  .material-status__actions {
    justify-content: flex-start;
  }

  .material-status__row .material-status__actions {
    align-self: flex-start;
  }

  .parse-step__aside {
    display: none;
  }

  .parse-step.is-active .parse-step__aside {
    display: block;
  }
}

@media (prefers-reduced-motion: reduce) {
  .demo-loading,
  .demo-loading__bar span,
  .parsing-pill__dot,
  .scanner__caption-dot,
  .scan-sheet__lines span,
  .scan-sheet__figures span,
  .scan-beam,
  .parse-step.is-active .parse-step__marker::after,
  .parsing-progress span,
  .parsing-studio,
  .confirm-grid {
    animation: none;
  }

  .tip-swap-enter-active,
  .tip-swap-leave-active {
    transition: opacity 120ms linear;
  }

  .tip-swap-enter-from,
  .tip-swap-leave-to {
    transform: none;
  }
}
</style>
