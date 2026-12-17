<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, ApiError } from '../api/client'
import { errorMessage } from '../lib/utils'
import type { Material } from '../types'
import AlertBox from '../components/AlertBox.vue'
import EvidenceCardView from '../components/EvidenceCardView.vue'

const router = useRouter()

const selectedFile = ref<File | null>(null)
const fileInputKey = ref(0)
const pasteTitle = ref('')
const pasteContent = ref('')

const material = ref<Material | null>(null)
const busy = ref(false)
const actionError = ref('')
const confirming = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const isParsing = computed(() => material.value?.status === 'parsing')
const isParsed = computed(() => material.value?.status === 'parsed')
const isFailed = computed(() => material.value?.status === 'failed')
const evidence = computed(() => material.value?.evidence ?? null)
const previewLines = computed(() => {
  const md = material.value?.markdown ?? ''
  return md.length > 12000 ? md.slice(0, 12000) + '\n…（仅预览前 12000 字符，对话时使用完整报告）' : md
})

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

async function parsePasted(): Promise<void> {
  actionError.value = ''
  if (pasteContent.value.trim() === '') {
    actionError.value = '请先粘贴报告文本。'
    return
  }
  busy.value = true
  material.value = null
  stopPolling()
  try {
    const res = await api.createMaterialText(pasteContent.value, pasteTitle.value)
    material.value = res.material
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
  pasteContent.value = ''
  pasteTitle.value = ''
}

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
        上传实验报告或直接粘贴文本，系统先解析成证据卡，确认后进入对话。
        PDF、Word、图片由外部 MinerU 服务解析；Markdown、TXT、IPYNB、DOCX 可本地解析。
      </p>
    </header>

    <AlertBox v-if="actionError" kind="warning" title="上传或解析没有完成">
      {{ actionError }}
    </AlertBox>

    <template v-if="!material">
      <div class="upload-grid">
        <section class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-cloud-upload" /></span>
            上传文件
          </h2>
          <p class="card__desc">
            支持 PDF、Word、图片、Markdown、TXT、IPYNB。上传前请自行去掉姓名、学号等个人信息。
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
            暂不支持图片/PDF 解析时，可以改用下方的粘贴文本；也可以回到
            <RouterLink to="/submit">旧版填表流程</RouterLink>。
          </p>
        </section>

        <section class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-clipboard-paste" /></span>
            或粘贴报告文本
          </h2>
          <div class="field">
            <label class="field__label" for="paste-title">报告名称（选填）</label>
            <UInput id="paste-title" v-model="pasteTitle" type="text" placeholder="例如：云图分类实验报告" class="w-full" />
          </div>
          <div class="field">
            <label class="field__label" for="paste-content">报告正文（Markdown 或纯文本）</label>
            <UTextarea
              id="paste-content"
              v-model="pasteContent"
              :rows="10"
              :ui="{ base: 'font-mono text-[13px] leading-relaxed' }"
              placeholder="把报告内容粘贴到这里；系统会在本地解析成证据卡，不调用外部服务。"
            class="w-full" />
          </div>
          <UButton type="button" color="neutral" variant="outline" icon="i-lucide-file-text" :disabled="busy || pasteContent.trim() === ''" :loading="busy" @click="parsePasted">
            {{ busy ? '正在解析…' : '解析粘贴文本' }}
          </UButton>
        </section>
      </div>
    </template>

    <template v-else>
      <section class="card material-status">
        <div class="material-status__row">
          <div>
            <h2 class="card__title title-with-icon">
              <span class="title-icon"><UIcon name="i-lucide-file-text" /></span>
              {{ material.title || '报告材料' }}
            </h2>
            <p class="card__desc material-status__meta">
              {{ material.sourceName }} · {{ material.fileType || '文本' }}
              <template v-if="material.parseSource"> · 解析方式 {{ material.parseSource }}</template>
            </p>
          </div>
          <UButton type="button" color="neutral" variant="ghost" size="sm" icon="i-lucide-rotate-ccw" @click="resetMaterial">重新上传</UButton>
        </div>

        <p v-if="isParsing" class="state-inline material-status__parsing">
          <span class="spinner spinner--sm" aria-hidden="true"></span>
          正在用 MinerU 解析报告，可能需要十几秒，请稍候…
        </p>
        <div v-else-if="isFailed" class="material-status__failed">
          <p class="form-error" role="alert">{{ material.error || '解析失败。' }}</p>
          <p class="field__hint">可以换个文件重试，或回到上方粘贴报告文本；报告原文粘贴后同样能生成证据卡并进入对话。</p>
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
            <UButton to="/submit" color="neutral" variant="ghost" icon="i-lucide-file-pen-line">改用旧版表单</UButton>
          </div>
        </section>

        <section class="card report-panel">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-scroll-text" /></span>
            当前报告
          </h2>
          <p class="card__desc">解析出的报告正文（预览）；进入对话后会在左侧完整显示。</p>
          <pre class="report-preview">{{ previewLines }}</pre>
        </section>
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
.upload-grid {
  display: grid;
  gap: var(--sp-4);
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
}
.upload-note {
  margin: var(--sp-3) 0 0;
  font-size: var(--fs-small);
  color: var(--c-ink-3);
}
.material-status__row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-4);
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
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  align-items: start;
}
.confirm-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-3);
  margin-top: var(--sp-4);
}
.report-preview {
  max-height: 62vh;
  overflow: auto;
  margin: 0;
  padding: var(--sp-4);
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  font-family: var(--font-mono);
  font-size: var(--fs-small);
  line-height: 1.65;
  white-space: pre-wrap;
  word-break: break-word;
}
@media (max-width: 900px) {
  .upload-grid,
  .confirm-grid {
    grid-template-columns: 1fr;
  }
}
</style>
