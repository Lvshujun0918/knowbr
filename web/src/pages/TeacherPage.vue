<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { api, downloadSummary, evalExportUrl } from '../api/client'
import type {
  AgentQuality,
  CommonIssue,
  TeacherCounts,
  TeacherRecord,
  TeacherReviewConsistency,
  TeacherTaskStat,
  TeacherTransferCheck,
  TeacherVerdictOption,
} from '../types'
import { copyText, errorMessage, formatDateTime, pct } from '../lib/utils'
import { appState, ensureMeta } from '../state'
import StateBlock from '../components/StateBlock.vue'

const records = ref<TeacherRecord[]>([])
const commonIssues = ref<CommonIssue[]>([])
const counts = ref<TeacherCounts | null>(null)
const byTaskType = ref<TeacherTaskStat[]>([])
const transferChecks = ref<TeacherTransferCheck[]>([])
const agentQuality = ref<AgentQuality | null>(null)
const reviewConsistency = ref<TeacherReviewConsistency | null>(null)
const onlyFlagged = ref(false)
const reviewOptions = ref<TeacherVerdictOption[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref('')
const copiedId = ref('')
const exportingId = ref('')
const exportError = ref('')
const lastLoadedAt = ref<Date | null>(null)

/** 每条记录正在编辑的复核草稿，按记录 ID 存放。 */
interface ReviewDraft {
  verdict: string
  note: string
  oralChecked: boolean
  oralNote: string
}
const reviewDraft = ref<Record<string, ReviewDraft>>({})
const reviewSaving = ref('')
const reviewErrors = ref<Record<string, string>>({})
const reviewMessages = ref<Record<string, string>>({})

type RecordFilter = 'all' | 'pending' | 'reviewed' | 'flagged'
const recordFilter = ref<RecordFilter>('all')
const recordQuery = ref('')
const selectedId = ref('')

type TeacherTab = 'overview' | 'records'
const route = useRoute()
const router = useRouter()
const activeTab = ref<TeacherTab>(route.query.tab === 'records' ? 'records' : 'overview')

/** 切换分区时把 tab 写入查询串，刷新或分享链接后仍停在同一分区。 */
function setTab(tab: TeacherTab): void {
  if (activeTab.value === tab) return
  activeTab.value = tab
  const query = { ...route.query }
  if (tab === 'overview') delete query.tab
  else query.tab = 'records'
  void router.replace({ query })
}

function hintLevelsOf(item: TeacherRecord): number[] {
  return item.hintLevels ?? item.record.hintLevelsUsed ?? []
}

function topHintLevel(item: TeacherRecord): number {
  const levels = hintLevelsOf(item)
  return levels.length > 0 ? Math.max(...levels) : 0
}

function lastRunDurationMs(item: TeacherRecord): number {
  return item.lastRun?.durationMs ?? item.record.lastLatencyMs ?? 0
}

function formatCount(n: number): string {
  return n.toLocaleString('zh-CN')
}

function percentWidth(value: number, max: number): string {
  if (!Number.isFinite(value) || !Number.isFinite(max) || max <= 0) return '0%'
  const ratio = Math.max(0, Math.min(1, value / max))
  return `${(ratio * 100).toFixed(2)}%`
}

/** 引擎中文名来自 /api/meta，不在页面里写死引擎 switch。 */
const engineLabels = computed(() => {
  const m = new Map<string, string>()
  for (const e of appState.meta?.agent?.engines ?? []) m.set(e.name, e.label)
  return m
})

function engineLabel(name: string): string {
  return engineLabels.value.get(name) ?? name
}

/** 迁移题里被判定为「与示例或历史题目过近」的条数。 */
const flaggedCount = computed(() => transferChecks.value.filter((c) => c.duplicate).length)

/** 勾选「只看需复查」时只留过近的题目。 */
const visibleChecks = computed(() =>
  onlyFlagged.value ? transferChecks.value.filter((c) => c.duplicate) : transferChecks.value,
)

const totalCount = computed(() => counts.value?.total ?? records.value.length)
const realCount = computed(() => counts.value?.real ?? records.value.filter((r) => !r.record.isDemo).length)
const demoCount = computed(() => counts.value?.demo ?? records.value.filter((r) => r.record.isDemo).length)

const reviewStats = computed(() => {
  const total = records.value.length
  let reviewed = 0
  for (const item of records.value) {
    if (item.record.teacherReview) reviewed++
  }
  return { total, reviewed, pending: total - reviewed, rate: total > 0 ? reviewed / total : 0 }
})

const interventionCount = computed(
  () => records.value.filter((r) => r.intervention || r.record.teacherIntervention).length,
)

const interventionRate = computed(() => (totalCount.value > 0 ? interventionCount.value / totalCount.value : 0))

const hintStats = computed(() => {
  let used = 0
  let sum = 0
  for (const item of records.value) {
    const top = topHintLevel(item)
    if (top > 0) {
      used++
      sum += top
    }
  }
  return { used, avg: used > 0 ? sum / used : null }
})

/** 平均迁移得分率只统计已作答且评过分的记录，与后端按任务类型的口径一致。 */
const transferStats = computed(() => {
  const answeredIds = new Set(transferChecks.value.filter((c) => c.answered).map((c) => c.recordId))
  let answered = 0
  let score = 0
  let max = 0
  for (const item of records.value) {
    const rec = item.record
    if (!answeredIds.has(rec.id) || rec.transferMaxScore <= 0) continue
    answered++
    score += rec.transferScore
    max += rec.transferMaxScore
  }
  return { answered, score, max, rate: max > 0 ? score / max : null }
})

const titleById = computed(() => {
  const m = new Map<string, string>()
  for (const r of records.value) m.set(r.record.id, r.record.title)
  return m
})

const taskInfoById = computed(() => {
  const m = new Map<string, string>()
  for (const c of transferChecks.value) m.set(c.recordId, c.taskTypeLabel)
  return m
})

const commonMax = computed(() => Math.max(1, ...commonIssues.value.map((c) => c.count)))

const filterTabs = computed<Array<{ key: RecordFilter; label: string; count: number }>>(() => [
  { key: 'all', label: '全部', count: records.value.length },
  { key: 'pending', label: '待复核', count: reviewStats.value.pending },
  { key: 'reviewed', label: '已复核', count: reviewStats.value.reviewed },
  { key: 'flagged', label: '建议介入', count: interventionCount.value },
])

const filteredRecords = computed(() => {
  const q = recordQuery.value.trim().toLowerCase()
  return records.value.filter((item) => {
    const rec = item.record
    if (recordFilter.value === 'pending' && rec.teacherReview) return false
    if (recordFilter.value === 'reviewed' && !rec.teacherReview) return false
    if (recordFilter.value === 'flagged' && !(item.intervention || rec.teacherIntervention)) return false
    if (!q) return true
    const haystack = [
      rec.title,
      item.mainIssue,
      item.summary,
      rec.categoryLabels?.join(' '),
      rec.statusLabel,
      rec.modeLabel,
      taskInfoById.value.get(rec.id) ?? '',
    ]
      .join(' ')
      .toLowerCase()
    return haystack.includes(q)
  })
})

const selectedRecord = computed<TeacherRecord | null>(() => {
  const list = filteredRecords.value
  if (list.length === 0) return null
  return list.find((item) => item.record.id === selectedId.value) ?? list[0]
})

const selectedTaskType = computed(() => {
  const item = selectedRecord.value
  return item ? taskInfoById.value.get(item.record.id) ?? '—' : '—'
})

const selectedCategories = computed(() => {
  const labels = selectedRecord.value?.record.categoryLabels ?? []
  return labels.length > 0 ? labels.join('、') : '—'
})

const selectedTransferAnswered = computed(() => {
  const item = selectedRecord.value
  if (!item) return false
  const check = transferChecks.value.find((c) => c.recordId === item.record.id)
  return check?.answered ?? false
})

const selectedProcessTraces = computed(() => selectedRecord.value?.processTraces ?? [])
const selectedVerificationQuestions = computed(() => selectedRecord.value?.verificationQuestions ?? [])
const selectedTransferRationale = computed(() => selectedRecord.value?.transferRationale ?? '')
const selectedGuardrails = computed(() => selectedRecord.value?.guardrails ?? [])

function downloadEvalExport(): void {
  window.location.href = evalExportUrl()
}

const processKindLabels: Record<string, string> = {
  initial_explanation: '初始解释',
  ask: '报告问答',
  revision: '修正解释',
  transfer_answer: '迁移题答案',
}

function formatProcessElapsed(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return '—'
  if (ms < 1000) return `${Math.round(ms)}ms`
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`
  return `${Math.floor(ms / 60000)}分${Math.round((ms % 60000) / 1000)}秒`
}

const engineRows = computed(() => {
  const q = agentQuality.value
  if (!q || q.totalRuns <= 0) return [] as Array<{ code: string; label: string; count: number }>
  return Object.entries(q.byEngine)
    .map(([code, count]) => ({ code, label: engineLabel(code), count }))
    .sort((a, b) => b.count - a.count)
})

const DONUT_RADIUS = 46
const DONUT_CIRCUMFERENCE = 2 * Math.PI * DONUT_RADIUS
const donutDash = computed(() => {
  const rate = Math.min(1, Math.max(0, agentQuality.value?.fallbackRate ?? 0))
  const filled = rate * DONUT_CIRCUMFERENCE
  return `${filled.toFixed(2)} ${(DONUT_CIRCUMFERENCE - filled).toFixed(2)}`
})

const lastLoadedLabel = computed(() =>
  lastLoadedAt.value ? lastLoadedAt.value.toLocaleTimeString('zh-CN', { hour12: false }) : '',
)

/** 用服务端返回的记录重建复核草稿；静默刷新时保留正在编辑的草稿，只补新记录。 */
function seedDrafts(list: TeacherRecord[], preserve = false): void {
  const next: Record<string, ReviewDraft> = preserve ? { ...reviewDraft.value } : {}
  for (const item of list) {
    const id = item.record.id
    if (preserve && next[id]) continue
    next[id] = {
      verdict: item.record.teacherReview?.verdict ?? reviewOptions.value[0]?.code ?? 'agree',
      note: item.record.teacherReview?.note ?? '',
      oralChecked: item.record.teacherReview?.oralChecked ?? false,
      oralNote: item.record.teacherReview?.oralNote ?? '',
    }
  }
  reviewDraft.value = next
}

async function load(silent = false): Promise<void> {
  if (!silent) loading.value = true
  loadError.value = ''
  try {
    const res = await api.getTeacherOverview()
    records.value = res.records
    commonIssues.value = res.commonIssues
    counts.value = res.counts
    byTaskType.value = res.byTaskType ?? []
    transferChecks.value = res.transferChecks ?? []
    agentQuality.value = res.agentQuality ?? null
    reviewConsistency.value = res.reviewConsistency ?? null
    reviewOptions.value = res.reviewOptions ?? []
    seedDrafts(res.records, silent)
    lastLoadedAt.value = new Date()
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function refresh(): Promise<void> {
  if (refreshing.value) return
  refreshing.value = true
  try {
    await load(true)
  } finally {
    refreshing.value = false
  }
}

async function downloadRecordSummary(item: TeacherRecord): Promise<void> {
  if (exportingId.value !== '') return
  exportError.value = ''
  exportingId.value = item.record.id
  try {
    await downloadSummary(item.record.id, 'md', item.record.title || '学习反馈')
  } catch (err) {
    exportError.value = errorMessage(err)
  } finally {
    exportingId.value = ''
  }
}

async function copySummary(item: TeacherRecord): Promise<void> {
  if (!item.summary) return
  const ok = await copyText(item.summary)
  if (ok) {
    copiedId.value = item.record.id
    setTimeout(() => {
      copiedId.value = ''
    }, 2500)
  }
}

function setVerdict(id: string, value: string): void {
  const draft = reviewDraft.value[id]
  if (draft) draft.verdict = value
}

async function saveReview(item: TeacherRecord): Promise<void> {
  const id = item.record.id
  const draft = reviewDraft.value[id]
  if (!draft) return
  reviewSaving.value = id
  reviewErrors.value = { ...reviewErrors.value, [id]: '' }
  reviewMessages.value = { ...reviewMessages.value, [id]: '' }
  try {
    const res = await api.saveTeacherReview(id, draft.verdict, draft.note, draft.oralChecked, draft.oralNote)
    reviewMessages.value = {
      ...reviewMessages.value,
      [id]: `已保存：${res.review.verdictLabel}（${formatDateTime(res.review.updatedAt)}）`,
    }
    // 复核会影响统计里的「已复核」计数，保存后静默刷新一次。
    await load(true)
  } catch (err) {
    reviewErrors.value = { ...reviewErrors.value, [id]: errorMessage(err) }
  } finally {
    reviewSaving.value = ''
  }
}

async function clearReview(item: TeacherRecord): Promise<void> {
  const id = item.record.id
  reviewSaving.value = id
  reviewErrors.value = { ...reviewErrors.value, [id]: '' }
  reviewMessages.value = { ...reviewMessages.value, [id]: '' }
  try {
    await api.clearTeacherReview(id)
    const draft = reviewDraft.value[id]
    if (draft) {
      draft.verdict = reviewOptions.value[0]?.code ?? 'agree'
      draft.note = ''
      draft.oralChecked = false
      draft.oralNote = ''
    }
    reviewMessages.value = { ...reviewMessages.value, [id]: '已清除复核结论。' }
    await load(true)
  } catch (err) {
    reviewErrors.value = { ...reviewErrors.value, [id]: errorMessage(err) }
  } finally {
    reviewSaving.value = ''
  }
}

function resetFilters(): void {
  recordFilter.value = 'all'
  recordQuery.value = ''
}

onMounted(() => {
  void ensureMeta()
  void load()
})
</script>

<template>
  <div class="page teacher-page">
    <header class="teacher-hero">
      <div class="teacher-hero__copy">
        <p class="teacher-eyebrow">
          <span class="teacher-eyebrow__icon"><UIcon name="i-lucide-layout-dashboard" aria-hidden="true" /></span>
          TEACHER CONSOLE · 教学观测
        </p>
        <h1 class="teacher-title">教师视图</h1>
        <p class="teacher-lead">查看已保存学习记录的结构化摘要、共性问题与人工复核。</p>
      </div>
      <div class="teacher-hero__side">
        <div class="teacher-hero__actions">
          <UButton
            type="button"
            color="neutral"
            variant="outline"
            icon="i-lucide-download"
            @click="downloadEvalExport"
          >
            导出评测 CSV
          </UButton>
          <UButton
            type="button"
            color="neutral"
            variant="outline"
            icon="i-lucide-refresh-cw"
            :loading="refreshing"
            @click="refresh"
          >
            {{ refreshing ? '正在刷新…' : '刷新数据' }}
          </UButton>
          <UButton to="/records" color="neutral" variant="ghost" icon="i-lucide-clipboard-list">学习记录</UButton>
        </div>
        <p v-if="lastLoadedLabel" class="teacher-hero__stamp">上次读取 {{ lastLoadedLabel }} · 数据来自本机 SQLite</p>
      </div>
    </header>

    <StateBlock v-if="loading && records.length === 0" variant="loading" title="正在读取教师视图…" />
    <StateBlock v-else-if="loadError && records.length === 0" variant="error" title="读取失败" :message="loadError">
      <UButton type="button" color="neutral" variant="outline" icon="i-lucide-refresh-cw" @click="load()">重试</UButton>
    </StateBlock>

    <template v-else>
      <div v-if="loadError" class="inline-error" role="alert">
        <span class="inline-error__text"><UIcon name="i-lucide-circle-alert" aria-hidden="true" />刷新失败：{{ loadError }}</span>
        <UButton type="button" color="error" variant="ghost" size="xs" icon="i-lucide-refresh-cw" @click="refresh">重试</UButton>
      </div>

      <nav id="teacher-tabs" class="teacher-tabs" role="tablist" aria-label="教师视图分区">
        <button
          id="teacher-tab-overview"
          type="button"
          role="tab"
          class="teacher-tab"
          :class="{ 'is-active': activeTab === 'overview' }"
          :aria-selected="activeTab === 'overview'"
          aria-controls="panel-overview"
          @click="setTab('overview')"
        >
          <UIcon name="i-lucide-layout-dashboard" aria-hidden="true" />
          <span class="teacher-tab__label">总览</span>
          <span class="teacher-tab__meta">指标与质量</span>
        </button>
        <button
          id="teacher-tab-records"
          type="button"
          role="tab"
          class="teacher-tab"
          :class="{ 'is-active': activeTab === 'records' }"
          :aria-selected="activeTab === 'records'"
          aria-controls="panel-records"
          @click="setTab('records')"
        >
          <UIcon name="i-lucide-clipboard-list" aria-hidden="true" />
          <span class="teacher-tab__label">学习记录与复核</span>
          <span class="teacher-tab__badge" :class="{ 'teacher-tab__badge--warn': reviewStats.pending > 0 }">
            {{ reviewStats.pending > 0 ? `${reviewStats.pending} 条待复核` : '全部已复核' }}
          </span>
        </button>
      </nav>

      <div
        v-if="activeTab === 'overview'"
        id="panel-overview"
        class="tab-panel"
        role="tabpanel"
        aria-labelledby="teacher-tab-overview"
      >
      <section class="kpi-grid" aria-label="关键指标">
        <article class="kpi-card">
          <div class="kpi-card__head">
            <span class="kpi-card__label">学习记录</span>
            <span class="kpi-card__icon kpi-card__icon--primary"><UIcon name="i-lucide-layers" aria-hidden="true" /></span>
          </div>
          <p class="kpi-card__value">{{ totalCount }}<span class="kpi-card__unit">条</span></p>
          <div class="split-bar" aria-hidden="true">
            <span class="split-bar__real" :style="{ width: percentWidth(realCount, totalCount) }"></span>
            <span class="split-bar__demo" :style="{ width: percentWidth(demoCount, totalCount) }"></span>
          </div>
          <p class="kpi-card__foot">
            <span class="legend-dot legend-dot--primary"></span>真实 {{ realCount }}
            <span class="kpi-card__sep">·</span>
            <span class="legend-dot legend-dot--copper"></span>演示 {{ demoCount }}
          </p>
        </article>

        <article class="kpi-card">
          <div class="kpi-card__head">
            <span class="kpi-card__label">人工复核</span>
            <span class="kpi-card__icon kpi-card__icon--success"><UIcon name="i-lucide-shield-check" aria-hidden="true" /></span>
          </div>
          <p class="kpi-card__value">
            {{ reviewStats.reviewed }}<span class="kpi-card__unit">/ {{ reviewStats.total }} 条</span>
          </p>
          <div class="progress" aria-hidden="true">
            <span :style="{ width: percentWidth(reviewStats.reviewed, reviewStats.total) }"></span>
          </div>
          <p class="kpi-card__foot">待复核 {{ reviewStats.pending }} 条 · 复核率 {{ pct(reviewStats.rate) }}</p>
          <p v-if="reviewConsistency && reviewConsistency.reviewed > 0" class="kpi-card__foot">
            成立 {{ reviewConsistency.agree }} · 部分 {{ reviewConsistency.partly }} · 不成立 {{ reviewConsistency.disagree }} · 口头复核
            {{ reviewConsistency.oralChecked }}
          </p>
        </article>

        <article class="kpi-card">
          <div class="kpi-card__head">
            <span class="kpi-card__label">建议教师介入</span>
            <span class="kpi-card__icon kpi-card__icon--warning"><UIcon name="i-lucide-triangle-alert" aria-hidden="true" /></span>
          </div>
          <p class="kpi-card__value">{{ interventionCount }}<span class="kpi-card__unit">条</span></p>
          <div class="progress progress--warning" aria-hidden="true">
            <span :style="{ width: percentWidth(interventionCount, totalCount) }"></span>
          </div>
          <p class="kpi-card__foot">
            {{ interventionCount > 0 ? `占全部记录 ${pct(interventionRate)}` : '暂无需要介入的记录' }}
          </p>
        </article>

        <article class="kpi-card">
          <div class="kpi-card__head">
            <span class="kpi-card__label">平均迁移得分率</span>
            <span class="kpi-card__icon kpi-card__icon--primary"><UIcon name="i-lucide-target" aria-hidden="true" /></span>
          </div>
          <p class="kpi-card__value">
            {{ transferStats.rate !== null ? pct(transferStats.rate) : '—' }}
          </p>
          <div class="progress" aria-hidden="true">
            <span :style="{ width: percentWidth(transferStats.rate ?? 0, 1) }"></span>
          </div>
          <p class="kpi-card__foot">
            {{
              transferStats.answered > 0
                ? `已作答 ${transferStats.answered} 条 · 合计 ${transferStats.score} / ${transferStats.max} 分`
                : '尚无已作答的迁移题'
            }}
          </p>
        </article>

        <article class="kpi-card">
          <div class="kpi-card__head">
            <span class="kpi-card__label">平均最高提示等级</span>
            <span class="kpi-card__icon kpi-card__icon--copper"><UIcon name="i-lucide-message-square-text" aria-hidden="true" /></span>
          </div>
          <p class="kpi-card__value">
            {{ hintStats.avg !== null ? hintStats.avg.toFixed(1) : '—' }}<span class="kpi-card__unit">级</span>
          </p>
          <div class="level-meter" aria-hidden="true">
            <span :style="{ width: percentWidth(hintStats.avg ?? 0, 3) }"></span>
            <i class="level-meter__tick level-meter__tick--1"></i>
            <i class="level-meter__tick level-meter__tick--2"></i>
          </div>
          <p class="kpi-card__foot">用过提示 {{ hintStats.used }} / {{ totalCount }} 条 · 等级区间 1–3 级</p>
        </article>
      </section>

      <div class="teacher-columns">
        <section class="panel issues-panel" aria-labelledby="issues-title">
            <header class="panel-head">
              <div class="panel-head__main">
                <span class="panel-head__icon"><UIcon name="i-lucide-list-tree" aria-hidden="true" /></span>
                <div>
                  <h2 id="issues-title" class="panel-head__title">共性问题</h2>
                  <p class="panel-head__desc">按已保存记录统计并由高到低排列，点击涉及记录可进入对话查看。</p>
                </div>
              </div>
              <span class="panel-head__meta">{{ commonIssues.length }} 类</span>
            </header>
            <p v-if="commonIssues.length === 0" class="panel-empty">暂无足够记录统计共性问题。</p>
            <ol v-else class="issue-list">
              <li v-for="(ci, idx) in commonIssues" :key="ci.code" class="issue-row">
                <div class="issue-row__top">
                  <span class="issue-row__rank">{{ String(idx + 1).padStart(2, '0') }}</span>
                  <span class="issue-row__label">{{ ci.label }}</span>
                  <span class="issue-row__count">{{ ci.count }} 次</span>
                </div>
                <div class="issue-row__bar" aria-hidden="true">
                  <span :style="{ width: percentWidth(ci.count, commonMax) }"></span>
                </div>
                <div class="issue-row__records">
                  <span class="issue-row__records-label">涉及记录</span>
                  <RouterLink
                    v-for="rid in ci.recordIds"
                    :key="rid"
                    :to="`/chat/${rid}`"
                    class="issue-record"
                    :title="titleById.get(rid) ?? rid"
                  >
                    {{ titleById.get(rid) ?? rid }}
                  </RouterLink>
                </div>
              </li>
            </ol>
          </section>

          <section class="panel task-panel" aria-labelledby="task-title">
            <header class="panel-head">
              <div class="panel-head__main">
                <span class="panel-head__icon"><UIcon name="i-lucide-chart-column" aria-hidden="true" /></span>
                <div>
                  <h2 id="task-title" class="panel-head__title">按任务类型统计</h2>
                  <p class="panel-head__desc">
                    只统计已有记录：用过提示才计入平均最高提示等级，作答并评过分才计入平均得分率。
                  </p>
                </div>
              </div>
              <span class="panel-head__meta">{{ byTaskType.length }} 类</span>
            </header>
            <p v-if="byTaskType.length === 0" class="panel-empty">还没有记录可以按任务类型汇总。</p>
            <div v-else class="task-table-wrap">
              <table class="task-table" aria-label="按任务类型统计">
                <thead>
                  <tr>
                    <th scope="col">任务类型</th>
                    <th scope="col">记录数</th>
                    <th scope="col">提示使用</th>
                    <th scope="col">迁移作答</th>
                    <th scope="col">介入</th>
                    <th scope="col">复核</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="t in byTaskType" :key="t.code">
                    <th scope="row">{{ t.label }}</th>
                    <td>
                      <div class="cell-stack">
                        <span class="cell-strong">{{ t.records }}</span>
                        <span v-if="t.demo > 0" class="cell-sub">演示 {{ t.demo }} 条</span>
                      </div>
                    </td>
                    <td>
                      <div class="cell-stack">
                        <div class="cell-line">
                          <span class="cell-strong">{{ t.hintUsed }} / {{ t.records }} 条</span>
                          <span class="cell-sub">{{ t.hintUsed > 0 ? `均 ${t.avgTopHintLevel.toFixed(1)} 级` : '—' }}</span>
                        </div>
                        <span class="mini-meter" aria-hidden="true">
                          <span :style="{ width: t.hintUsed > 0 ? percentWidth(t.avgTopHintLevel, 3) : '0%' }"></span>
                        </span>
                      </div>
                    </td>
                    <td>
                      <div class="cell-stack">
                        <div class="cell-line">
                          <span class="cell-strong">{{ t.transferScored }} / {{ t.records }} 条</span>
                          <span class="cell-sub">{{ t.transferScored > 0 ? pct(t.avgTransferRate) : '—' }}</span>
                        </div>
                        <span class="mini-meter" aria-hidden="true">
                          <span :style="{ width: t.transferScored > 0 ? percentWidth(t.avgTransferRate, 1) : '0%' }"></span>
                        </span>
                      </div>
                    </td>
                    <td>
                      <span v-if="t.intervention > 0" class="count-pill count-pill--warning">{{ t.intervention }}</span>
                      <span v-else class="num-zero">0</span>
                    </td>
                    <td>
                      <span :class="{ 'cell-strong': t.reviewed > 0 }">{{ t.reviewed }} / {{ t.records }}</span>
                    </td>
                  </tr>
                </tbody>
                <tfoot>
                  <tr>
                    <th scope="row">全部任务类型</th>
                    <td><span class="cell-strong">{{ totalCount }}</span></td>
                    <td>
                      <div class="cell-stack">
                        <div class="cell-line">
                          <span class="cell-strong">{{ hintStats.used }} / {{ totalCount }} 条</span>
                          <span class="cell-sub">{{ hintStats.avg !== null ? `均 ${hintStats.avg.toFixed(1)} 级` : '—' }}</span>
                        </div>
                        <span class="mini-meter" aria-hidden="true">
                          <span :style="{ width: percentWidth(hintStats.avg ?? 0, 3) }"></span>
                        </span>
                      </div>
                    </td>
                    <td>
                      <div class="cell-stack">
                        <div class="cell-line">
                          <span class="cell-strong">{{ transferStats.answered }} 条已作答</span>
                          <span class="cell-sub">{{ transferStats.rate !== null ? pct(transferStats.rate) : '—' }}</span>
                        </div>
                        <span class="mini-meter" aria-hidden="true">
                          <span :style="{ width: percentWidth(transferStats.rate ?? 0, 1) }"></span>
                        </span>
                      </div>
                    </td>
                    <td>{{ interventionCount }}</td>
                    <td>{{ reviewStats.reviewed }} / {{ totalCount }}</td>
                  </tr>
                </tfoot>
              </table>
            </div>
          </section>

          <section class="panel agent-panel" aria-labelledby="agent-title">
            <header class="panel-head">
              <div class="panel-head__main">
                <span class="panel-head__icon"><UIcon name="i-lucide-square-activity" aria-hidden="true" /></span>
                <div>
                  <h2 id="agent-title" class="panel-head__title">智能体运行质量</h2>
                  <p class="panel-head__desc">基于已保存的智能体决策与模型能力运行记录统计；回退率 = 触发回退的运行数 / 运行总数。</p>
                </div>
              </div>
            </header>
            <template v-if="agentQuality">
              <div class="agent-top">
                <div class="donut">
                  <svg viewBox="0 0 120 120" role="img" :aria-label="`回退率 ${pct(agentQuality.fallbackRate)}`">
                    <circle class="donut__track" cx="60" cy="60" r="46" />
                    <circle
                      class="donut__value"
                      :class="{ 'donut__value--warn': agentQuality.fallbackRuns > 0 }"
                      cx="60"
                      cy="60"
                      r="46"
                      :stroke-dasharray="donutDash"
                      transform="rotate(-90 60 60)"
                    />
                  </svg>
                  <div class="donut__center">
                    <span class="donut__number">{{ pct(agentQuality.fallbackRate) }}</span>
                    <span class="donut__label">回退率</span>
                  </div>
                </div>
                <dl class="agent-metrics">
                  <div class="agent-metric">
                    <dt>运行总数</dt>
                    <dd>{{ agentQuality.totalRuns }}<span>次</span></dd>
                  </div>
                  <div class="agent-metric">
                    <dt>触发回退</dt>
                    <dd>{{ agentQuality.fallbackRuns }}<span>次</span></dd>
                  </div>
                  <div class="agent-metric">
                    <dt>平均耗时</dt>
                    <dd>
                      {{ agentQuality.totalRuns > 0 ? (agentQuality.avgDurationMs / 1000).toFixed(1) : '—' }}<span v-if="agentQuality.totalRuns > 0">s</span>
                    </dd>
                  </div>
                  <div class="agent-metric">
                    <dt>累计 token</dt>
                    <dd>{{ agentQuality.totalRuns > 0 ? formatCount(agentQuality.totalTokens) : '—' }}</dd>
                  </div>
                </dl>
              </div>
              <p v-if="agentQuality.totalRuns > 0" class="agent-token-line">
                Prompt {{ formatCount(agentQuality.promptTokens) }} · Completion {{ formatCount(agentQuality.completionTokens) }}
              </p>

              <div class="agent-block">
                <h3 class="agent-block__title">引擎分布</h3>
                <p v-if="engineRows.length === 0" class="panel-empty panel-empty--tight">暂无智能体运行记录。</p>
                <ul v-else class="engine-list">
                  <li v-for="row in engineRows" :key="row.code" class="engine-row">
                    <span class="engine-row__label">{{ row.label }}</span>
                    <span class="engine-row__bar" aria-hidden="true">
                      <span :style="{ width: percentWidth(row.count, agentQuality.totalRuns) }"></span>
                    </span>
                    <span class="engine-row__count">{{ row.count }}</span>
                  </li>
                </ul>
              </div>

              <div class="agent-block">
                <h3 class="agent-block__title">最近回退</h3>
                <p v-if="agentQuality.recentFallbacks.length === 0" class="panel-empty panel-empty--tight">没有回退记录。</p>
                <ul v-else class="fallback-list">
                  <li
                    v-for="fb in agentQuality.recentFallbacks"
                    :key="`${fb.traceId}-${fb.createdAt}`"
                    class="fallback-item"
                  >
                    <div class="fallback-item__head">
                      <RouterLink :to="`/chat/${fb.sessionId}`">{{ fb.engineLabel || engineLabel(fb.engine) }}</RouterLink>
                      <span class="fallback-item__action">{{ fb.actionLabel || fb.action }}</span>
                      <time class="fallback-item__time">{{ formatDateTime(fb.createdAt) }}</time>
                    </div>
                    <p class="fallback-item__reason">回退原因：{{ fb.reason }}</p>
                  </li>
                </ul>
              </div>
            </template>
            <p v-else class="panel-empty">暂无智能体运行质量数据。</p>
          </section>

          <section class="panel check-panel" aria-labelledby="checks-title">
            <header class="panel-head">
              <div class="panel-head__main">
                <span class="panel-head__icon"><UIcon name="i-lucide-repeat-2" aria-hidden="true" /></span>
                <div>
                  <h2 id="checks-title" class="panel-head__title">迁移题来源与去重</h2>
                  <p class="panel-head__desc">
                    题目由规则模板组合生成，并与示例情境、本机历史题目比对字符二元组相似度；达到阈值需复查。
                  </p>
                </div>
              </div>
            </header>
            <p v-if="transferChecks.length === 0" class="panel-empty">还没有生成过迁移题。</p>
            <template v-else>
              <div class="check-summary">
                <span class="check-summary__stat"><strong>{{ transferChecks.length }}</strong> 道已生成</span>
                <span class="check-summary__stat"><strong>{{ transferChecks.length - flaggedCount }}</strong> 道通过</span>
                <button
                  type="button"
                  class="filter-chip"
                  :class="{ 'is-active': onlyFlagged }"
                  :aria-pressed="onlyFlagged"
                  :disabled="flaggedCount === 0"
                  @click="onlyFlagged = !onlyFlagged"
                >
                  <UIcon name="i-lucide-triangle-alert" aria-hidden="true" />
                  只看需复查（{{ flaggedCount }}）
                </button>
              </div>
              <p v-if="visibleChecks.length === 0" class="panel-empty panel-empty--tight">没有需复查的迁移题。</p>
              <ul v-else class="check-list">
                <li v-for="c in visibleChecks" :key="c.recordId" class="check-item">
                  <div class="check-item__head">
                    <RouterLink :to="`/chat/${c.recordId}`" class="check-item__title">{{ c.title }}</RouterLink>
                    <span class="status-pill" :class="c.duplicate ? 'status-pill--warn' : 'status-pill--pass'">
                      <UIcon
                        :name="c.duplicate ? 'i-lucide-triangle-alert' : 'i-lucide-circle-check'"
                        aria-hidden="true"
                      />
                      {{ c.duplicate ? '需复查' : '通过' }}
                    </span>
                  </div>
                  <div class="check-item__meta">
                    <span class="tag tag--neutral">{{ c.taskTypeLabel }}</span>
                    <span class="check-item__family">题目族：{{ c.familyLabel || '—' }}</span>
                    <span class="tag tag--source">{{ c.sourceLabel || c.source }}</span>
                    <span class="tag" :class="c.answered ? 'tag--success' : 'tag--neutral'">
                      {{ c.answered ? '已作答' : '未作答' }}
                    </span>
                  </div>
                  <div class="similarity-row">
                    <span class="similarity-row__label">相似度峰值 / 阈值</span>
                    <span class="meter" aria-hidden="true">
                      <span
                        class="meter__fill"
                        :class="{ 'meter__fill--flag': c.duplicate }"
                        :style="{ width: percentWidth(c.similarityMax, 1) }"
                      ></span>
                      <span class="meter__threshold" :style="{ left: percentWidth(c.threshold, 1) }"></span>
                    </span>
                    <span class="similarity-row__value">{{ c.similarityMax.toFixed(2) }} / {{ c.threshold.toFixed(2) }}</span>
                  </div>
                  <details class="check-item__details">
                    <summary>核对说明</summary>
                    <p>{{ c.dedupNote }}</p>
                    <p>{{ c.selectionReason }}</p>
                  </details>
                </li>
              </ul>
            </template>
          </section>
      </div>
      </div>

      <div
        v-else
        id="panel-records"
        class="tab-panel"
        role="tabpanel"
        aria-labelledby="teacher-tab-records"
      >
      <section class="panel workspace" aria-labelledby="records-title">
        <header class="panel-head">
          <div class="panel-head__main">
            <span class="panel-head__icon"><UIcon name="i-lucide-clipboard-list" aria-hidden="true" /></span>
            <div>
              <h2 id="records-title" class="panel-head__title">学习记录工作台</h2>
              <p class="panel-head__desc">从左侧选择记录查看摘要，在右侧完成人工复核；复核只记录人工判断，不改动机器诊断。</p>
            </div>
          </div>
          <div class="workspace-progress" aria-label="复核进度">
            <span class="workspace-progress__label">已复核</span>
            <span class="workspace-progress__value">{{ reviewStats.reviewed }} / {{ reviewStats.total }}</span>
          </div>
        </header>

        <div v-if="records.length === 0" class="workspace-empty">
          <span class="workspace-empty__icon"><UIcon name="i-lucide-inbox" aria-hidden="true" /></span>
          <h3 class="workspace-empty__title">还没有学习记录</h3>
          <p class="workspace-empty__desc">学生完成学习诊断并保存后，这里会显示每条记录的摘要与复核入口。</p>
          <UButton to="/app" color="primary" icon="i-lucide-upload">上传报告材料</UButton>
        </div>

        <div v-else class="workspace-grid">
          <div class="record-pane">
            <div class="record-tools">
              <label class="search-box">
                <UIcon name="i-lucide-search" aria-hidden="true" />
                <input
                  v-model.trim="recordQuery"
                  type="search"
                  placeholder="搜索标题、问题或类别"
                  aria-label="搜索学习记录"
                />
              </label>
              <div class="filter-tabs" role="group" aria-label="筛选学习记录">
                <button
                  v-for="tab in filterTabs"
                  :key="tab.key"
                  type="button"
                  class="filter-tab"
                  :class="{ 'is-active': recordFilter === tab.key }"
                  :aria-pressed="recordFilter === tab.key"
                  @click="recordFilter = tab.key"
                >
                  {{ tab.label }}<span class="filter-tab__count">{{ tab.count }}</span>
                </button>
              </div>
            </div>

            <div class="record-list">
              <button
                v-for="item in filteredRecords"
                :key="item.record.id"
                type="button"
                class="record-item"
                :class="{ 'is-active': selectedRecord?.record.id === item.record.id }"
                :aria-pressed="selectedRecord?.record.id === item.record.id"
                @click="selectedId = item.record.id"
              >
                <span class="record-item__top">
                  <span class="record-item__title">{{ item.record.title }}</span>
                  <UIcon name="i-lucide-chevron-right" class="record-item__chevron" aria-hidden="true" />
                </span>
                <span class="record-item__issue">{{ item.mainIssue || '—' }}</span>
                <span class="record-item__meta">
                  <span class="record-item__time">{{ formatDateTime(item.record.createdAt) }}</span>
                  <span v-if="item.record.teacherReview" class="tag tag--success">已复核</span>
                  <span v-if="item.record.isDemo" class="tag tag--demo">演示报告</span>
                  <span v-if="item.intervention || item.record.teacherIntervention" class="tag tag--danger">建议介入</span>
                </span>
              </button>
            </div>

            <div v-if="filteredRecords.length === 0" class="record-empty">
              <p>没有符合条件的记录。</p>
              <button type="button" class="link-button" @click="resetFilters">清除搜索与筛选</button>
            </div>
          </div>

          <article v-if="selectedRecord" class="record-detail" :aria-label="`记录详情：${selectedRecord.record.title}`">
            <header class="detail-head">
              <div class="detail-head__main">
                <p class="detail-kicker" :title="selectedRecord.record.id">RECORD · {{ selectedRecord.record.id.slice(0, 8) }}</p>
                <h3 class="detail-title">{{ selectedRecord.record.title }}</h3>
                <div class="tag-row detail-tags">
                  <span class="tag tag--status">{{ selectedRecord.record.statusLabel }}</span>
                  <span class="tag tag--neutral">{{ selectedRecord.record.modeLabel }}</span>
                  <span v-if="selectedRecord.record.isDemo" class="tag tag--demo">演示报告</span>
                  <span
                    v-if="selectedRecord.intervention || selectedRecord.record.teacherIntervention"
                    class="tag tag--danger"
                  >
                    建议教师介入
                  </span>
                  <span v-if="selectedRecord.record.teacherReview" class="tag tag--success">已复核</span>
                </div>
              </div>
              <UButton
                :to="`/chat/${selectedRecord.record.id}`"
                color="neutral"
                variant="outline"
                size="sm"
                icon="i-lucide-message-square-text"
                trailing-icon="i-lucide-arrow-up-right"
              >
                对话详情
              </UButton>
            </header>

            <dl class="detail-facts">
              <div class="fact">
                <dt>创建时间</dt>
                <dd>{{ formatDateTime(selectedRecord.record.createdAt) }}</dd>
              </div>
              <div class="fact">
                <dt>任务类型</dt>
                <dd>{{ selectedTaskType }}</dd>
              </div>
              <div class="fact">
                <dt>问题类别</dt>
                <dd>{{ selectedCategories }}</dd>
              </div>
              <div class="fact">
                <dt>提示等级</dt>
                <dd>
                  <template v-if="hintLevelsOf(selectedRecord).length > 0">
                    <span v-for="l in hintLevelsOf(selectedRecord)" :key="l" class="tag tag--hint">{{ l }} 级</span>
                  </template>
                  <template v-else>未使用</template>
                </dd>
              </div>
            </dl>

            <section class="detail-block" aria-labelledby="detail-issue-title">
              <h4 id="detail-issue-title" class="detail-block__title">主要问题</h4>
              <p class="issue-quote">{{ selectedRecord.mainIssue || '—' }}</p>
            </section>

            <section class="detail-block" aria-labelledby="detail-summary-title">
              <div class="detail-block__head">
                <h4 id="detail-summary-title" class="detail-block__title">教师摘要</h4>
                <span v-if="selectedRecord.summary" class="detail-block__hint">来自学习反馈的结构化摘要</span>
              </div>
              <p v-if="!selectedRecord.summary" class="muted-text">
                尚未生成学习反馈摘要（该记录可能还未完成迁移测试）。
              </p>
              <div v-else class="summary-scroll">{{ selectedRecord.summary }}</div>
            </section>

            <section class="detail-block" aria-labelledby="detail-trail-title">
              <h4 id="detail-trail-title" class="detail-block__title">学习轨迹</h4>
              <div class="trail-grid">
                <div class="trail-item">
                  <span class="trail-item__label">修正次数</span>
                  <span class="trail-item__value">{{ selectedRecord.record.revisionCount }} 次</span>
                  <span
                    v-if="selectedRecord.record.revisionCount > 0"
                    class="trail-item__flag"
                    :class="{ 'trail-item__flag--good': selectedRecord.record.revisionImproved }"
                  >
                    {{ selectedRecord.record.revisionImproved ? '最近一次有所改善' : '最近一次未见改善' }}
                  </span>
                  <span v-else class="trail-item__flag">尚未提交修正</span>
                </div>
                <div class="trail-item">
                  <span class="trail-item__label">迁移得分</span>
                  <span class="trail-item__value">
                    {{
                      selectedRecord.record.transferMaxScore > 0
                        ? `${selectedRecord.record.transferScore} / ${selectedRecord.record.transferMaxScore}`
                        : '—'
                    }}
                  </span>
                  <span class="trail-item__flag">{{ selectedTransferAnswered ? '已完成作答' : '尚未作答' }}</span>
                </div>
                <div class="trail-item">
                  <span class="trail-item__label">提示使用</span>
                  <span class="trail-item__value">
                    {{ hintLevelsOf(selectedRecord).length > 0 ? `${hintLevelsOf(selectedRecord).length} 条已用` : '未使用' }}
                  </span>
                  <span class="trail-item__flag">
                    {{ topHintLevel(selectedRecord) > 0 ? `最高 ${topHintLevel(selectedRecord)} 级` : '未获取提示' }}
                  </span>
                </div>
              </div>

              <section class="detail-block" aria-labelledby="detail-process-title">
                <div class="detail-block__head">
                  <h4 id="detail-process-title" class="detail-block__title">作答过程留痕</h4>
                  <span class="detail-block__hint">仅作教师复核线索，不作为 AI 判定依据</span>
                </div>
                <p v-if="selectedProcessTraces.length === 0" class="muted-text muted-text--tight">暂无作答过程记录。</p>
                <ul v-else class="process-list">
                  <li v-for="(p, idx) in selectedProcessTraces" :key="`${p.createdAt}-${idx}`" class="process-item">
                    <div class="process-item__head">
                      <span class="tag tag--neutral">{{ processKindLabels[p.kind] || p.kind }}</span>
                      <span class="process-item__meta">
                        {{ p.contentRunes }} 字 · 用时 {{ formatProcessElapsed(p.elapsedMs) }} · 粘贴 {{ p.pastedChars }} 字 /
                        {{ p.pasteCount }} 次
                      </span>
                    </div>
                    <div v-if="p.signals && p.signals.length > 0" class="tag-row process-item__signals">
                      <span v-for="(signal, si) in p.signals" :key="si" class="tag tag--warning">{{ signal }}</span>
                    </div>
                  </li>
                </ul>
              </section>

              <p v-if="selectedTransferRationale" class="trail-reason">
                <span class="trail-item__label">迁移题作答理由：</span>{{ selectedTransferRationale }}
              </p>

              <div v-if="selectedGuardrails.length > 0" class="guardrail-list">
                <p class="review-field__label">校验与回退记录</p>
                <ul class="guardrail-list__items">
                  <li v-for="(g, idx) in selectedGuardrails" :key="`${g.createdAt}-${idx}`">
                    <span class="tag" :class="g.kind === 'guardrail' ? 'tag--success' : 'tag--warning'">
                      {{ g.kind === 'guardrail' ? '校验拦截' : '模型回退' }}
                    </span>
                    <span class="guardrail-list__label">{{ g.actionLabel }}</span>
                    <span class="guardrail-list__reason">{{ g.reason }}</span>
                  </li>
                </ul>
              </div>

              <div class="agent-run">
                <template v-if="selectedRecord.lastRun || selectedRecord.record.lastEngine">
                  <div class="tag-row agent-run__tags">
                    <span class="tag tag--agent">
                      {{
                        selectedRecord.lastRun?.engineLabel ||
                        engineLabel(selectedRecord.record.lastEngine || selectedRecord.lastRun?.engine || '')
                      }}
                      <template v-if="lastRunDurationMs(selectedRecord) > 0">
                        · {{ (lastRunDurationMs(selectedRecord) / 1000).toFixed(1) }}s
                      </template>
                    </span>
                    <span v-if="selectedRecord.lastRun?.totalTokens" class="tag tag--neutral">
                      {{ selectedRecord.lastRun.totalTokens }} tokens
                    </span>
                    <span v-if="selectedRecord.lastRun?.fallbackReason" class="tag tag--warning">发生回退</span>
                  </div>
                  <p v-if="selectedRecord.lastRun?.fallbackReason" class="agent-run__note agent-run__note--warn">
                    回退原因：{{ selectedRecord.lastRun.fallbackReason }}
                  </p>
                  <p v-if="selectedRecord.lastRun?.traceId" class="agent-run__note">
                    最近动作：{{ selectedRecord.lastRun.actionLabel || selectedRecord.lastRun.action }} · trace
                    {{ selectedRecord.lastRun.traceId }}
                  </p>
                </template>
                <p v-else class="muted-text muted-text--tight">该记录暂无智能体运行明细。</p>
              </div>
            </section>

            <section class="detail-block review-block" aria-labelledby="review-title">
              <div class="detail-block__head">
                <h4 id="review-title" class="detail-block__title">我的复核</h4>
                <span class="detail-block__hint">只记录人工判断，不改动机器诊断</span>
              </div>
              <p v-if="selectedRecord.record.teacherReview" class="review-current">
                当前结论：<strong>{{ selectedRecord.record.teacherReview.verdictLabel }}</strong>
                <span class="review-current__time">{{ formatDateTime(selectedRecord.record.teacherReview.updatedAt) }}</span>
              </p>
              <p v-else class="muted-text muted-text--tight">还没有复核过。</p>
              <p v-if="selectedRecord.record.teacherReview?.oralChecked" class="review-oral-current">
                已口头复核<span v-if="selectedRecord.record.teacherReview.oralNote">：{{ selectedRecord.record.teacherReview.oralNote }}</span>
              </p>

              <div v-if="selectedVerificationQuestions.length > 0" class="review-questions">
                <p class="review-field__label">口头复核追问建议</p>
                <ol class="review-questions__list">
                  <li v-for="(q, i) in selectedVerificationQuestions" :key="i">{{ q }}</li>
                </ol>
                <p class="muted-text muted-text--tight">用于请学生脱离原稿口头解释依据，不要求逐字作答。</p>
              </div>

              <template v-if="reviewDraft[selectedRecord.record.id]">
                <div class="review-field">
                  <span class="review-field__label">复核结论</span>
                  <div class="review-verdict" role="group" aria-label="复核结论">
                    <button
                      v-for="opt in reviewOptions"
                      :key="opt.code"
                      type="button"
                      class="review-verdict__option"
                      :class="[`is-${opt.code}`, { 'is-active': reviewDraft[selectedRecord.record.id].verdict === opt.code }]"
                      :aria-pressed="reviewDraft[selectedRecord.record.id].verdict === opt.code"
                      @click="setVerdict(selectedRecord.record.id, opt.code)"
                    >
                      <span class="review-verdict__dot" aria-hidden="true"></span>{{ opt.label }}
                    </button>
                  </div>
                </div>
                <div class="review-field">
                  <label class="review-field__label" :for="`review-note-${selectedRecord.record.id}`">
                    备注（选填，500 字以内）
                    <span class="review-field__count">
                      {{ reviewDraft[selectedRecord.record.id]?.note.length ?? 0 }} / 500
                    </span>
                  </label>
                  <UTextarea
                    :id="`review-note-${selectedRecord.record.id}`"
                    v-model="reviewDraft[selectedRecord.record.id].note"
                    :rows="3"
                    :maxlength="500"
                    placeholder="例如：诊断指向的问题成立，但学生已经在材料里算过逐类召回率，误判来自粘贴不完整。"
                    class="w-full"
                  />
                </div>
                <div class="review-field">
                  <label class="review-check">
                    <input v-model="reviewDraft[selectedRecord.record.id].oralChecked" type="checkbox" />
                    已口头复核（请学生脱离原稿口头解释答案依据）
                  </label>
                </div>
                <div class="review-field">
                  <label class="review-field__label" :for="`review-oral-${selectedRecord.record.id}`">
                    口头复核记录（选填，500 字以内）
                    <span class="review-field__count">
                      {{ reviewDraft[selectedRecord.record.id]?.oralNote.length ?? 0 }} / 500
                    </span>
                  </label>
                  <UTextarea
                    :id="`review-oral-${selectedRecord.record.id}`"
                    v-model="reviewDraft[selectedRecord.record.id].oralNote"
                    :rows="2"
                    :maxlength="500"
                    placeholder="记录追问了哪些问题、学生能否复述依据与修正情况。"
                    class="w-full"
                  />
                </div>
              </template>

              <p v-if="reviewErrors[selectedRecord.record.id]" class="form-error" role="alert">
                {{ reviewErrors[selectedRecord.record.id] }}
              </p>
              <p v-if="reviewMessages[selectedRecord.record.id]" class="form-ok" role="status">
                {{ reviewMessages[selectedRecord.record.id] }}
              </p>

              <div class="review-actions">
                <UButton
                  type="button"
                  color="primary"
                  size="sm"
                  icon="i-lucide-check"
                  :loading="reviewSaving === selectedRecord.record.id"
                  @click="saveReview(selectedRecord)"
                >
                  {{ reviewSaving === selectedRecord.record.id ? '正在保存…' : '保存复核' }}
                </UButton>
                <UButton
                  v-if="selectedRecord.record.teacherReview"
                  type="button"
                  color="neutral"
                  variant="ghost"
                  size="sm"
                  icon="i-lucide-eraser"
                  :disabled="reviewSaving === selectedRecord.record.id"
                  @click="clearReview(selectedRecord)"
                >
                  清除复核
                </UButton>
              </div>
            </section>

            <footer class="detail-foot">
              <UButton
                v-if="selectedRecord.summary"
                type="button"
                color="neutral"
                variant="outline"
                size="sm"
                icon="i-lucide-copy"
                @click="copySummary(selectedRecord)"
              >
                {{ copiedId === selectedRecord.record.id ? '已复制' : '复制摘要' }}
              </UButton>
              <UButton
                v-if="selectedRecord.summary"
                type="button"
                :loading="exportingId === selectedRecord.record.id"
                :disabled="exportingId !== ''"
                color="neutral"
                variant="outline"
                size="sm"
                icon="i-lucide-download"
                @click="downloadRecordSummary(selectedRecord)"
              >
                导出 Markdown
              </UButton>
              <UButton :to="`/chat/${selectedRecord.record.id}`" color="neutral" variant="ghost" size="sm" icon="i-lucide-eye">
                打开完整对话
              </UButton>
              <span v-if="exportError" class="form-error" role="alert">{{ exportError }}</span>
            </footer>
          </article>
        </div>
      </section>
      </div>
    </template>
  </div>
</template>

<style scoped>
.teacher-page {
  padding-bottom: var(--sp-10);
}

/* ---------- 页头 ---------- */
.teacher-hero {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--sp-5);
  margin-top: var(--sp-6);
  padding: var(--sp-6) var(--sp-7);
  border: 1px solid var(--c-line);
  border-top: 2px solid var(--c-primary);
  border-radius: var(--r-md);
  background: var(--c-surface);
  box-shadow: var(--shadow-xs);
}

.teacher-hero__copy {
  min-width: 0;
}

.teacher-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.06em;
}

.teacher-eyebrow__icon {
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

.teacher-title {
  margin: 10px 0 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 2rem;
  font-weight: 600;
  line-height: 1.15;
  letter-spacing: -0.03em;
}

.teacher-lead {
  margin: 8px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-body);
  line-height: 1.7;
}

.teacher-hero__side {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 10px;
}

.teacher-hero__actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}

.teacher-hero__stamp {
  margin: 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.01em;
}

.inline-error {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-3);
  margin-top: var(--sp-4);
  padding: 9px 12px;
  border: 1px solid var(--c-danger-line);
  border-radius: var(--r-sm);
  background: var(--c-danger-bg);
  color: var(--c-danger);
  font-size: var(--fs-small);
}

.inline-error__text {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

/* ---------- 分区切换 ---------- */
.teacher-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 0 4px;
  margin-top: var(--sp-4);
  padding: 0 6px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-md);
  background: var(--c-surface);
  box-shadow: var(--shadow-xs);
}

.teacher-tab {
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 13px 12px 12px;
  border: 0;
  background: transparent;
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  font-weight: 500;
  line-height: 1.4;
  white-space: nowrap;
  transition: color var(--t-fast);
}

.teacher-tab:hover {
  color: var(--c-ink);
}

.teacher-tab .iconify {
  color: var(--c-ink-3);
  font-size: 16px;
  transition: color var(--t-fast);
}

.teacher-tab:hover .iconify {
  color: var(--c-ink-2);
}

.teacher-tab::after {
  content: '';
  position: absolute;
  right: 8px;
  bottom: 0;
  left: 8px;
  height: 2px;
  border-radius: 2px 2px 0 0;
  background: transparent;
  transition: background var(--t-fast);
}

.teacher-tab.is-active {
  color: var(--c-primary-strong);
  font-weight: 600;
}

.teacher-tab.is-active .iconify {
  color: var(--c-primary);
}

.teacher-tab.is-active::after {
  background: var(--c-primary);
}

.teacher-tab__label {
  white-space: nowrap;
}

.teacher-tab__meta {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  font-weight: 400;
  letter-spacing: 0.01em;
}

.teacher-tab__badge {
  padding: 1px 7px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  background: var(--c-surface-2);
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  font-weight: 500;
  line-height: 1.6;
}

.teacher-tab__badge--warn {
  border-color: var(--c-warning-line);
  background: var(--c-warning-bg);
  color: var(--c-warning);
}

.tab-panel {
  margin-top: var(--sp-4);
  animation: rise-in 300ms var(--ease-out) both;
}

/* ---------- KPI ---------- */
.kpi-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: var(--sp-3);
  margin-top: 0;
}

.kpi-card {
  display: flex;
  min-width: 0;
  flex-direction: column;
  padding: 14px 16px 13px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-md);
  background: var(--c-surface);
  box-shadow: var(--shadow-xs);
}

.kpi-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.kpi-card__label {
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  font-weight: 500;
  letter-spacing: 0.01em;
}

.kpi-card__icon {
  display: grid;
  width: 26px;
  height: 26px;
  flex: none;
  place-items: center;
  border-radius: var(--r-xs);
  font-size: 14px;
}

.kpi-card__icon--primary {
  background: var(--c-primary-soft);
  color: var(--c-primary);
}

.kpi-card__icon--success {
  background: var(--c-success-bg);
  color: var(--c-success);
}

.kpi-card__icon--warning {
  background: var(--c-warning-bg);
  color: var(--c-warning);
}

.kpi-card__icon--copper {
  background: var(--c-copper-soft);
  color: var(--c-copper);
}

.kpi-card__value {
  display: flex;
  align-items: baseline;
  gap: 5px;
  margin: 8px 0 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.9rem;
  font-weight: 600;
  line-height: 1.1;
  letter-spacing: -0.03em;
  font-variant-numeric: tabular-nums;
}

.kpi-card__unit {
  color: var(--c-ink-3);
  font-family: var(--font-sans);
  font-size: var(--fs-caption);
  font-weight: 500;
  letter-spacing: 0;
}

.kpi-card__foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin: 10px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.5;
}

.kpi-card__sep {
  color: var(--c-line-strong);
}

.legend-dot {
  display: inline-block;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--c-line-strong);
}

.legend-dot--primary {
  background: var(--c-primary);
}

.legend-dot--copper {
  background: var(--c-copper);
}

.split-bar,
.progress,
.level-meter {
  position: relative;
  display: flex;
  width: 100%;
  height: 5px;
  margin-top: 10px;
  overflow: hidden;
  border-radius: var(--r-pill);
  background: var(--c-surface-3);
}

.split-bar__real {
  height: 100%;
  background: var(--c-primary);
  transition: width var(--t-base);
}

.split-bar__demo {
  height: 100%;
  background: var(--c-copper);
  transition: width var(--t-base);
}

.progress > span {
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
  transition: width var(--t-base);
}

.progress--warning > span {
  background: var(--c-warning);
}

.level-meter > span {
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
  transition: width var(--t-base);
}

.level-meter__tick {
  position: absolute;
  top: 0;
  bottom: 0;
  width: 2px;
  background: var(--c-surface);
}

.level-meter__tick--1 {
  left: 33.333%;
}

.level-meter__tick--2 {
  left: 66.666%;
}

/* ---------- 面板通用 ---------- */
.teacher-columns {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: var(--sp-4);
  align-items: stretch;
  margin-top: var(--sp-4);
}

.issues-panel {
  grid-column: span 5;
}

.task-panel {
  grid-column: span 7;
}

.agent-panel {
  grid-column: span 5;
}

.check-panel {
  grid-column: span 7;
}

.panel {
  min-width: 0;
  padding: var(--sp-5) var(--sp-6) var(--sp-5);
  border: 1px solid var(--c-line);
  border-radius: var(--r-md);
  background: var(--c-surface);
  box-shadow: var(--shadow-xs);
}

.panel-head {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-3);
  margin-bottom: var(--sp-4);
}

.panel-head__main {
  display: flex;
  min-width: 0;
  align-items: flex-start;
  gap: 10px;
}

.panel-head__icon {
  display: grid;
  width: 28px;
  height: 28px;
  flex: none;
  place-items: center;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  color: var(--c-primary);
  font-size: 15px;
}

.panel-head__title {
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1rem;
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: -0.01em;
}

.panel-head__desc {
  max-width: 70ch;
  margin: 4px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.65;
}

.panel-head__meta {
  flex: none;
  padding: 3px 8px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  background: var(--c-surface-2);
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  line-height: 1.5;
  white-space: nowrap;
}

.panel-empty {
  margin: 0;
  padding: 18px 14px;
  border: 1px dashed var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  color: var(--c-ink-3);
  font-size: var(--fs-small);
  line-height: 1.65;
  text-align: center;
}

.panel-empty--tight {
  padding: 10px 12px;
  text-align: left;
}

/* ---------- 共性问题 ---------- */
.issue-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
  margin: 0;
  padding: 0;
}

.issue-row {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 14px;
  border-top: 1px solid var(--c-line);
}

.issue-row:first-child {
  padding-top: 0;
  border-top: 0;
}

.issue-row__top {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.issue-row__rank {
  flex: none;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.02em;
}

.issue-row__label {
  min-width: 0;
  flex: 1;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
  line-height: 1.55;
}

.issue-row__count {
  flex: none;
  color: var(--c-primary-strong);
  font-family: var(--font-mono);
  font-size: var(--fs-caption);
  font-variant-numeric: tabular-nums;
}

.issue-row__bar {
  height: 6px;
  overflow: hidden;
  border-radius: var(--r-pill);
  background: var(--c-surface-3);
}

.issue-row__bar > span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
  transition: width var(--t-base);
}

.issue-row__records {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-caption);
}

.issue-row__records-label {
  color: var(--c-ink-3);
}

.issue-record {
  display: inline-block;
  max-width: 100%;
  padding: 2px 8px;
  overflow: hidden;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  background: var(--c-surface-2);
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
  transition: border-color var(--t-fast), color var(--t-fast), background var(--t-fast);
}

.issue-record:hover {
  border-color: var(--c-primary-line);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  text-decoration: none;
}
/* ---------- 任务类型统计 ---------- */
.task-table-wrap {
  max-width: 100%;
  overflow-x: auto;
}

.task-table {
  width: 100%;
  min-width: 540px;
  border-collapse: collapse;
  font-size: var(--fs-small);
  font-variant-numeric: tabular-nums;
}

.task-table th,
.task-table td {
  padding: 10px 8px;
  border-bottom: 1px solid var(--c-line);
  text-align: left;
  vertical-align: top;
}

.task-table thead th {
  padding-top: 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  font-weight: 500;
  letter-spacing: 0.02em;
  white-space: nowrap;
}

.task-table tbody th {
  padding-left: 0;
  color: var(--c-ink);
  font-weight: 600;
  line-height: 1.5;
}

.task-table tbody td {
  color: var(--c-ink-2);
}

.task-table tbody tr:hover th,
.task-table tbody tr:hover td {
  background: var(--c-surface-2);
}

.task-table tfoot th,
.task-table tfoot td {
  padding-top: 11px;
  padding-bottom: 0;
  border-top: 1px solid var(--c-line-strong);
  border-bottom: 0;
  background: transparent;
  color: var(--c-ink-2);
  font-family: var(--font-sans);
  font-size: var(--fs-caption);
  font-weight: 500;
}

.task-table tfoot th {
  padding-left: 0;
  color: var(--c-ink);
  font-weight: 600;
}

.cell-stack {
  display: flex;
  min-width: 76px;
  flex-direction: column;
  gap: 5px;
}

.cell-line {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 6px;
}

.cell-strong {
  color: var(--c-ink);
  font-size: var(--fs-caption);
  font-weight: 600;
  line-height: 1.4;
  white-space: nowrap;
}

.cell-sub {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  line-height: 1.4;
  white-space: nowrap;
}

.mini-meter {
  display: block;
  width: 100%;
  height: 4px;
  overflow: hidden;
  border-radius: var(--r-pill);
  background: var(--c-surface-3);
}

.mini-meter > span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
  transition: width var(--t-base);
}

.num-zero {
  color: var(--c-ink-3);
}

.count-pill {
  display: inline-flex;
  min-width: 22px;
  align-items: center;
  justify-content: center;
  padding: 1px 6px;
  border: 1px solid var(--c-warning-line);
  border-radius: var(--r-pill);
  background: var(--c-warning-bg);
  color: var(--c-warning);
  font-family: var(--font-mono);
  font-size: var(--fs-caption);
  font-weight: 600;
  line-height: 1.6;
}

/* ---------- 智能体运行质量 ---------- */
.agent-top {
  display: grid;
  grid-template-columns: 128px minmax(0, 1fr);
  gap: var(--sp-4);
  align-items: center;
}

.donut {
  position: relative;
  width: 128px;
  height: 128px;
}

.donut svg {
  display: block;
  width: 100%;
  height: 100%;
}

.donut__track,
.donut__value {
  fill: none;
  stroke-width: 10;
}

.donut__track {
  stroke: var(--c-surface-3);
}

.donut__value {
  stroke: var(--c-primary);
  stroke-linecap: round;
  transition: stroke-dasharray var(--t-base);
}

.donut__value--warn {
  stroke: var(--c-warning);
}

.donut__center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
}

.donut__number {
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.4rem;
  font-weight: 600;
  line-height: 1.1;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
}

.donut__label {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
}

.agent-metrics {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 14px;
  margin: 0;
}

.agent-metric {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
}

.agent-metric dt {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  line-height: 1.5;
}

.agent-metric dd {
  display: flex;
  align-items: baseline;
  gap: 3px;
  margin: 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.125rem;
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.01em;
  font-variant-numeric: tabular-nums;
}

.agent-metric dd span {
  color: var(--c-ink-3);
  font-family: var(--font-sans);
  font-size: var(--fs-micro);
  font-weight: 500;
}

.agent-token-line {
  margin: 10px 0 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.agent-block {
  margin-top: var(--sp-4);
  padding-top: var(--sp-4);
  border-top: 1px solid var(--c-line);
}

.agent-block__title {
  margin: 0 0 9px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  font-weight: 600;
  letter-spacing: 0.01em;
}

.engine-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
}

.engine-row {
  display: grid;
  grid-template-columns: 112px minmax(0, 1fr) 28px;
  gap: 10px;
  align-items: center;
  font-size: var(--fs-caption);
}

.engine-row__label {
  overflow: hidden;
  color: var(--c-ink-2);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.engine-row__bar {
  height: 5px;
  overflow: hidden;
  border-radius: var(--r-pill);
  background: var(--c-surface-3);
}

.engine-row__bar > span {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: var(--c-primary);
}

.engine-row__count {
  color: var(--c-ink-2);
  font-family: var(--font-mono);
  font-size: var(--fs-caption);
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.fallback-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin: 0;
  padding: 0;
}

.fallback-item {
  padding: 9px 11px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.fallback-item__head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px;
  font-size: var(--fs-caption);
}

.fallback-item__head a {
  font-weight: 600;
}

.fallback-item__action {
  color: var(--c-ink-2);
}

.fallback-item__time {
  margin-left: auto;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.fallback-item__reason {
  margin: 5px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.6;
}

/* ---------- 迁移题来源与去重 ---------- */
.check-summary {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  margin-bottom: 12px;
}

.check-summary__stat {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.check-summary__stat strong {
  margin-right: 2px;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1rem;
  font-weight: 600;
}

.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-left: auto;
  padding: 4px 10px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  background: var(--c-surface);
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  font-weight: 500;
  white-space: nowrap;
  transition: border-color var(--t-fast), background var(--t-fast), color var(--t-fast);
}

.filter-chip:hover:not(:disabled) {
  border-color: var(--c-warning-line);
  background: var(--c-warning-bg);
  color: var(--c-warning);
}

.filter-chip.is-active {
  border-color: var(--c-warning-line);
  background: var(--c-warning-bg);
  color: var(--c-warning);
  font-weight: 600;
}

.filter-chip:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

.check-list {
  display: flex;
  max-height: 430px;
  flex-direction: column;
  gap: 10px;
  margin: 0;
  padding: 0 4px 0 0;
  overflow-y: auto;
  scrollbar-color: var(--c-line-strong) transparent;
  scrollbar-width: thin;
}

.check-item {
  padding: 11px 12px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.check-item__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
}

.check-item__title {
  min-width: 0;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
  line-height: 1.5;
}

.check-item__title:hover {
  color: var(--c-primary);
}

.status-pill {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  padding: 1px 7px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  font-size: var(--fs-micro);
  font-weight: 600;
  line-height: 1.66;
  white-space: nowrap;
}

.status-pill--pass {
  border-color: var(--c-success-line);
  background: var(--c-success-bg);
  color: var(--c-success);
}

.status-pill--warn {
  border-color: var(--c-warning-line);
  background: var(--c-warning-bg);
  color: var(--c-warning);
}

.check-item__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-top: 7px;
}

.check-item__family {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.5;
}

.similarity-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 9px;
}

.similarity-row__label {
  flex: none;
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  white-space: nowrap;
}

.meter {
  position: relative;
  height: 5px;
  flex: 1;
  min-width: 60px;
  border-radius: var(--r-pill);
  background: var(--c-surface-3);
}

.meter__fill {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  border-radius: inherit;
  background: var(--c-primary);
}

.meter__fill--flag {
  background: var(--c-warning);
}

.meter__threshold {
  position: absolute;
  top: -3px;
  bottom: -3px;
  width: 2px;
  border-radius: 1px;
  background: var(--c-ink-3);
}

.similarity-row__value {
  flex: none;
  color: var(--c-ink-2);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.check-item__details {
  margin-top: 8px;
  font-size: var(--fs-caption);
}

.check-item__details summary {
  width: fit-content;
  color: var(--c-primary);
  cursor: pointer;
  font-size: var(--fs-caption);
  line-height: 1.6;
  list-style: none;
}

.check-item__details summary::-webkit-details-marker {
  display: none;
}

.check-item__details summary::before {
  content: '+';
  margin-right: 5px;
  font-size: 11px;
}

.check-item__details[open] summary::before {
  content: '-';
}

.check-item__details p {
  margin: 6px 0 0;
  color: var(--c-ink-3);
  line-height: 1.7;
}
/* ---------- 学习记录工作台 ---------- */
.workspace {
  margin-top: 0;
}

.workspace-progress {
  display: flex;
  flex: none;
  align-items: baseline;
  gap: 6px;
  padding: 4px 10px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  background: var(--c-surface-2);
}

.workspace-progress__label {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
}

.workspace-progress__value {
  color: var(--c-ink);
  font-family: var(--font-mono);
  font-size: var(--fs-caption);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.workspace-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding: 44px 20px;
  border: 1px dashed var(--c-line-strong);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  text-align: center;
}

.workspace-empty__icon {
  display: grid;
  width: 40px;
  height: 40px;
  place-items: center;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
  color: var(--c-ink-3);
  font-size: 20px;
}

.workspace-empty__title {
  margin: 4px 0 0;
  font-size: 0.95rem;
  font-weight: 600;
}

.workspace-empty__desc {
  max-width: 46ch;
  margin: 0 0 8px;
  color: var(--c-ink-3);
  font-size: var(--fs-small);
  line-height: 1.7;
}

.workspace-grid {
  display: grid;
  grid-template-columns: 340px minmax(0, 1fr);
  gap: var(--sp-5);
  align-items: start;
}

.record-pane {
  position: sticky;
  top: 84px;
  min-width: 0;
  padding-right: var(--sp-5);
  border-right: 1px solid var(--c-line);
}

.record-tools {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.search-box {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 7px 10px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  color: var(--c-ink-3);
  font-size: 14px;
  transition: border-color var(--t-fast), box-shadow var(--t-fast), background var(--t-fast);
}

.search-box:focus-within {
  border-color: var(--c-primary);
  background: var(--c-surface);
  box-shadow: 0 0 0 3px var(--c-primary-soft);
}

.search-box input {
  width: 100%;
  min-width: 0;
  padding: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: var(--c-ink);
  font-family: inherit;
  font-size: var(--fs-small);
  line-height: 1.5;
}

.search-box input::placeholder {
  color: var(--c-ink-3);
}

.filter-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.filter-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 9px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-pill);
  background: var(--c-surface);
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  font-weight: 500;
  line-height: 1.5;
  transition: border-color var(--t-fast), background var(--t-fast), color var(--t-fast);
}

.filter-tab:hover {
  border-color: var(--c-line-strong);
  background: var(--c-surface-2);
  color: var(--c-ink);
}

.filter-tab.is-active {
  border-color: var(--c-primary-line);
  background: var(--c-primary-soft);
  color: var(--c-primary-strong);
  font-weight: 600;
}

.filter-tab__count {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  font-variant-numeric: tabular-nums;
}

.filter-tab.is-active .filter-tab__count {
  color: var(--c-primary-strong);
}

.record-list {
  display: flex;
  max-height: calc(100vh - 220px);
  flex-direction: column;
  gap: 4px;
  margin-top: 10px;
  padding-right: 2px;
  overflow-y: auto;
  scrollbar-color: var(--c-line-strong) transparent;
  scrollbar-width: thin;
}

.record-item {
  position: relative;
  display: flex;
  width: 100%;
  flex-direction: column;
  gap: 5px;
  padding: 11px 11px 11px 13px;
  border: 1px solid transparent;
  border-radius: var(--r-sm);
  background: transparent;
  color: inherit;
  text-align: left;
  transition: background var(--t-fast), border-color var(--t-fast);
}

.record-item:hover {
  background: var(--c-surface-2);
}

.record-item.is-active {
  border-color: var(--c-primary-line);
  background: var(--c-primary-soft);
}

.record-item.is-active::before {
  content: '';
  position: absolute;
  top: 10px;
  bottom: 10px;
  left: 0;
  width: 3px;
  border-radius: 0 3px 3px 0;
  background: var(--c-primary);
}

.record-item__top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 6px;
}

.record-item__title {
  display: -webkit-box;
  overflow: hidden;
  color: var(--c-ink);
  font-size: var(--fs-small);
  font-weight: 600;
  line-height: 1.5;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}

.record-item__chevron {
  flex: none;
  margin-top: 2px;
  color: var(--c-ink-3);
  font-size: 14px;
  opacity: 0;
  transition: opacity var(--t-fast), transform var(--t-fast);
}

.record-item:hover .record-item__chevron,
.record-item.is-active .record-item__chevron {
  opacity: 1;
  transform: translateX(1px);
}

.record-item__issue {
  display: -webkit-box;
  overflow: hidden;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.6;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
}

.record-item__meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin-top: 2px;
}

.record-item__time {
  margin-right: 2px;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  white-space: nowrap;
}

.record-empty {
  margin-top: 10px;
  padding: 18px 12px;
  border: 1px dashed var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  text-align: center;
}

.record-empty p {
  margin: 0 0 6px;
}

.link-button {
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--c-primary);
  font-size: var(--fs-caption);
  font-weight: 500;
}

.link-button:hover {
  text-decoration: underline;
}

/* ---------- 记录详情 ---------- */
.record-detail {
  min-width: 0;
}

.detail-head {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--sp-3);
  padding-bottom: var(--sp-4);
  border-bottom: 1px solid var(--c-line);
}

.detail-head__main {
  min-width: 0;
  flex: 1;
}

.detail-kicker {
  margin: 0;
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  letter-spacing: 0.05em;
}

.detail-title {
  margin: 7px 0 0;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.2rem;
  font-weight: 600;
  line-height: 1.4;
  letter-spacing: -0.01em;
}

.detail-tags {
  margin: 9px 0 0;
}

.detail-facts {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px 16px;
  margin: 0;
  padding: var(--sp-4) 0;
  border-bottom: 1px solid var(--c-line);
}

.fact {
  min-width: 0;
}

.fact dt {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  line-height: 1.5;
}

.fact dd {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
  margin: 4px 0 0;
  color: var(--c-ink);
  font-size: var(--fs-caption);
  font-weight: 500;
  line-height: 1.55;
  overflow-wrap: anywhere;
}

.detail-block {
  padding: var(--sp-4) 0;
  border-bottom: 1px solid var(--c-line);
}

.detail-block:last-of-type {
  border-bottom: 0;
}

.detail-block__head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 4px 10px;
  margin-bottom: 9px;
}

.detail-block__title {
  margin: 0 0 9px;
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 0.9rem;
  font-weight: 600;
  letter-spacing: -0.005em;
}

.detail-block__head .detail-block__title {
  margin-bottom: 0;
}

.detail-block__hint {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
}

.muted-text {
  margin: 0;
  color: var(--c-ink-3);
  font-size: var(--fs-small);
  line-height: 1.7;
}

.muted-text--tight {
  font-size: var(--fs-caption);
}

.issue-quote {
  margin: 0;
  padding: 10px 12px;
  border-left: 2px solid var(--c-primary);
  border-radius: 0 var(--r-xs) var(--r-xs) 0;
  background: var(--c-surface-2);
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  line-height: 1.75;
}

.summary-scroll {
  max-height: 280px;
  padding: 12px 14px;
  overflow-y: auto;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  line-height: 1.8;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  scrollbar-color: var(--c-line-strong) transparent;
  scrollbar-width: thin;
}

.trail-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.trail-item {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
  padding: 10px 12px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.trail-item__label {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  line-height: 1.5;
}

.trail-item__value {
  color: var(--c-ink);
  font-family: var(--font-heading);
  font-size: 1.05rem;
  font-weight: 600;
  line-height: 1.3;
  letter-spacing: -0.01em;
  font-variant-numeric: tabular-nums;
}

.trail-item__flag {
  color: var(--c-ink-3);
  font-size: var(--fs-micro);
  line-height: 1.5;
}

.trail-item__flag--good {
  color: var(--c-success);
}

.agent-run {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed var(--c-line);
}

.agent-run__tags {
  margin: 0;
}

.agent-run__note {
  margin: 6px 0 0;
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.65;
  overflow-wrap: anywhere;
}

.agent-run__note--warn {
  color: var(--c-warning);
}

.process-list {
  display: grid;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.process-item {
  display: grid;
  gap: 6px;
  padding: 10px 12px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.process-item__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
}

.process-item__meta {
  color: var(--c-ink-3);
  font-size: var(--fs-caption);
  line-height: 1.5;
  font-variant-numeric: tabular-nums;
}

.process-item__signals {
  margin: 0;
}

.trail-reason {
  margin: 10px 0 0;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.65;
  overflow-wrap: anywhere;
}

.review-questions {
  margin: 0 0 14px;
  padding: 10px 12px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface-2);
}

.review-questions__list {
  margin: 6px 0;
  padding-left: 20px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.75;
}

.review-oral-current {
  margin: 0 0 10px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.65;
}

.review-check {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.6;
  cursor: pointer;
}

.guardrail-list {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed var(--c-line);
}

.guardrail-list__items {
  display: grid;
  gap: 6px;
  margin: 6px 0 0;
  padding: 0;
  list-style: none;
}

.guardrail-list__items li {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 8px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  line-height: 1.6;
}

.guardrail-list__label {
  font-weight: 600;
}

.guardrail-list__reason {
  color: var(--c-ink-3);
  overflow-wrap: anywhere;
}

/* ---------- 复核 ---------- */
.review-current {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 4px 8px;
  margin: 0 0 12px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
}

.review-current strong {
  color: var(--c-success);
  font-weight: 600;
}

.review-current__time {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
}

.review-field {
  margin-top: 12px;
}

.review-field__label {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 7px;
  color: var(--c-ink-2);
  font-size: var(--fs-caption);
  font-weight: 500;
}

.review-field__count {
  color: var(--c-ink-3);
  font-family: var(--font-mono);
  font-size: var(--fs-micro);
  font-weight: 400;
}

.review-verdict {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.review-verdict__option {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 9px 10px;
  border: 1px solid var(--c-line);
  border-radius: var(--r-sm);
  background: var(--c-surface);
  color: var(--c-ink-2);
  font-size: var(--fs-small);
  font-weight: 500;
  line-height: 1.4;
  transition: border-color var(--t-fast), background var(--t-fast), color var(--t-fast);
}

.review-verdict__option:hover {
  border-color: var(--c-line-strong);
  background: var(--c-surface-2);
}

.review-verdict__dot {
  width: 8px;
  height: 8px;
  flex: none;
  border: 1.5px solid var(--c-line-strong);
  border-radius: 50%;
  background: transparent;
  transition: border-color var(--t-fast), background var(--t-fast);
}

.review-verdict__option.is-active {
  font-weight: 600;
}

.review-verdict__option.is-active.is-agree {
  border-color: var(--c-success-line);
  background: var(--c-success-bg);
  color: var(--c-success);
}

.review-verdict__option.is-active.is-agree .review-verdict__dot {
  border-color: var(--c-success);
  background: var(--c-success);
}

.review-verdict__option.is-active.is-partly {
  border-color: var(--c-warning-line);
  background: var(--c-warning-bg);
  color: var(--c-warning);
}

.review-verdict__option.is-active.is-partly .review-verdict__dot {
  border-color: var(--c-warning);
  background: var(--c-warning);
}

.review-verdict__option.is-active.is-disagree {
  border-color: var(--c-danger-line);
  background: var(--c-danger-bg);
  color: var(--c-danger);
}

.review-verdict__option.is-active.is-disagree .review-verdict__dot {
  border-color: var(--c-danger);
  background: var(--c-danger);
}

.review-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}

.detail-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding-top: var(--sp-4);
  border-top: 1px solid var(--c-line);
}

/* ---------- 响应式 ---------- */
@media (max-width: 1120px) {
  .kpi-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .kpi-card:last-child {
    grid-column: span 2;
  }

  .teacher-columns {
    grid-template-columns: minmax(0, 1fr);
  }

  .issues-panel,
  .task-panel,
  .agent-panel,
  .check-panel {
    grid-column: auto;
  }
}

@media (max-width: 980px) {
  .workspace-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--sp-4);
  }

  .record-pane {
    position: static;
    padding-right: 0;
    padding-bottom: var(--sp-4);
    border-right: 0;
    border-bottom: 1px solid var(--c-line);
  }

  .record-list {
    max-height: 320px;
  }
}

@media (max-width: 860px) {
  .teacher-hero {
    align-items: flex-start;
    flex-direction: column;
  }

  .teacher-hero__side {
    align-items: flex-start;
  }

  .teacher-hero__actions {
    justify-content: flex-start;
  }
}

@media (max-width: 720px) {
  .teacher-hero {
    margin-top: var(--sp-4);
    padding: var(--sp-5);
  }

  .teacher-tabs {
    flex-wrap: nowrap;
    padding: 0 2px;
    overflow-x: auto;
    scrollbar-width: none;
  }

  .teacher-tabs::-webkit-scrollbar {
    display: none;
  }

  .teacher-tab {
    padding: 12px 10px 11px;
  }

  .teacher-tab::after {
    right: 6px;
    left: 6px;
  }

  .teacher-tab__meta {
    display: none;
  }

  .teacher-title {
    font-size: 1.65rem;
  }

  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .kpi-card {
    padding: 12px 13px 11px;
  }

  .kpi-card__value {
    font-size: 1.65rem;
  }

  .panel {
    padding: var(--sp-4);
  }

  .detail-facts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .agent-top {
    grid-template-columns: 112px minmax(0, 1fr);
  }

  .donut {
    width: 112px;
    height: 112px;
  }

  .trail-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 520px) {
  .teacher-hero__actions {
    width: 100%;
  }

  .teacher-hero__actions > * {
    flex: 1 1 auto;
  }

  .review-verdict {
    gap: 6px;
  }

  .review-verdict__option {
    gap: 5px;
    padding: 8px 7px;
    font-size: var(--fs-caption);
  }

  .trail-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .agent-top {
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
  }

  .filter-chip {
    margin-left: 0;
  }

  .engine-row {
    grid-template-columns: 96px minmax(0, 1fr) 24px;
  }

  .workspace-progress {
    align-self: flex-start;
  }
}
</style>
