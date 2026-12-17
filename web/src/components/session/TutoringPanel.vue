<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { api } from '../../api/client'
import type { AgentRun, AgentStep, AgentToolCall, AskTurn, Hint, HintState, Revision, Session, TransferState } from '../../types'
import { errorMessage, formatDateTime, hintLevelLabel, progressLabel, progressTagKind } from '../../lib/utils'
import AlertBox from '../AlertBox.vue'
import UiDisclosure from '../ui/UiDisclosure.vue'

const props = defineProps<{ session: Session }>()

const emit = defineEmits<{
  update: [payload: { hints: Hint[]; hintState: HintState; revisions: Revision[] }]
  'enter-transfer': [transfer: TransferState]
}>()

type HistoryItem =
  | { kind: 'hint'; time: string; hint: Hint }
  | { kind: 'revision'; time: string; revision: Revision }

const history = computed<HistoryItem[]>(() => {
  const items: HistoryItem[] = []
  for (const hint of props.session.hints) items.push({ kind: 'hint', time: hint.createdAt, hint })
  for (const revision of props.session.revisions) items.push({ kind: 'revision', time: revision.createdAt, revision })
  return items.sort((a, b) => a.time.localeCompare(b.time))
})

const hintPending = ref(0)
const revisionPending = ref(false)
const transferPending = ref(false)
const panelError = ref('')
const hintNotice = ref('')
const revisionText = ref('')

async function requestHint(level: number): Promise<void> {
  panelError.value = ''
  hintNotice.value = ''
  hintPending.value = level
  try {
    const res = await api.addHint(props.session.id, level)
    emit('update', { hints: res.hints, hintState: res.hintState, revisions: props.session.revisions })
    if (res.alreadyProvided) {
      hintNotice.value = `${hintLevelLabel(level)}此前已提供过，已为你再次展示，不会重复记录。`
    }
    // 提示变了，智能体的下一步也会变；重新连一次流式核对。
    loadAgent()
  } catch (err) {
    panelError.value = errorMessage(err)
  } finally {
    hintPending.value = 0
  }
}

async function submitRevision(): Promise<void> {
  panelError.value = ''
  hintNotice.value = ''
  revisionPending.value = true
  try {
    const res = await api.addRevision(props.session.id, revisionText.value)
    emit('update', { hints: res.hints ?? props.session.hints, hintState: res.hintState, revisions: res.revisions })
    if (res.autoHint) {
      hintNotice.value = `智能体已接着给出${hintLevelLabel(res.autoHint.level)}提示。`
    }
    revisionText.value = ''
    // 修正解释会改变下一步判断，刷新一次智能体状态。
    loadAgent()
  } catch (err) {
    panelError.value = errorMessage(err)
  } finally {
    revisionPending.value = false
  }
}

async function askAgent(): Promise<void> {
  askError.value = ''
  const question = askText.value.trim()
  if (!question) {
    askError.value = '请先写下你的问题。'
    return
  }
  askPending.value = true
  try {
    const res = await api.askAgent(props.session.id, question)
    asks.value = res.asks
    askText.value = ''
  } catch (err) {
    askError.value = errorMessage(err)
  } finally {
    askPending.value = false
  }
}

async function enterTransfer(): Promise<void> {
  panelError.value = ''
  transferPending.value = true
  try {
    const res = await api.transferQuestion(props.session.id)
    emit('enter-transfer', res.transfer)
  } catch (err) {
    panelError.value = errorMessage(err)
  } finally {
    transferPending.value = false
  }
}

const busy = computed(() => hintPending.value !== 0 || revisionPending.value || transferPending.value)

/* ---------------- 智能体决策 ---------------- */

const agent = ref<AgentStep | null>(null)
const asks = ref<AskTurn[]>(props.session.asks ?? [])
const askText = ref('')
const askPending = ref(false)
const askError = ref('')
const agentPending = ref(false)
const agentStreaming = ref(false)
interface AgentTimelineEntry {
  id: number
  kind: 'thinking' | 'tool' | 'fallback' | 'action'
  name: string
  purpose?: string
  args?: string
  message?: string
  result?: string
  durationMs?: number
  running?: boolean
}
interface AgentToolEvent {
  name?: string
  purpose?: string
  message?: string
  args?: string
  result?: string
  durationMs?: number
}
interface AgentFallbackEvent {
  name?: string
  result?: string
  message?: string
  from?: string
  to?: string
  reason?: string
}
interface AgentUsageEvent {
  promptTokens?: number
  completionTokens?: number
  totalTokens?: number
}
interface AgentActionEvent {
  executed?: boolean
  skipped?: boolean
  note?: string
  error?: string
  action?: string
  actionLabel?: string
  hints?: Hint[]
  hintState?: HintState
}

const timeline = ref<AgentTimelineEntry[]>([])
let timelineSeq = 0
const lastUsage = ref<AgentUsageEvent | null>(null)
const runs = ref<AgentRun[]>([])
const replay = ref<AgentRun | null>(null)
let agentEventSource: EventSource | null = null

/** 决策链路的中文名由服务端返回，界面不再按引擎代码写 switch。 */
const engineLabel = computed(() => {
  return agent.value?.engineLabel || (agent.value?.decidedBy === 'llm' ? '大模型决策' : '规则策略')
})
const agentSeconds = computed(() => {
  const ms = agent.value?.durationMs ?? 0
  return ms > 0 ? `${(ms / 1000).toFixed(1)}s` : ''
})
const agentNote = ref('')
const agentError = ref('')

function resetTimeline(): void {
  timeline.value = []
  timelineSeq = 0
  lastUsage.value = null
}

function pushTimeline(entry: Omit<AgentTimelineEntry, 'id'>): AgentTimelineEntry {
  const item: AgentTimelineEntry = { ...entry, id: ++timelineSeq }
  timeline.value.push(item)
  return timeline.value[timeline.value.length - 1] as AgentTimelineEntry
}

function parseEventData<T>(event: Event): T | null {
  try {
    return JSON.parse((event as MessageEvent).data) as T
  } catch {
    return null
  }
}

function applyToolStart(data: AgentToolEvent): void {
  if (!data.name) return
  pushTimeline({
    kind: 'tool',
    name: data.name,
    purpose: data.purpose,
    args: data.args || undefined,
    running: true,
  })
}

function applyToolEnd(data: AgentToolEvent): void {
  if (!data.name) return
  const existing = [...timeline.value].reverse().find((item) => item.kind === 'tool' && item.running && item.name === data.name)
  if (existing) {
    existing.running = false
    existing.purpose = data.purpose ?? existing.purpose
    existing.result = data.result ?? ''
    existing.durationMs = data.durationMs
    return
  }
  // 兼容旧服务端只推 tool_end 的情况。
  pushTimeline({
    kind: 'tool',
    name: data.name,
    purpose: data.purpose,
    result: data.result,
    durationMs: data.durationMs,
    running: false,
  })
}

/** 决策到达后用完整工具轨迹补齐/校正时间线，避免流式事件乱序导致遗漏。 */
function syncTimelineTools(step: AgentStep): void {
  const tools: AgentToolCall[] = step.modelTools && step.modelTools.length > 0 ? step.modelTools : (step.tools ?? [])
  if (tools.length === 0) return
  const existing = timeline.value.filter((item) => item.kind === 'tool')
  tools.forEach((tool, index) => {
    const matched = existing[index]
    if (matched) {
      matched.name = tool.name
      matched.purpose = tool.purpose
      matched.result = tool.result
      matched.durationMs = tool.durationMs
      matched.running = false
    } else {
      pushTimeline({
        kind: 'tool',
        name: tool.name,
        purpose: tool.purpose,
        result: tool.result,
        durationMs: tool.durationMs,
        running: false,
      })
    }
  })
}

function closeAgentStream(): void {
  agentEventSource?.close()
  agentEventSource = null
  agentStreaming.value = false
}

/** 先走 SSE：边核对边把事件推到通用时间线；不支持或断开时退回一次性请求。 */
function loadAgent(): void {
  agentError.value = ''
  agentNote.value = ''
  resetTimeline()
  closeAgentStream()

  if (typeof EventSource === 'undefined') {
    void fetchAgentOnce()
    return
  }
  agentStreaming.value = true
  const source = new EventSource(`/api/sessions/${encodeURIComponent(props.session.id)}/agent/stream`)
  agentEventSource = source
  source.addEventListener('thinking', (event) => {
    const data = parseEventData<{ message?: string }>(event)
    if (data?.message) pushTimeline({ kind: 'thinking', name: '思考', message: data.message })
  })
  source.addEventListener('tool_start', (event) => {
    const data = parseEventData<AgentToolEvent>(event)
    if (data) applyToolStart(data)
  })
  source.addEventListener('tool_end', (event) => {
    const data = parseEventData<AgentToolEvent>(event)
    if (data) applyToolEnd(data)
  })
  source.addEventListener('fallback', (event) => {
    const data = parseEventData<AgentFallbackEvent>(event)
    if (!data) return
    const from = data.from || data.name || '引擎'
    const to = data.to || data.result || 'rule'
    const reason = data.reason || data.message || ''
    pushTimeline({ kind: 'fallback', name: '引擎回退', message: `${from} → ${to}${reason ? `：${reason}` : ''}` })
  })
  source.addEventListener('decision', (event) => {
    const data = parseEventData<AgentStep>(event)
    if (!data) return
    agent.value = data
    syncTimelineTools(data)
  })
  source.addEventListener('action_executed', (event) => {
    const data = parseEventData<AgentActionEvent>(event)
    if (!data || data.skipped) return
    if (data.executed) {
      const label = data.actionLabel || '动作'
      pushTimeline({ kind: 'action', name: label, message: data.note })
      agentNote.value = data.note || ''
      if (data.hints) {
        emit('update', {
          hints: data.hints,
          hintState: data.hintState ?? props.session.hintState,
          revisions: props.session.revisions,
        })
      }
    } else if (data.error) {
      agentError.value = `动作执行失败：${data.error}`
    }
  })
  source.addEventListener('usage', (event) => {
    const data = parseEventData<AgentUsageEvent>(event)
    if (data) lastUsage.value = data
  })
  source.addEventListener('run_end', () => {
    closeAgentStream()
    void loadRuns()
  })
  source.addEventListener('done', () => {
    closeAgentStream()
  })
  source.addEventListener('error', () => {
    const hadAgent = Boolean(agent.value)
    closeAgentStream()
    if (!hadAgent) void fetchAgentOnce()
  })
}

async function fetchAgentOnce(): Promise<void> {
  try {
    const res = await api.getAgent(props.session.id)
    resetTimeline()
    agent.value = res.agent
    syncTimelineTools(res.agent)
    void loadRuns()
  } catch (err) {
    agentError.value = errorMessage(err)
  }
}

async function loadRuns(): Promise<void> {
  try {
    const res = await api.agentRuns(props.session.id, 8)
    runs.value = res.runs ?? []
  } catch {
    // 历史记录读取失败不影响当前决策展示。
  }
}

function replayRun(run: AgentRun): void {
  replay.value = replay.value?.id === run.id ? null : run
}

async function runAgentStep(): Promise<void> {
  agentError.value = ''
  agentNote.value = ''
  agentPending.value = true
  try {
    const res = await api.agentStep(props.session.id)
    resetTimeline()
    agent.value = res.agent
    syncTimelineTools(res.agent)
    if (res.executed) {
      pushTimeline({ kind: 'action', name: res.agent.actionLabel || '动作', message: res.executedNote })
    }
    agentNote.value = res.executedNote
    emit('update', { hints: res.hints ?? props.session.hints, hintState: res.hintState, revisions: props.session.revisions })
    void loadRuns()
  } catch (err) {
    agentError.value = errorMessage(err)
  } finally {
    agentPending.value = false
  }
}

onMounted(() => {
  loadAgent()
  void loadRuns()
})

onBeforeUnmount(closeAgentStream)

const planStatusLabel: Record<string, string> = { done: '已完成', current: '进行中', pending: '待进行' }
</script>

<template>
  <section class="panel" aria-label="分层辅导">
    <AlertBox v-if="session.hintState.teacherIntervention" kind="danger" title="建议教师介入">
      {{ session.hintState.teacherReason || '多轮提示后仍没有明显进展，建议教师进一步辅导。' }}
    </AlertBox>

    <div class="panel-grid">
      <div class="panel-main">
        <div class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-messages-square" /></span>
            辅导对话
          </h2>
          <p v-if="history.length === 0" class="state-block__message">
            还没有辅导记录。可以先要一个一级提示（只给观察方向），也可以直接写下你现在的解释。
          </p>
          <ol v-else class="chat">
            <li v-for="(item, i) in history" :key="i" class="chat__item" :class="`chat__item--${item.kind}`">
              <template v-if="item.kind === 'hint'">
                <div class="chat__meta">
                  <span class="tag tag--hint">{{ hintLevelLabel(item.hint.level) }}</span>
                  <span v-if="!item.hint.socratic" class="tag tag--warning">直接排障步骤</span>
                  <span v-if="item.hint.requestedByStudent" class="tag tag--neutral">学生主动请求</span>
                  <span v-if="item.hint.targetKnowledge" class="tag tag--category">本轮目标：{{ item.hint.targetKnowledge }}</span>
                  <span v-if="item.hint.source === 'llm'" class="tag tag--agent">大模型组织</span>
                  <time class="chat__time">{{ formatDateTime(item.hint.createdAt) }}</time>
                </div>
                <div class="chat__bubble chat__bubble--hint">
                  <p v-for="(line, j) in item.hint.content.split('\n')" :key="j">{{ line }}</p>
                </div>
                <p v-if="item.hint.why" class="side-note">为什么给这一级：{{ item.hint.why }}</p>
              </template>
              <template v-else>
                <div class="chat__meta">
                  <span class="tag tag--student">我的修正解释</span>
                  <span class="tag" :class="`tag--${progressTagKind(item.revision.progress)}`">{{ progressLabel(item.revision.progress) }}</span>
                  <time class="chat__time">{{ formatDateTime(item.revision.createdAt) }}</time>
                </div>
                <div class="chat__bubble chat__bubble--student">
                  <p>{{ item.revision.content }}</p>
                </div>
                <div class="chat__feedback">
                  <p>{{ item.revision.feedback }}</p>
                  <ul v-if="item.revision.points && item.revision.points.length > 0" class="list list--tight">
                    <li v-for="(p, j) in item.revision.points" :key="j">{{ p }}</li>
                  </ul>
                  <div v-if="item.revision.addressedKeywords && item.revision.addressedKeywords.length > 0" class="tag-row">
                    <span class="tag-row__label">已覆盖：</span>
                    <span v-for="k in item.revision.addressedKeywords" :key="'a' + k" class="tag tag--success">{{ k }}</span>
                  </div>
                  <div v-if="item.revision.missingKeywords && item.revision.missingKeywords.length > 0" class="tag-row">
                    <span class="tag-row__label">仍缺少：</span>
                    <span v-for="k in item.revision.missingKeywords" :key="'m' + k" class="tag tag--warning">{{ k }}</span>
                  </div>
                </div>
              </template>
            </li>
          </ol>
        </div>

        <div class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-square-pen" /></span>
            提交我的解释
          </h2>
          <div class="field">
            <label class="field__label" for="revision-input">我现在的理解</label>
            <UTextarea
              id="revision-input"
              v-model="revisionText"
              :rows="4"
              placeholder="根据提示重新解释你的实验结果，系统会判断是否有所修正并给出简短反馈。"
            class="w-full" />
          </div>
          <div class="form-actions">
            <UButton type="button" color="primary" icon="i-lucide-send" :loading="revisionPending" @click="submitRevision">
              {{ revisionPending ? '正在提交…' : '我再想一想 / 提交我的解释' }}
            </UButton>
          </div>
        </div>
      </div>

      <aside class="panel-side">
        <div class="card agent-card">
          <div class="agent-console__head">
            <div>
              <h2 class="card__title title-with-icon">
                <span class="title-icon"><UIcon name="i-lucide-bot" /></span>
                智能体
              </h2>
              <p class="agent-console__meta">
                <span class="agent-engine">{{ engineLabel }}</span>
                <span v-if="agentSeconds">· {{ agentSeconds }}</span>
                <span v-if="agent?.modelTools?.length">· {{ agent.modelTools.length }} 次工具调用</span>
                <span v-if="lastUsage?.totalTokens">· {{ lastUsage.totalTokens }} tokens</span>
              </p>
            </div>
            <span class="agent-dot" :class="{ 'is-live': agentPending || agentStreaming }" aria-hidden="true"></span>
          </div>
          <template v-if="agent">
            <div class="tag-row">
              <span class="tag tag--agent">{{ agent.actionLabel }}</span>
              <span class="tag tag--neutral">{{ agent.decidedBy === 'llm' ? '大模型在允许动作里选择' : '规则策略决定' }}</span>
              <span v-if="agent.blocked" class="tag tag--warning">已阻止直接给示例</span>
            </div>
            <p class="agent-card__title">{{ agent.title }}</p>
            <p class="side-note">决策依据：{{ agent.reason }}</p>

            <div v-if="timeline.length > 0 || agentPending || agentStreaming" class="agent-run">
              <h3 class="card__subtitle">工作记录</h3>
              <ol class="agent-run__list">
                <li
                  v-for="(item, i) in timeline"
                  :key="item.id"
                  class="agent-run__item"
                  :class="{ 'is-live': item.running }"
                >
                  <span class="agent-run__index">{{ item.kind === 'thinking' ? '…' : String(i + 1).padStart(2, '0') }}</span>
                  <div class="agent-run__body">
                    <div class="agent-run__head">
                      <span class="agent-run__name">
                        <span v-if="item.kind === 'fallback'" class="tag tag--warning">回退</span>
                        <span v-else-if="item.kind === 'thinking'" class="tag tag--neutral">思考</span>
                        <span v-else-if="item.kind === 'action'" class="tag tag--agent">动作</span>
                        {{ item.name }}
                      </span>
                      <span v-if="item.durationMs && item.durationMs > 0" class="agent-run__ms">{{ item.durationMs }} ms</span>
                    </div>
                    <p v-if="item.purpose" class="agent-run__purpose">{{ item.purpose }}</p>
                    <p v-if="item.args" class="agent-run__result">参数：{{ item.args }}</p>
                    <p v-if="item.message" class="agent-run__result">{{ item.message }}</p>
                    <p v-if="item.result" class="agent-run__result">{{ item.result }}</p>
                    <p v-else-if="item.running" class="agent-run__result">正在核对…</p>
                  </div>
                </li>
                <li v-if="agentPending || agentStreaming" class="agent-run__item is-live">
                  <span class="agent-run__index">…</span>
                  <div class="agent-run__body">
                    <span class="agent-run__name">正在核对材料、提示进度与本机历史</span>
                  </div>
                </li>
              </ol>
            </div>


            <div v-if="agent.requires && agent.requires.length > 0" class="agent-card__requires">
              <h3 class="card__subtitle">需要你补充的材料</h3>
              <ul class="list list--tight">
                <li v-for="(r, i) in agent.requires" :key="'req' + i">{{ r }}</li>
              </ul>
              <p v-if="agent.blockedReason" class="side-note">{{ agent.blockedReason }}</p>
            </div>

            <UButton
              type="button"
              color="primary"
              block
              icon="i-lucide-bot"
              :disabled="agentPending || !agent.canAct"
              :loading="agentPending"
              @click="runAgentStep"
            >
              {{ agentPending ? '智能体正在执行…' : '让智能体决定下一步' }}
            </UButton>
            <p v-if="!agent.canAct" class="side-note">当前状态下没有需要系统自动执行的动作，按下面的建议继续即可。</p>
            <p v-if="agentNote" class="side-note" aria-live="polite">{{ agentNote }}</p>

            <div v-if="agent.plan && agent.plan.length > 0" class="agent-card__plan">
              <h3 class="card__subtitle">分步计划</h3>
              <ol class="agent-plan">
                <li v-for="item in agent.plan" :key="item.step" class="agent-plan__item" :class="`agent-plan__item--${item.status}`">
                  <span class="agent-plan__status">{{ planStatusLabel[item.status] ?? item.status }}</span>
                  <span class="agent-plan__title">{{ item.title }}</span>
                  <span v-if="item.note" class="agent-plan__note">备注：{{ item.note }}</span>
                </li>
              </ol>
            </div>

            <UiDisclosure v-if="agent.tools && agent.tools.length > 0" class="mt-3 agent-card__tools" title="规则引擎的检查轨迹">
              <ul class="list list--tight">
                <li v-for="(tool, i) in agent.tools" :key="'tool' + i">
                  <strong>{{ tool.purpose }}</strong>
                  <div class="side-note">{{ tool.result }}</div>
                </li>
              </ul>
            </UiDisclosure>

            <UiDisclosure
              v-if="agent.memory && agent.memory.lookedAt > 0"
              class="mt-3 agent-card__memory"
              :title="`长期记忆（本机历史记录 ${agent.memory.lookedAt} 条）`"
            >
              <div v-if="agent.memory.repeated && agent.memory.repeated.length > 0">
                <h3 class="card__subtitle">重复出现的误区</h3>
                <ul class="list list--tight">
                  <li v-for="r in agent.memory.repeated" :key="r.code">
                    <strong>{{ r.label }}</strong>（{{ r.count }} 次）
                    <div class="side-note">{{ r.advice }}</div>
                  </li>
                </ul>
              </div>
              <div v-if="agent.memory.mastered && agent.memory.mastered.length > 0">
                <h3 class="card__subtitle">已体现掌握的知识点</h3>
                <div class="tag-row">
                  <span v-for="m in agent.memory.mastered" :key="m" class="tag tag--success">{{ m }}</span>
                </div>
              </div>
              <div v-if="agent.memory.milestones && agent.memory.milestones.length > 0">
                <h3 class="card__subtitle">进展标记</h3>
                <ul class="list list--tight">
                  <li v-for="(m, i) in agent.memory.milestones" :key="'ms' + i">{{ m }}</li>
                </ul>
              </div>
              <div v-if="agent.memory.similar && agent.memory.similar.length > 0">
                <h3 class="card__subtitle">相似的历史记录</h3>
                <ul class="list list--tight">
                  <li v-for="sim in agent.memory.similar" :key="sim.id">
                    <RouterLink :to="`/session/${sim.id}`">{{ sim.title }}</RouterLink>
                    <span class="side-note">相似度 {{ sim.similarity.toFixed(2) }}：{{ sim.mainIssue }}</span>
                  </li>
                </ul>
              </div>
              <p class="side-note">{{ agent.memory.note }}</p>
            </UiDisclosure>

            <p class="side-note agent-card__policy">{{ agent.policyNote }}</p>
          </template>
          <p v-else-if="agentError" class="form-error" role="alert">{{ agentError }}</p>
          <p v-else class="side-note">正在读取智能体的下一步计划…</p>
        </div>

        <div class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-clock" /></span>
            历史决策记录
          </h2>
          <p class="side-note">每次决策的链路、耗时与 token 都会保存；点击「回放」查看当时的决策快照。</p>
          <p v-if="runs.length === 0" class="side-note">还没有运行记录。</p>
          <ol v-else class="list list--tight">
            <li v-for="run in runs" :key="run.id">
              <div class="tag-row">
                <span class="tag tag--neutral">{{ run.engineLabel || run.engine }}</span>
                <span class="tag tag--agent">{{ run.actionLabel || run.action }}</span>
                <span v-if="run.totalTokens" class="tag tag--neutral">{{ run.totalTokens }} tokens</span>
                <span v-if="run.fallbackReason" class="tag tag--warning">发生回退</span>
                <time class="chat__time">{{ formatDateTime(run.createdAt) }}</time>
              </div>
              <p class="side-note">
                {{ run.durationMs > 0 ? `${(run.durationMs / 1000).toFixed(1)}s` : '规则策略' }}
                <template v-if="run.fallbackReason"> · 回退：{{ run.fallbackReason }}</template>
              </p>
              <UButton type="button" color="neutral" variant="ghost" size="xs" icon="i-lucide-rotate-ccw" @click="replayRun(run)">
                {{ replay?.id === run.id ? '收起回放' : '回放' }}
              </UButton>
              <div v-if="replay?.id === run.id" class="agent-replay mt-3">
                <h3 class="card__subtitle">回放：{{ replay.engineLabel || replay.engine }} · {{ replay.actionLabel || replay.action }}</h3>
                <p class="side-note">决策依据：{{ replay.decision?.reason || replay.actionNote || '—' }}</p>
                <p class="side-note">{{ replay.durationMs }} ms · {{ replay.totalTokens }} tokens · trace {{ replay.traceId }}</p>
                <ul v-if="(replay.toolCalls ?? []).length > 0" class="list list--tight">
                  <li v-for="(tool, i) in replay.toolCalls ?? []" :key="'rt' + i">
                    <strong>{{ tool.name }}</strong>：{{ tool.result }}
                  </li>
                </ul>
              </div>
            </li>
          </ol>
        </div>

        <div class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-message-circle" /></span>
            向智能体提问
          </h2>
          <p class="side-note">只回答本次实验范围内的问题；需要引用数值时，只会用你提交的材料和程序算出的结果。</p>
          <div v-if="asks.length > 0" class="chat">
            <div v-for="(turn, i) in asks" :key="'ask' + i" class="chat__item">
              <div class="chat__meta">
                <span class="tag tag--student">我的问题</span>
                <time class="chat__time">{{ formatDateTime(turn.createdAt) }}</time>
              </div>
              <div class="chat__bubble chat__bubble--student"><p>{{ turn.question }}</p></div>
              <div class="chat__meta"><span class="tag tag--agent">智能体回答</span></div>
              <div class="chat__bubble chat__bubble--hint">
                <p v-for="(line, j) in turn.answer.split('\n')" :key="'al' + j">{{ line }}</p>
              </div>
            </div>
          </div>
          <div class="field">
            <label class="field__label" for="ask-input">问题</label>
            <UTextarea
              id="ask-input"
              v-model="askText"
              :rows="2"
              placeholder="例如：为什么整体准确率 90% 还要看逐类召回率？"
            class="w-full" />
          </div>
          <p v-if="askError" class="form-error" role="alert">{{ askError }}</p>
          <div class="form-actions">
            <UButton type="button" color="neutral" variant="outline" icon="i-lucide-send" :loading="askPending" @click="askAgent">
              {{ askPending ? '正在回答…' : '问智能体' }}
            </UButton>
          </div>
        </div>

        <div class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-lightbulb" /></span>
            获取提示
          </h2>
          <p class="side-note">一级只指观察方向，二级讲概念，三级才给局部示例。每条提示都会写清它针对哪个知识点，你已经掌握的部分不会再问。</p>
          <div class="stack">
            <UButton type="button" color="neutral" variant="outline" block icon="i-lucide-lightbulb" :disabled="busy" :loading="hintPending === 1" @click="requestHint(1)">
              {{ hintPending === 1 ? '正在获取…' : '给我一级提示' }}
            </UButton>
            <UButton type="button" color="neutral" variant="outline" block icon="i-lucide-layers" :disabled="busy" :loading="hintPending === 2" @click="requestHint(2)">
              {{ hintPending === 2 ? '正在获取…' : '给我二级提示' }}
            </UButton>
            <UButton type="button" color="neutral" variant="outline" block icon="i-lucide-eye" :disabled="busy" :loading="hintPending === 3" @click="requestHint(3)">
              {{ hintPending === 3 ? '正在获取…' : '查看局部示例' }}
            </UButton>
          </div>
          <p v-if="session.hintState.usedLevels && session.hintState.usedLevels.length > 0" class="side-note">
            已使用：{{ session.hintState.usedLevels.map(hintLevelLabel).join('、') }}
          </p>
        </div>

        <div class="card">
          <h2 class="card__title title-with-icon">
            <span class="title-icon"><UIcon name="i-lucide-arrow-right" /></span>
            下一步
          </h2>
          <p class="side-note">想清楚之后再做迁移测试：换一个新情境的题，先自己写。</p>
          <UButton type="button" color="primary" block icon="i-lucide-repeat-2" :disabled="busy" :loading="transferPending" @click="enterTransfer">
            {{ transferPending ? '正在生成迁移题…' : '进入迁移测试' }}
          </UButton>
        </div>

        <p v-if="hintNotice" class="side-note" aria-live="polite">{{ hintNotice }}</p>
        <div v-if="panelError" class="alert alert--danger" role="alert">{{ panelError }}</div>
      </aside>
    </div>
  </section>
</template>
