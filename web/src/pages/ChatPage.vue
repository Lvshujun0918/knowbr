<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api, ApiError, downloadSummary } from '../api/client'
import { errorMessage } from '../lib/utils'
import { renderReportInline, renderReportText } from '../lib/report'
import type {
  AnswerProcessPayload,
  ChatAgentInfo,
  ChatMessage,
  ChatResponse,
  Diagnosis,
  Hint,
  Revision,
  Session,
  Summary,
  TransferState,
} from '../types'
import AlertBox from '../components/AlertBox.vue'
import EvidenceCardView from '../components/EvidenceCardView.vue'
import ReportPreview from '../components/ReportPreview.vue'

const props = defineProps<{ id: string }>()
const router = useRouter()

const session = ref<Session | null>(null)
const messages = ref<ChatMessage[]>([])
const lastAgent = ref<ChatAgentInfo | null>(null)
const loading = ref(true)
const loadError = ref('')
const actionError = ref('')
const sending = ref(false)
const progressText = ref('')
const liveReply = ref('')
const liveCapability = ref('')
const liveFields = reactive<Record<string, string>>({})
const liveHasFields = computed(() => Object.keys(liveFields).length > 0)
type PendingKind = '' | 'answer' | 'diagnosis' | 'hint' | 'revision' | 'transfer' | 'transfer_answer' | 'summary'
const pendingKind = ref<PendingKind>('')
const exporting = ref<'' | 'md' | 'txt'>('')

const pendingLabel = computed(() => {
  switch (pendingKind.value) {
    case 'answer':
      return '正在组织回答…'
    case 'diagnosis':
      return '正在核对你的解释与报告证据…'
    case 'hint':
      return '正在生成下一级提示…'
    case 'revision':
      return '正在分析修正解释…'
    case 'transfer':
      return '正在生成迁移测试题…'
    case 'transfer_answer':
      return '正在评分迁移答案…'
    case 'summary':
      return '正在生成学习反馈…'
    default:
      return ''
  }
})
const input = ref('')
const composerMode = ref<'ask' | 'revision'>('ask')
const transferAnswers = reactive<Record<number, string>>({})
const transferRationales = reactive<Record<number, string>>({})
const listRef = ref<HTMLDivElement | null>(null)

interface InputTrace {
  startedAt: number | null
  inputEvents: number
  pasteCount: number
  pastedChars: number
}

function emptyTrace(): InputTrace {
  return { startedAt: null, inputEvents: 0, pasteCount: 0, pastedChars: 0 }
}

const composerTrace = ref<InputTrace>(emptyTrace())
const transferTraces = reactive<Record<number, InputTrace>>({})

function traceForTransfer(messageId: number): InputTrace {
  if (!transferTraces[messageId]) transferTraces[messageId] = emptyTrace()
  return transferTraces[messageId]
}

function markTraceInput(trace: InputTrace): void {
  if (trace.startedAt === null) trace.startedAt = Date.now()
  trace.inputEvents += 1
}

function markTracePaste(trace: InputTrace, event: Event): void {
  const text = (event as ClipboardEvent).clipboardData?.getData('text') ?? ''
  if (!text) return
  if (trace.startedAt === null) trace.startedAt = Date.now()
  trace.pasteCount += 1
  trace.pastedChars += Array.from(text).length
}

function buildProcess(trace: InputTrace): AnswerProcessPayload {
  return {
    elapsedMs: trace.startedAt === null ? 0 : Math.max(0, Date.now() - trace.startedAt),
    inputEvents: trace.inputEvents,
    pasteCount: trace.pasteCount,
    pastedChars: trace.pastedChars,
  }
}

function resetTransferTraces(): void {
  for (const key of Object.keys(transferTraces)) delete transferTraces[Number(key)]
  for (const key of Object.keys(transferRationales)) delete transferRationales[Number(key)]
}

function onComposerInput(): void {
  markTraceInput(composerTrace.value)
}

function onComposerPaste(event: Event): void {
  markTracePaste(composerTrace.value, event)
}

function onTransferInput(messageId: number): void {
  markTraceInput(traceForTransfer(messageId))
}

function onTransferPaste(messageId: number, event: Event): void {
  markTracePaste(traceForTransfer(messageId), event)
}

const demoStarter = computed(() =>
  session.value?.material?.sourceName === 'classification-report.pdf'
    ? '我的模型准确率达到 90%，所以我认为模型效果很好，可以直接用来分派报修工单了。'
    : '我认为 LSTM 的训练损失从 1.72 平稳下降到 1.42，说明训练稳定、梯度裁剪有效，模型可以直接用于任意长度的文本生成。',
)

const inline = (text: string | undefined | null): string => renderReportInline(text ?? '')
const rich = (text: string | undefined | null): string => renderReportText(text ?? '')

const evidence = computed(() => session.value?.material?.evidence ?? null)
const reportMarkdown = computed(() => session.value?.material?.markdown ?? '')
const hasExplanation = computed(() => (session.value?.experiment.studentInitialExplanation ?? '').trim() !== '')
const transfer = computed<TransferState | null>(() => session.value?.transfer ?? null)
const canHint = computed(() => (session.value?.hints.length ?? 0) < 3 && hasExplanation.value)
const canStartTransfer = computed(() => hasExplanation.value && !transfer.value?.itemId)
const canComplete = computed(() => !!transfer.value?.answered && session.value?.status !== 'completed')

function asDiagnosis(m: ChatMessage): Diagnosis {
  return (m.payload ?? {}) as Diagnosis
}
function asHint(m: ChatMessage): Hint {
  return (m.payload ?? {}) as Hint
}
function asRevision(m: ChatMessage): { revision: Revision; improved: boolean } {
  return (m.payload ?? {}) as { revision: Revision; improved: boolean }
}
function asTransfer(m: ChatMessage): TransferState {
  return (m.payload ?? {}) as TransferState
}
function asSummary(m: ChatMessage): { summary: Summary; markdown: string } {
  return (m.payload ?? {}) as { summary: Summary; markdown: string }
}

const revisionProgressLabel: Record<string, string> = {
  improved: '有修正',
  partial: '部分修正',
  none: '尚未修正',
}

function scrollToBottom(): void {
  const el = listRef.value
  if (el) el.scrollTop = el.scrollHeight
}

function applyResponse(res: ChatResponse): void {
  pendingKind.value = ''
  session.value = res.session
  messages.value = res.messages
  if (res.agent) lastAgent.value = res.agent
  void nextTick(scrollToBottom)
}

function handleDelta(delta: { capability?: string; field?: string; text?: string }): void {
  if (!delta.text) return
  const capability = delta.capability ?? ''
  if (liveCapability.value !== capability) {
    liveCapability.value = capability
    liveReply.value = ''
    clearLiveFields()
  }
  if (delta.field) {
    liveFields[delta.field] = (liveFields[delta.field] ?? '') + delta.text
  } else {
    liveReply.value += delta.text
  }
  void nextTick(scrollToBottom)
}

function clearLiveFields(): void {
  for (const key of Object.keys(liveFields)) delete liveFields[key]
}

function clearLiveReply(): void {
  liveReply.value = ''
  liveCapability.value = ''
  clearLiveFields()
}

function liveField(path: string): string {
  return liveFields[path] ?? ''
}

function liveIndexes(field: string): number[] {
  const prefix = `${field}[`
  const set = new Set<number>()
  for (const key of Object.keys(liveFields)) {
    if (!key.startsWith(prefix)) continue
    const end = key.indexOf(']')
    if (end <= prefix.length) continue
    const n = Number(key.slice(prefix.length, end))
    if (Number.isFinite(n)) set.add(n)
  }
  return [...set].sort((a, b) => a - b)
}

function liveList(field: string): string[] {
  return liveIndexes(field)
    .map((i) => liveFields[`${field}[${i}]`] ?? '')
    .filter((v) => v !== '')
}

function liveAt(field: string, idx: number, sub = ''): string {
  return liveFields[`${field}[${idx}]${sub ? `.${sub}` : ''}`] ?? ''
}

function liveRubricTitle(idx: number): string {
  return session.value?.transfer?.rubric?.[idx]?.title || `维度 ${idx + 1}`
}

const liveClaimIndexes = computed(() => liveIndexes('claims'))
const liveRubricIndexes = computed(() => liveIndexes('rubric'))
const liveDimensionIndexes = computed(() => liveIndexes('dimensions'))

function agentDurationLabel(agent: ChatAgentInfo): string {
  const ms = agent.step.durationMs ?? 0
  return ms > 0 ? `${(ms / 1000).toFixed(1)}s` : '规则即时'
}

async function loadChat(): Promise<void> {
  loading.value = true
  loadError.value = ''
  lastAgent.value = null
  pendingKind.value = ''
  clearLiveReply()
  composerTrace.value = emptyTrace()
  resetTransferTraces()
  try {
    const res = await api.getChat(props.id)
    applyResponse(res)
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function send(): Promise<void> {
  const text = input.value.trim()
  if (text === '' || sending.value) return
  actionError.value = ''
  sending.value = true
  progressText.value = ''
  clearLiveReply()
  pendingKind.value =
    composerMode.value === 'revision' && hasExplanation.value
      ? 'revision'
      : !hasExplanation.value
        ? 'diagnosis'
        : 'answer'
  void nextTick(scrollToBottom)
  const onProgress = (p: { message?: string }): void => {
    if (p.message) progressText.value = p.message
  }
  try {
    const process = buildProcess(composerTrace.value)
    const res =
      composerMode.value === 'revision' && hasExplanation.value
        ? await api.postChatAction(props.id, 'revision', { content: text, process }, onProgress, handleDelta)
        : await api.postChat(props.id, text, onProgress, handleDelta, process)
    clearLiveReply()
    applyResponse(res)
    input.value = ''
    composerTrace.value = emptyTrace()
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    sending.value = false
    progressText.value = ''
    pendingKind.value = ''
    clearLiveReply()
  }
}

async function runAction(
  action: 'hint' | 'transfer' | 'transfer_answer' | 'complete',
  payload: { answer?: string; rationale?: string; process?: AnswerProcessPayload } = {},
): Promise<void> {
  if (sending.value) return
  actionError.value = ''
  sending.value = true
  progressText.value = ''
  clearLiveReply()
  pendingKind.value =
    action === 'hint' ? 'hint' : action === 'transfer' ? 'transfer' : action === 'transfer_answer' ? 'transfer_answer' : 'summary'
  void nextTick(scrollToBottom)
  try {
    const res = await api.postChatAction(
      props.id,
      action,
      payload,
      (progress) => {
        if (progress.message) progressText.value = progress.message
      },
      handleDelta,
    )
    clearLiveReply()
    applyResponse(res)
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    sending.value = false
    progressText.value = ''
    pendingKind.value = ''
    clearLiveReply()
  }
}

async function downloadExport(format: 'md' | 'txt'): Promise<void> {
  if (!session.value || exporting.value !== '') return
  actionError.value = ''
  exporting.value = format
  try {
    await downloadSummary(
      session.value.id,
      format,
      session.value.experiment.experimentTitle || '学习反馈',
      (progress) => {
        if (progress.message) progressText.value = progress.message
      },
    )
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    exporting.value = ''
    progressText.value = ''
  }
}

async function submitTransferAnswer(messageId: number): Promise<void> {
  const answer = (transferAnswers[messageId] ?? '').trim()
  if (answer === '') {
    actionError.value = '请先写下你的迁移题答案，参考答案会在提交后显示。'
    return
  }
  const rationale = (transferRationales[messageId] ?? '').trim()
  if (rationale === '') {
    actionError.value = '请再用一句话说明你答案的主要依据，再提交。'
    return
  }
  const process = buildProcess(traceForTransfer(messageId))
  await runAction('transfer_answer', { answer, rationale, process })
  if (actionError.value === '') {
    transferTraces[messageId] = emptyTrace()
    delete transferRationales[messageId]
  }
}

function onComposerKeydown(e: KeyboardEvent): void {
  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
    e.preventDefault()
    void send()
  }
}

onMounted(() => {
  void loadChat()
})

watch(
  () => props.id,
  () => {
    void loadChat()
  },
)

watch(
  () => messages.value.length,
  () => {
    void nextTick(scrollToBottom)
  },
)

watch(pendingKind, () => {
  void nextTick(scrollToBottom)
})

</script>

<template>
  <div class="page chat-page">
    <header class="chat-head">
      <UButton type="button" color="neutral" variant="ghost" size="sm" icon="i-lucide-arrow-left" @click="router.push('/app')">重新上传</UButton>
      <div class="chat-head__title">
        <h1 class="page-title">
          <span class="page-title__icon"><UIcon name="i-lucide-message-square-text" /></span>
          {{ session?.experiment.experimentTitle || '对话学习' }}
        </h1>
        <p v-if="session" class="chat-head__meta">
          <span class="tag tag--category">{{ session.diagnosis?.taskTypeLabel || '通用项目' }}</span>
          <span class="chat-head__mode">{{ session.modeLabel }}</span>
        </p>
      </div>
      <UButton to="/records" color="neutral" variant="ghost" size="sm" icon="i-lucide-clipboard-list">学习记录</UButton>
    </header>

    <AlertBox v-if="loadError" kind="warning" title="加载对话失败">{{ loadError }}</AlertBox>

    <div v-else-if="loading" class="card state-inline">
      <span class="spinner spinner--sm" aria-hidden="true"></span> 正在加载对话…
    </div>

    <div v-else-if="session" class="chat-layout">
      <div v-if="session.isDemo" class="chat-demo-banner">
        <AlertBox kind="info" title="演示模式">{{ session.dataNotice || '当前是系统内置演示报告，用于体验对话式学习完整流程。' }}</AlertBox>
      </div>

      <aside class="chat-left">
        <section class="card project-card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-folder-open" /></span>
            项目与报告
          </h2>
          <dl class="project-facts">
            <template v-if="session.experiment.experimentGoal">
              <dt>目标</dt>
              <dd v-html="inline(session.experiment.experimentGoal)"></dd>
            </template>
            <template v-if="session.experiment.datasetDescription">
              <dt>数据</dt>
              <dd v-html="inline(session.experiment.datasetDescription)"></dd>
            </template>
            <template v-if="session.material">
              <dt>来源</dt>
              <dd>{{ session.material.sourceName }}</dd>
            </template>
          </dl>
        </section>

        <EvidenceCardView v-if="evidence" :evidence="evidence" />

        <ReportPreview
          v-if="reportMarkdown"
          :content="reportMarkdown"
          :file-type="session.material?.fileType"
          title="当前报告"
          max-height="58vh"
        />
      </aside>

      <main class="chat-right card">
        <div v-if="lastAgent" class="chat-agent-strip" :title="lastAgent.step.reason">
          <span class="chat-agent-strip__label">智能体决策</span>
          <span class="tag tag--category">{{ lastAgent.step.actionLabel || lastAgent.step.action }}</span>
          <span class="chat-agent-strip__meta">
            {{ lastAgent.step.engineLabel || lastAgent.step.engine || 'rule' }} · {{ agentDurationLabel(lastAgent) }}
          </span>
          <span class="chat-agent-strip__exec">{{ lastAgent.executed ? '已执行' : '建议下一步' }}</span>
        </div>
        <div ref="listRef" class="chat-messages" aria-live="polite">
          <div v-for="msg in messages" :key="msg.id" class="chat-row" :class="`chat-row--${msg.role}`">
            <template v-if="msg.kind === 'text'">
              <div
                class="chat-bubble rich-text"
                :class="msg.role === 'user' ? 'chat-bubble--user' : 'chat-bubble--assistant'"
                v-html="rich(msg.content)"
              ></div>
            </template>

            <template v-else-if="msg.kind === 'diagnosis'">
              <article class="msg-card">
                <header class="msg-card__head">
                  <span>学习诊断 · {{ asDiagnosis(msg).taskTypeLabel }}</span>
                  <span class="msg-card__muted">{{ asDiagnosis(msg).masteryLabel }}</span>
                </header>
                <div class="msg-card__main rich-text" v-html="rich(asDiagnosis(msg).mainIssue)"></div>
                <div v-if="asDiagnosis(msg).reasoning" class="msg-card__text rich-text" v-html="rich(asDiagnosis(msg).reasoning)"></div>
                <ul v-if="(asDiagnosis(msg).claims ?? []).length > 0" class="msg-card__list">
                  <li v-for="c in asDiagnosis(msg).claims ?? []" :key="c.id">
                    <strong>{{ c.statusLabel }}</strong>：<span v-html="inline(c.quote)"></span>
                    <div class="msg-card__muted rich-text" v-html="rich(c.judgment)"></div>
                    <div v-if="c.nextQuestion" class="msg-card__muted rich-text">
                      <span>追问：</span><span v-html="inline(c.nextQuestion)"></span>
                    </div>
                  </li>
                </ul>
                <div v-if="asDiagnosis(msg).nextStep" class="msg-card__next rich-text">
                  <span>下一步：</span><span v-html="inline(asDiagnosis(msg).nextStep)"></span>
                </div>
              </article>
            </template>

            <template v-else-if="msg.kind === 'hint'">
              <article class="msg-card msg-card--hint">
                <header class="msg-card__head">
                  <span>第 {{ asHint(msg).level }} 级提示</span>
                  <span class="msg-card__muted">{{ asHint(msg).source === 'llm' ? '大模型生成' : '规则模板' }}</span>
                </header>
                <div class="msg-card__main rich-text" v-html="rich(asHint(msg).content)"></div>
                <div v-if="asHint(msg).why" class="msg-card__muted rich-text">
                  <span>为什么给这条：</span><span v-html="inline(asHint(msg).why)"></span>
                </div>
                <div v-if="asHint(msg).targetKnowledge" class="msg-card__muted rich-text">
                  <span>针对知识点：</span><span v-html="inline(asHint(msg).targetKnowledge)"></span>
                </div>
              </article>
            </template>

            <template v-else-if="msg.kind === 'revision'">
              <article class="msg-card">
                <header class="msg-card__head">
                  <span>修正反馈</span>
                  <span class="msg-card__muted">
                    {{ asRevision(msg).revision?.source === 'llm' ? '大模型分析' : '规则证据组' }} · {{ revisionProgressLabel[asRevision(msg).revision?.progress] || asRevision(msg).revision?.progress }}
                  </span>
                </header>
                <div class="msg-card__main rich-text" v-html="rich(asRevision(msg).revision?.feedback)"></div>
                <ul v-if="(asRevision(msg).revision?.points ?? []).length > 0" class="msg-card__list">
                  <li v-for="(p, i) in asRevision(msg).revision?.points ?? []" :key="i" v-html="inline(p)"></li>
                </ul>
                <div v-if="(asRevision(msg).revision?.missingKeywords ?? []).length > 0" class="msg-card__muted rich-text">
                  <span>还可以补充：</span><span v-html="inline((asRevision(msg).revision?.missingKeywords ?? []).join('、'))"></span>
                </div>
              </article>
            </template>

            <template v-else-if="msg.kind === 'transfer_question'">
              <article class="msg-card msg-card--transfer">
                <header class="msg-card__head">
                  <span>迁移测试 · {{ asTransfer(msg).topic }}</span>
                  <span class="msg-card__muted">{{ asTransfer(msg).taskTypeLabel }}</span>
                </header>
                <div class="msg-card__text rich-text" v-html="rich(asTransfer(msg).context)"></div>
                <div class="msg-card__main rich-text" v-html="rich(asTransfer(msg).question)"></div>
                <ul v-if="(asTransfer(msg).rubric ?? []).length > 0" class="msg-card__list msg-card__list--inline">
                  <li v-for="r in asTransfer(msg).rubric ?? []" :key="r.code" v-html="inline(r.title)"></li>
                </ul>
                <div class="msg-card__muted rich-text" v-html="inline(asTransfer(msg).answerRequirement)"></div>
                <div class="transfer-answer">
                  <UTextarea
                    v-model="transferAnswers[msg.id]"
                    class="w-full"
                    :rows="4"
                    :disabled="sending || !!transfer?.answered"
                    placeholder="先独立写下你的答案；提交后系统才会显示参考答案。"
                    @input="onTransferInput(msg.id)"
                    @paste="onTransferPaste(msg.id, $event)"
                  />
                  <UTextarea
                    v-model="transferRationales[msg.id]"
                    class="w-full"
                    :rows="2"
                    :disabled="sending || !!transfer?.answered"
                    placeholder="再用一句话说明你答案的主要依据（提交后与答案一起留存）"
                    @input="onTransferInput(msg.id)"
                    @paste="onTransferPaste(msg.id, $event)"
                  />
                  <p class="msg-card__muted">系统会记录输入时长与粘贴情况供教师复核，请独立作答。</p>
                  <UButton
                    type="button"
                    color="primary"
                    size="sm"
                    icon="i-lucide-send"
                    :disabled="
                      sending ||
                      !!transfer?.answered ||
                      (transferAnswers[msg.id] ?? '').trim() === '' ||
                      (transferRationales[msg.id] ?? '').trim() === ''
                    "
                    @click="submitTransferAnswer(msg.id)"
                  >
                    提交答案
                  </UButton>
                </div>
                <div class="msg-card__muted rich-text" v-html="inline(asTransfer(msg).disclaimer)"></div>
              </article>
            </template>

            <template v-else-if="msg.kind === 'transfer_result'">
              <article class="msg-card msg-card--transfer">
                <header class="msg-card__head">
                  <span>迁移评分</span>
                  <span class="msg-card__muted">{{ asTransfer(msg).scoringSource === 'llm' ? '大模型评分' : '规则评分' }} · {{ asTransfer(msg).scoreLabel }}</span>
                </header>
                <p v-if="asTransfer(msg).scoreSummary" class="msg-card__text">{{ asTransfer(msg).scoreSummary }}</p>
                <div v-if="asTransfer(msg).rationale" class="msg-card__muted rich-text">
                  <span>我的理由：</span><span v-html="inline(asTransfer(msg).rationale)"></span>
                </div>
                <ul v-if="(asTransfer(msg).rubricFeedback ?? []).length > 0" class="msg-card__list">
                  <li v-for="f in asTransfer(msg).rubricFeedback ?? []" :key="f.code">
                    <strong>{{ f.score }} / {{ f.maxScore }}</strong>
                    <span v-html="inline(f.title)"></span>：<span v-html="inline(f.reason)"></span>
                  </li>
                </ul>
                <details v-if="asTransfer(msg).referenceAnswer" class="msg-card__details">
                  <summary>参考答案与要点</summary>
                  <div class="msg-card__text rich-text" v-html="rich(asTransfer(msg).referenceAnswer)"></div>
                  <ul v-if="(asTransfer(msg).expectedPoints ?? []).length > 0" class="msg-card__list">
                    <li v-for="(p, i) in asTransfer(msg).expectedPoints ?? []" :key="i" v-html="inline(p)"></li>
                  </ul>
                </details>
                <div class="msg-card__muted rich-text" v-html="inline(asTransfer(msg).disclaimer)"></div>
              </article>
            </template>

            <template v-else-if="msg.kind === 'summary'">
              <article class="msg-card">
                <header class="msg-card__head">
                  <span>学习反馈</span>
                  <span class="msg-card__muted">{{ asSummary(msg).summary?.modeLabel }}</span>
                </header>
                <div class="msg-card__main rich-text" v-html="rich(asSummary(msg).summary?.mainIssue)"></div>
                <div class="msg-card__text rich-text" v-html="rich(asSummary(msg).summary?.teacherSummary)"></div>
                <ul v-if="(asSummary(msg).summary?.studentNextSteps ?? []).length > 0" class="msg-card__list">
                  <li v-for="(s, i) in asSummary(msg).summary?.studentNextSteps ?? []" :key="i" v-html="inline(s)"></li>
                </ul>
                <div class="summary-actions">
                  <UButton
                    type="button"
                    :loading="exporting === 'md'"
                    :disabled="exporting !== ''"
                    color="neutral"
                    variant="outline"
                    size="sm"
                    icon="i-lucide-download"
                    @click="downloadExport('md')"
                  >
                    导出 Markdown
                  </UButton>
                  <UButton
                    type="button"
                    :loading="exporting === 'txt'"
                    :disabled="exporting !== ''"
                    color="neutral"
                    variant="ghost"
                    size="sm"
                    icon="i-lucide-download"
                    @click="downloadExport('txt')"
                  >
                    导出 TXT
                  </UButton>
                </div>
              </article>
            </template>
          </div>

          <div v-if="liveReply" class="chat-row chat-row--assistant">
            <div class="chat-bubble chat-bubble--assistant live-reply">{{ liveReply }}<span class="live-cursor" aria-hidden="true"></span></div>
          </div>

          <article v-if="liveHasFields && liveCapability === 'diagnosis.analyze'" class="msg-card msg-card--live" role="status" aria-live="polite">
            <header class="msg-card__head">
              <span>学习诊断 · {{ session?.diagnosis?.taskTypeLabel || '生成中' }}</span>
              <span class="msg-card__muted">大模型生成中…</span>
            </header>
            <div v-if="liveField('mainIssue')" class="msg-card__main rich-text">{{ liveField('mainIssue') }}</div>
            <div v-if="liveField('reasoning')" class="msg-card__text rich-text">{{ liveField('reasoning') }}</div>
            <ul v-if="liveClaimIndexes.length > 0" class="msg-card__list">
              <li v-for="idx in liveClaimIndexes" :key="idx">
                <div v-if="liveAt('claims', idx, 'quote')" class="msg-card__muted rich-text">“{{ liveAt('claims', idx, 'quote') }}”</div>
                <div class="rich-text">{{ liveAt('claims', idx, 'judgment') }}</div>
                <div v-if="liveAt('claims', idx, 'nextQuestion')" class="msg-card__muted rich-text">
                  <span>追问：</span>{{ liveAt('claims', idx, 'nextQuestion') }}
                </div>
              </li>
            </ul>
            <div v-if="liveField('nextStep')" class="msg-card__next rich-text">
              <span>下一步：</span>{{ liveField('nextStep') }}
            </div>
          </article>

          <article v-else-if="liveHasFields && liveCapability === 'hint.generate'" class="msg-card msg-card--hint msg-card--live" role="status" aria-live="polite">
            <header class="msg-card__head">
              <span>第 {{ session?.hintState?.nextLevel ?? 1 }} 级提示</span>
              <span class="msg-card__muted">大模型生成中…</span>
            </header>
            <div v-if="liveField('content')" class="msg-card__main rich-text">{{ liveField('content') }}</div>
            <div v-if="liveField('why')" class="msg-card__muted rich-text">
              <span>为什么给这条：</span>{{ liveField('why') }}
            </div>
            <div v-if="liveField('targetKnowledge')" class="msg-card__muted rich-text">
              <span>针对知识点：</span>{{ liveField('targetKnowledge') }}
            </div>
          </article>

          <article v-else-if="liveHasFields && liveCapability === 'revision.assess'" class="msg-card msg-card--live" role="status" aria-live="polite">
            <header class="msg-card__head">
              <span>修正反馈</span>
              <span class="msg-card__muted">大模型分析中…</span>
            </header>
            <div v-if="liveField('feedback')" class="msg-card__main rich-text">{{ liveField('feedback') }}</div>
            <ul v-if="liveList('points').length > 0" class="msg-card__list">
              <li v-for="(point, idx) in liveList('points')" :key="idx">{{ point }}</li>
            </ul>
            <div v-if="liveList('stillMissing').length > 0" class="msg-card__muted rich-text">
              <span>还可以补充：</span>{{ liveList('stillMissing').join('、') }}
            </div>
          </article>

          <article v-else-if="liveHasFields && liveCapability === 'transfer.generate'" class="msg-card msg-card--transfer msg-card--live" role="status" aria-live="polite">
            <header class="msg-card__head">
              <span>迁移测试 · {{ liveField('topic') || liveField('scenario') || '生成中' }}</span>
              <span class="msg-card__muted">{{ liveField('knowledgePoint') || '大模型出题中…' }}</span>
            </header>
            <div v-if="liveField('context')" class="msg-card__text rich-text">{{ liveField('context') }}</div>
            <div v-if="liveField('question')" class="msg-card__main rich-text">{{ liveField('question') }}</div>
            <ul v-if="liveRubricIndexes.length > 0" class="msg-card__list msg-card__list--inline">
              <li v-for="idx in liveRubricIndexes" :key="idx">{{ liveAt('rubric', idx, 'title') }}</li>
            </ul>
            <div v-if="liveField('answerRequirement')" class="msg-card__muted rich-text">{{ liveField('answerRequirement') }}</div>
          </article>

          <article v-else-if="liveHasFields && liveCapability === 'transfer.score'" class="msg-card msg-card--transfer msg-card--live" role="status" aria-live="polite">
            <header class="msg-card__head">
              <span>迁移评分</span>
              <span class="msg-card__muted">大模型评分中…</span>
            </header>
            <p v-if="liveField('summary')" class="msg-card__text">{{ liveField('summary') }}</p>
            <ul v-if="liveDimensionIndexes.length > 0" class="msg-card__list">
              <li v-for="idx in liveDimensionIndexes" :key="idx">
                <strong>{{ liveRubricTitle(idx) }}</strong>：<span class="rich-text">{{ liveAt('dimensions', idx, 'reason') }}</span>
              </li>
            </ul>
            <div v-if="liveList('missingPoints').length > 0" class="msg-card__muted rich-text">
              尚未覆盖：{{ liveList('missingPoints').join('、') }}
            </div>
          </article>

          <template v-if="pendingKind && !liveReply && !liveHasFields">
            <div v-if="pendingKind === 'answer'" class="chat-row chat-row--assistant">
              <div class="chat-bubble chat-bubble--assistant msg-skeleton msg-skeleton--bubble" role="status" aria-live="polite">
                <span class="skeleton-status">
                  <span class="spinner spinner--sm skeleton-spinner" aria-hidden="true"></span>
                  {{ progressText || pendingLabel }}
                </span>
                <span class="skeleton-line" style="width: 88%"></span>
                <span class="skeleton-line" style="width: 70%"></span>
                <span class="skeleton-line" style="width: 44%"></span>
              </div>
            </div>
            <article v-else class="msg-card msg-skeleton" role="status" aria-live="polite">
              <header class="msg-card__head">
                <span class="skeleton-status">
                  <span class="spinner spinner--sm skeleton-spinner" aria-hidden="true"></span>
                  {{ pendingLabel }}
                </span>
                <span class="msg-card__muted">{{ progressText || '处理中' }}</span>
              </header>
              <template v-if="pendingKind === 'diagnosis'">
                <span class="skeleton-line" style="width: 74%"></span>
                <span class="skeleton-line" style="width: 94%"></span>
                <span class="skeleton-line" style="width: 84%"></span>
                <div class="skeleton-block">
                  <span class="skeleton-line" style="width: 36%"></span>
                  <span class="skeleton-line" style="width: 90%"></span>
                  <span class="skeleton-line" style="width: 72%"></span>
                </div>
                <div class="skeleton-block">
                  <span class="skeleton-line" style="width: 42%"></span>
                  <span class="skeleton-line" style="width: 82%"></span>
                </div>
                <span class="skeleton-chip" style="width: 62%"></span>
              </template>
              <template v-else-if="pendingKind === 'hint' || pendingKind === 'revision' || pendingKind === 'summary'">
                <span class="skeleton-line" style="width: 82%"></span>
                <span class="skeleton-line" style="width: 64%"></span>
                <span class="skeleton-line" style="width: 52%"></span>
                <span class="skeleton-line" style="width: 34%"></span>
              </template>
              <template v-else-if="pendingKind === 'transfer'">
                <span class="skeleton-line" style="width: 92%"></span>
                <span class="skeleton-line" style="width: 86%"></span>
                <span class="skeleton-line" style="width: 95%"></span>
                <div class="skeleton-chips">
                  <span class="skeleton-chip"></span>
                  <span class="skeleton-chip"></span>
                  <span class="skeleton-chip"></span>
                </div>
                <div class="skeleton-block">
                  <span class="skeleton-line" style="width: 68%"></span>
                </div>
              </template>
              <template v-else-if="pendingKind === 'transfer_answer'">
                <span class="skeleton-line" style="width: 62%"></span>
                <div class="skeleton-chips">
                  <span class="skeleton-chip"></span>
                  <span class="skeleton-chip"></span>
                  <span class="skeleton-chip"></span>
                </div>
                <span class="skeleton-line" style="width: 46%"></span>
              </template>
            </article>
          </template>

          <p v-if="messages.length === 0 && !liveReply && !pendingKind" class="state-inline">还没有对话，先在下方开始吧。</p>
        </div>

        <div v-if="actionError" class="chat-error" role="alert">{{ actionError }}</div>

        <div class="chat-actions">
          <UButton
            v-if="canHint"
            type="button"
            color="neutral"
            variant="outline"
            size="sm"
            icon="i-lucide-lightbulb"
            :disabled="sending"
            @click="runAction('hint')"
          >
            给我下一级提示（{{ session.hintState?.nextLevel ?? 1 }} 级）
          </UButton>
          <UButton
            v-if="canStartTransfer"
            type="button"
            color="neutral"
            variant="outline"
            size="sm"
            icon="i-lucide-repeat-2"
            :disabled="sending"
            @click="runAction('transfer')"
          >
            进入迁移测试
          </UButton>
          <UButton
            v-if="canComplete"
            type="button"
            color="primary"
            size="sm"
            icon="i-lucide-check-check"
            :disabled="sending"
            @click="runAction('complete')"
          >
            完成本次学习
          </UButton>
        </div>

        <div class="chat-composer">
          <div v-if="hasExplanation" class="composer-tabs">
            <button
              type="button"
              class="composer-tab"
              :class="{ 'is-active': composerMode === 'ask' }"
              @click="composerMode = 'ask'"
            >
              <UIcon name="i-lucide-message-circle" />
              提问
            </button>
            <button
              type="button"
              class="composer-tab"
              :class="{ 'is-active': composerMode === 'revision' }"
              @click="composerMode = 'revision'"
            >
              <UIcon name="i-lucide-square-pen" />
              提交修正解释
            </button>
          </div>
          <p v-else class="composer-hint">首条回复会作为你自己的实验解释，系统随后给出诊断与追问。</p>
          <div v-if="session.isDemo && !hasExplanation" class="demo-starter">
            <div>
              <strong>演示提示</strong>
              <p>可以点击右侧填入一条示例解释，再发送查看诊断与追问。</p>
            </div>
            <UButton type="button" color="neutral" variant="outline" size="sm" icon="i-lucide-sparkles" @click="input = demoStarter">
              填入演示回答
            </UButton>
          </div>
          <UTextarea
            v-model="input"
            class="w-full"
            :rows="3"
            :placeholder="
              !hasExplanation
                ? '先说说你自己对这份报告的理解，或直接提出你最困惑的问题…'
                : composerMode === 'ask'
                  ? '针对报告或本次实验提问，例如：报告里这个结果说明什么？'
                  : '写下你修正后的解释；系统会判断是否有所修正。'
            "
            @keydown="onComposerKeydown"
            @input="onComposerInput"
            @paste="onComposerPaste"
          />
          <div class="composer-foot">
            <span class="composer-hint">{{ sending && progressText ? progressText : 'Ctrl / ⌘ + Enter 发送 · 输入过程将记录供教师复核' }}</span>
            <UButton type="button" color="primary" icon="i-lucide-send" :disabled="sending || input.trim() === ''" :loading="sending" @click="send">
              {{ sending ? '处理中…' : composerMode === 'revision' && hasExplanation ? '提交修正解释' : '发送' }}
            </UButton>
          </div>
        </div>
      </main>
    </div>
  </div>
</template>

<style scoped>
.chat-page {
  display: grid;
  gap: var(--sp-4);
  padding-top: var(--sp-4);
}
.chat-head {
  display: flex;
  align-items: center;
  gap: var(--sp-4);
  flex-wrap: wrap;
  padding: var(--sp-3) var(--sp-4);
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
}
.chat-demo-banner {
  grid-column: 1 / -1;
}
.chat-head__title {
  flex: 1;
  min-width: 200px;
}
.chat-head__title .page-title {
  margin: 0;
  font-size: var(--fs-h2);
}
.chat-head__meta {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  margin: var(--sp-1) 0 0;
  font-size: var(--fs-caption);
  color: var(--c-ink-3);
}
.chat-layout {
  display: grid;
  grid-template-columns: minmax(280px, 380px) minmax(0, 1fr);
  gap: var(--sp-4);
  align-items: start;
}
.chat-left {
  display: grid;
  gap: var(--sp-4);
  min-width: 0;
}
.project-facts {
  display: grid;
  grid-template-columns: auto 1fr;
  gap: 6px 10px;
  margin: 0;
  font-size: var(--fs-small);
}
.project-facts dt {
  color: var(--c-ink-3);
}
.project-facts dd {
  margin: 0;
  white-space: pre-wrap;
}
.chat-right {
  display: flex;
  flex-direction: column;
  min-height: 70vh;
  min-width: 0;
  padding: 0;
}
.chat-agent-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 8px var(--sp-4);
  border-bottom: 1px solid var(--c-line);
  background: var(--c-surface-2);
  font-size: var(--fs-caption);
  color: var(--c-ink-3);
}
.chat-agent-strip__label {
  color: var(--c-ink-2);
  font-weight: 600;
}
.chat-agent-strip__meta {
  color: var(--c-ink-3);
}
.chat-agent-strip__exec {
  margin-left: auto;
  color: var(--c-ink-3);
}
.chat-messages {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
  max-height: 66vh;
  overflow: auto;
  padding: var(--sp-4);
}
.chat-row {
  display: flex;
}
.chat-row--user {
  justify-content: flex-end;
}
.chat-bubble {
  max-width: 86%;
  padding: 10px 14px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  font-size: var(--fs-body);
  line-height: var(--lh-body);
  white-space: pre-wrap;
  word-break: break-word;
}
.chat-bubble--user {
  background: var(--c-primary);
  border-color: var(--c-primary);
  color: var(--c-on-primary);
}
.chat-bubble--assistant {
  background: var(--c-surface-2);
  color: var(--c-ink);
}
.live-reply {
  border-style: dashed;
}
.msg-card--live {
  border-style: dashed;
}
.msg-skeleton {
  display: grid;
  gap: 8px;
}
.msg-skeleton--bubble {
  min-width: min(420px, 86%);
}
.skeleton-status {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  font-size: var(--fs-small);
  color: var(--c-ink-2);
}
.skeleton-spinner {
  flex: none;
}
.skeleton-line,
.skeleton-chip,
.skeleton-block {
  background: var(--c-surface-2);
  border: 1px solid var(--c-line);
  animation: skeletonPulse 1.5s ease-in-out infinite;
}
.skeleton-line {
  display: block;
  height: 10px;
  border-radius: 3px;
}
.skeleton-block {
  display: grid;
  gap: 6px;
  padding: 10px 12px;
  border-radius: var(--r-sm);
}
.skeleton-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.skeleton-chip {
  display: inline-block;
  height: 20px;
  width: 78px;
  border-radius: 999px;
}
@keyframes skeletonPulse {
  0%,
  100% {
    opacity: 0.55;
  }
  50% {
    opacity: 1;
  }
}
@media (prefers-reduced-motion: reduce) {
  .skeleton-line,
  .skeleton-chip,
  .skeleton-block {
    animation: none;
  }
}
.live-cursor {
  display: inline-block;
  width: 2px;
  height: 1em;
  margin-left: 3px;
  vertical-align: -0.15em;
  background: var(--c-primary);
  animation: liveBlink 1s steps(1) infinite;
}
@keyframes liveBlink {
  50% {
    opacity: 0;
  }
}
.msg-card {
  width: 100%;
  display: grid;
  gap: 6px;
  padding: 12px 14px;
  border: 1px solid var(--c-line);
  border-left: 3px solid var(--c-primary);
  background: var(--c-surface);
  border-radius: var(--r-sm);
}
.msg-card--hint {
  border-left-color: var(--c-copper);
  background: var(--c-surface-2);
}
.msg-card--transfer {
  border-left-color: var(--c-info);
}
.msg-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: var(--fs-small);
  font-weight: var(--fw-medium);
  color: var(--c-ink);
}
.msg-card__muted {
  font-size: var(--fs-caption);
  color: var(--c-ink-3);
  font-weight: var(--fw-regular);
}
.msg-card__main {
  margin: 0;
  font-size: var(--fs-body);
  line-height: var(--lh-snug);
  color: var(--c-ink);
  white-space: pre-wrap;
}
.msg-card__text {
  margin: 0;
  font-size: var(--fs-small);
  line-height: var(--lh-body);
  color: var(--c-ink-2);
  white-space: pre-wrap;
}
.msg-card__next {
  margin: 0;
  font-size: var(--fs-small);
  color: var(--c-primary);
}
.msg-card__list {
  margin: 0;
  padding-left: 18px;
  display: grid;
  gap: 6px;
  font-size: var(--fs-small);
  color: var(--c-ink-2);
}
.msg-card__list--inline {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  padding-left: 18px;
}
.rich-text {
  white-space: normal;
  overflow-wrap: anywhere;
}
.rich-text :deep(p) {
  margin: 0 0 0.45em;
}
.rich-text :deep(p:last-child) {
  margin-bottom: 0;
}
.rich-text :deep(ul),
.rich-text :deep(ol) {
  margin: 0.3em 0 0.45em;
  padding-left: 1.25em;
  display: grid;
  gap: 4px;
}
.rich-text :deep(li) {
  line-height: inherit;
}
.rich-text :deep(code) {
  padding: 1px 4px;
  border: 1px solid var(--c-line);
  border-radius: 3px;
  background: var(--c-surface-2);
  font-family: var(--font-mono);
  font-size: 0.9em;
}
.rich-text :deep(pre) {
  margin: 0.45em 0;
  padding: 10px 12px;
  overflow-x: auto;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  font-size: var(--fs-caption);
}
.rich-text :deep(pre code) {
  padding: 0;
  border: 0;
  background: transparent;
}
.rich-text :deep(.report-math-block) {
  margin: 8px 0;
  max-width: 100%;
  overflow-x: auto;
  overflow-y: hidden;
  padding: 2px 0;
}
.rich-text :deep(.report-math-inline) {
  white-space: nowrap;
}
.rich-text :deep(.katex) {
  font-size: 1em;
}
.msg-card__main.rich-text,
.msg-card__text.rich-text,
.msg-card__muted.rich-text,
.msg-card__next.rich-text {
  white-space: normal;
}
.chat-bubble.rich-text {
  white-space: normal;
}
.msg-card__details summary {
  cursor: pointer;
  font-size: var(--fs-small);
  color: var(--c-primary);
}
.transfer-answer {
  display: grid;
  gap: 8px;
}
.summary-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.chat-error {
  margin: 0 var(--sp-4) var(--sp-2);
  padding: 10px 12px;
  border: 1px solid var(--c-danger-line);
  border-radius: var(--r-sm);
  background: var(--c-danger-bg);
  color: var(--c-danger);
  font-size: var(--fs-small);
}
.chat-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 0 var(--sp-4) var(--sp-3);
}
.chat-composer {
  display: grid;
  gap: 8px;
  padding: var(--sp-4);
  border-top: 1px solid var(--c-line);
  background: var(--c-surface-2);
}
.composer-tabs {
  display: flex;
  gap: 4px;
}
.composer-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 10px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-xs);
  background: var(--c-surface);
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  font-weight: 500;
  cursor: pointer;
  transition: background var(--t-fast), border-color var(--t-fast), color var(--t-fast);
}
.composer-tab.is-active {
  border-color: var(--c-primary-line);
  color: var(--c-primary-strong);
  background: var(--c-primary-soft);
  font-weight: 600;
}
.composer-hint {
  margin: 0;
  font-size: var(--fs-caption);
  color: var(--c-ink-3);
}
.demo-starter {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  border: 1px solid var(--c-primary-line);
  border-radius: var(--r-sm);
  background: var(--c-primary-soft);
}
.demo-starter strong {
  display: block;
  color: var(--c-primary-strong);
  font-size: var(--fs-caption);
}
.demo-starter p {
  margin: 2px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.6;
}
.composer-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-3);
}
@media (max-width: 960px) {
  .chat-layout {
    grid-template-columns: 1fr;
  }
  .chat-messages {
    max-height: 60vh;
  }
}
</style>
