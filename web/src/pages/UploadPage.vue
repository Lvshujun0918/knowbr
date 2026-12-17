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
const actionError = ref('')
const confirming = ref(false)
const demoLoading = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const isParsing = computed(() => material.value?.status === 'parsing')
const isParsed = computed(() => material.value?.status === 'parsed')
const isFailed = computed(() => material.value?.status === 'failed')
const evidence = computed(() => material.value?.evidence ?? null)

function stopPolling(): void {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function startPolling(id: string): void {
  stopPolling()
  pollTimer = setInterval(() => {
    void refreshMaterial(id)
  }, 1500)
}

async function refreshMaterial(id: string): Promise<void> {
  try {
    const res = await api.getMaterial(id)
    if (!material.value || material.value.id !== id) return
    material.value = res.material
    if (res.material.status !== 'parsing') stopPolling()
  } catch (err) {
    stopPolling()
    actionError.value = errorMessage(err)
  }
}

function onFileChange(e: Event): void {
  const input = e.target as HTMLInputElement
  selectedFile.value = input.files && input.files.length > 0 ? input.files[0] : null
  actionError.value = ''
}

async function uploadFile(): Promise<void> {
  actionError.value = ''
  if (!selectedFile.value) {
    actionError.value = '请先选择一个报告文件。'
    return
  }
  busy.value = true
  material.value = null
  stopPolling()
  try {
    const res = await api.createMaterialFile(selectedFile.value)
    material.value = res.material
    if (res.material.status === 'parsing') startPolling(res.material.id)
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    busy.value = false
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
  selectedFile.value = null
  fileInputKey.value += 1
}

const isDemo = computed(() => material.value?.isDemo === true)

async function loadDemoMaterial(): Promise<void> {
  demoLoading.value = true
  actionError.value = ''
  stopPolling()
  try {
    const res = await api.createDemoMaterial()
    material.value = res.material
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    demoLoading.value = false
  }
}

function exitDemo(): void {
  stopPolling()
  material.value = null
  actionError.value = ''
  selectedFile.value = null
  fileInputKey.value += 1
  void router.replace('/app')
}

watch(
  () => route.query.demo,
  (value) => {
    if (value === '1' && material.value?.isDemo !== true) void loadDemoMaterial()
  },
)

onMounted(() => {
  if (route.query.demo === '1') void loadDemoMaterial()
})

onBeforeUnmount(stopPolling)
</script>

<template>
  <div class="page upload-page">
    <header class="page-head">
      <h1 class="page-title">
        <span class="page-title__icon"><UIcon name="i-lucide-upload" /></span>
        上传报告材料
      </h1>
      <p class="page-lead">
        上传实验报告，系统先解析成证据卡，确认后进入对话。
        PDF、Word、图片由外部 MinerU 服务解析；Markdown、LaTeX（.tex）、TXT、IPYNB、DOCX 可本地解析并排版预览。
      </p>
    </header>

    <AlertBox v-if="actionError" kind="warning" title="上传或解析没有完成">
      {{ actionError }}
    </AlertBox>

    <section v-if="demoLoading" class="card demo-loading" aria-live="polite">
      <span class="spinner" aria-hidden="true"></span>
      <div>
        <h2 class="card__title">正在载入内置演示报告…</h2>
        <p class="card__desc">使用预置的人机 A Lab5 实验报告 PDF 与解析结果，稍候会自动显示证据卡。</p>
      </div>
    </section>

    <template v-else-if="!material">
      <section class="card upload-only">
        <h2 class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-cloud-upload" /></span>
          上传报告文件
        </h2>
        <p class="card__desc">
          支持 PDF、Word、图片、Markdown、LaTeX（.tex）、TXT、IPYNB、DOCX。上传前请自行去掉姓名、学号等个人信息。
        </p>
        <div class="field">
          <label class="field__label" for="upload-file">选择报告文件</label>
          <input
            :key="fileInputKey"
            id="upload-file"
            class="input"
            type="file"
            accept=".pdf,.docx,.doc,.txt,.md,.markdown,.py,.ipynb,.json,.csv,.tex,.png,.jpg,.jpeg,.webp"
            @change="onFileChange"
          />
          <p v-if="selectedFile" class="field__hint">已选择：{{ selectedFile.name }}（{{ Math.ceil(selectedFile.size / 1024) }} KB）</p>
        </div>
        <UButton type="button" color="primary" icon="i-lucide-upload" :disabled="busy || !selectedFile" :loading="busy" @click="uploadFile">
          {{ busy ? '正在上传…' : '上传并解析' }}
        </UButton>
        <p class="upload-note">
          解析不了 PDF/图片时可以改为上传 Markdown、TXT 或 DOCX 文本类文件。
        </p>
      </section>
    </template>

    <template v-else>
      <AlertBox v-if="isDemo" kind="info" title="演示模式">
        当前载入的是系统内置演示 PDF（浙大人机 A Lab5 实验报告），用于直接体验解析结果、证据卡与对话式学习。
      </AlertBox>

      <section class="card material-status">
        <div class="material-status__row">
          <div>
            <h2 class="card__title title-with-icon">
              <span class="title-icon"><UIcon name="i-lucide-file-text" /></span>
              {{ material.title || '报告材料' }}
              <span v-if="isDemo" class="tag tag--demo">演示报告</span>
            </h2>
            <p class="card__desc material-status__meta">
              {{ material.sourceName }} · {{ material.fileType || '文本' }}
              <template v-if="material.parseSource"> · 解析方式 {{ material.parseSource }}</template>
            </p>
          </div>
          <div class="material-status__actions">
            <UButton v-if="isDemo" :href="demoReportUrl" target="_blank" color="neutral" variant="outline" size="sm" icon="i-lucide-file-text">
              查看内置 PDF
            </UButton>
            <UButton type="button" color="neutral" variant="ghost" size="sm" icon="i-lucide-rotate-ccw" @click="isDemo ? exitDemo() : resetMaterial()">
              {{ isDemo ? '上传自己的报告' : '重新上传' }}
            </UButton>
          </div>
        </div>

        <p v-if="isParsing" class="state-inline material-status__parsing">
          <span class="spinner spinner--sm" aria-hidden="true"></span>
          正在用 MinerU 解析报告，可能需要十几秒，请稍候…
        </p>
        <div v-else-if="isFailed" class="material-status__failed">
          <p class="form-error" role="alert">{{ material.error || '解析失败。' }}</p>
          <p class="field__hint">可以换个文件重试，或上传 Markdown、TXT、DOCX 文本类文件。</p>
        </div>
      </section>

      <div v-if="isParsed" class="confirm-grid">
        <section class="card confirm-panel">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-badge-check" /></span>
            解析出的证据卡
          </h2>
          <p class="card__desc">
            通用证据卡不假设项目属于哪类任务；如果报告没有被归入既有任务画像，会按“通用项目”核对你的表述与报告证据。
          </p>
          <EvidenceCardView v-if="evidence" :evidence="evidence" />
          <p v-else class="state-inline">本次没有抽取到证据卡。</p>
          <div class="confirm-actions">
            <UButton type="button" color="primary" size="lg" icon="i-lucide-message-square-text" :loading="confirming" @click="confirmMaterial">
              {{ confirming ? '正在进入对话…' : '确认并进入对话' }}
            </UButton>
          </div>
        </section>

        <ReportPreview
          :content="material.markdown ?? ''"
          :file-type="material.fileType"
          title="解析出的报告正文"
        />
      </div>
    </template>
  </div>
</template>

<style scoped>
.upload-page {
  display: grid;
  gap: var(--sp-4);
}
.upload-page .page-head {
  margin-bottom: 0;
}
.upload-only {
  max-width: 720px;
  margin-inline: auto;
}
.upload-note {
  margin: var(--sp-3) 0 0;
  font-size: var(--fs-small);
  color: var(--c-ink-3);
}
.demo-loading {
  display: flex;
  align-items: center;
  gap: 14px;
}
.material-status__row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-4);
}
.material-status__actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}
.material-status__meta {
  font-family: var(--font-mono);
  font-size: var(--fs-caption);
}
.material-status__parsing {
  margin: var(--sp-3) 0 0;
}
.material-status__failed {
  margin-top: var(--sp-3);
}
.confirm-grid {
  display: grid;
  gap: var(--sp-4);
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
}
.confirm-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-3);
  margin-top: var(--sp-4);
}
</style>
