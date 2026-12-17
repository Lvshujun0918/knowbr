<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { api, exportUrl } from '../api/client'
import type {
  AgentQuality,
  CommonIssue,
  TeacherCounts,
  TeacherRecord,
  TeacherTaskStat,
  TeacherTransferCheck,
  TeacherVerdictOption,
} from '../types'
import { copyText, errorMessage, formatDateTime, pct } from '../lib/utils'
import { appState, ensureMeta } from '../state'
import AlertBox from '../components/AlertBox.vue'
import StateBlock from '../components/StateBlock.vue'

const records = ref<TeacherRecord[]>([])
const commonIssues = ref<CommonIssue[]>([])
const counts = ref<TeacherCounts | null>(null)
const byTaskType = ref<TeacherTaskStat[]>([])
const transferChecks = ref<TeacherTransferCheck[]>([])
const agentQuality = ref<AgentQuality | null>(null)
const onlyFlagged = ref(false)
const reviewOptions = ref<TeacherVerdictOption[]>([])
const note = ref('')
const loading = ref(true)
const loadError = ref('')
const copiedId = ref('')

/** 每条记录正在编辑的复核草稿，按记录 ID 存放。 */
interface ReviewDraft {
  verdict: string
  note: string
}
const reviewDraft = ref<Record<string, ReviewDraft>>({})
const reviewSaving = ref('')
const reviewErrors = ref<Record<string, string>>({})
const reviewMessages = ref<Record<string, string>>({})

/** 复核选项转成下拉需要的结构；标签仍然来自服务端。 */
const verdictOptions = computed(() => reviewOptions.value.map((o) => ({ value: o.code, label: o.label })))

/** 迁移题里被判定为「与示例或历史题目过近」的条数。 */
const flaggedCount = computed(() => transferChecks.value.filter((c) => c.duplicate).length)

/** 勾选「只看需复查」时只留过近的题目。 */
const visibleChecks = computed(() =>
  onlyFlagged.value ? transferChecks.value.filter((c) => c.duplicate) : transferChecks.value,
)

/** 引擎中文名来自 /api/meta，不在页面里写死引擎 switch。 */
const engineLabels = computed(() => {
  const m = new Map<string, string>()
  for (const e of appState.meta?.agent?.engines ?? []) m.set(e.name, e.label)
  return m
})

function engineLabel(name: string): string {
  return engineLabels.value.get(name) ?? name
}

function lastRunDurationMs(item: TeacherRecord): number {
  return item.lastRun?.durationMs ?? item.record.lastLatencyMs ?? 0
}

const titleById = computed(() => {
  const m = new Map<string, string>()
  for (const r of records.value) m.set(r.record.id, r.record.title)
  return m
})

/** 用服务端返回的记录重建复核草稿：已复核过的记录带出上次的结论与备注。 */
function seedDrafts(list: TeacherRecord[]): void {
  const next: Record<string, ReviewDraft> = {}
  for (const item of list) {
    next[item.record.id] = {
      verdict: item.record.teacherReview?.verdict ?? reviewOptions.value[0]?.code ?? 'agree',
      note: item.record.teacherReview?.note ?? '',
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
    reviewOptions.value = res.reviewOptions ?? []
    note.value = res.note
    seedDrafts(res.records)
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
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
    const res = await api.saveTeacherReview(id, draft.verdict, draft.note)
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
    reviewMessages.value = { ...reviewMessages.value, [id]: '已清除复核结论。' }
    await load(true)
  } catch (err) {
    reviewErrors.value = { ...reviewErrors.value, [id]: errorMessage(err) }
  } finally {
    reviewSaving.value = ''
  }
}

onMounted(() => {
  void ensureMeta()
  void load()
})
</script>

<template>
  <div class="page">
    <header class="page-head">
      <h1 class="page-title">
        <span class="page-title__icon"><UIcon name="i-lucide-graduation-cap" /></span>
        教师视图
      </h1>
      <p class="page-lead">查看已保存学习记录的结构化摘要与共性问题，并对诊断结论做人工复核。</p>
    </header>

    <StateBlock v-if="loading" variant="loading" title="正在读取教师视图…" />
    <StateBlock v-else-if="loadError" variant="error" title="读取失败" :message="loadError">
      <UButton type="button" color="neutral" variant="outline" icon="i-lucide-refresh-cw" @click="load()">重试</UButton>
    </StateBlock>

    <template v-else>
      <AlertBox kind="info" title="统计口径说明">{{ note }}</AlertBox>

      <div v-if="counts" class="stat-strip">
        <div class="stat-strip__item">
          <span class="stat-strip__value">{{ counts.total }}</span>
          <span class="stat-strip__label">记录总数</span>
        </div>
        <div class="stat-strip__item">
          <span class="stat-strip__value">{{ counts.real }}</span>
          <span class="stat-strip__label">真实提交</span>
        </div>
        <div class="stat-strip__item">
          <span class="stat-strip__value">{{ counts.demo }}</span>
          <span class="stat-strip__label">模拟案例</span>
        </div>
      </div>

      <section v-if="agentQuality" class="card" aria-labelledby="agent-quality-title">
        <h2 id="agent-quality-title" class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-square-activity" /></span>
          智能体运行质量
        </h2>
        <p class="side-note">基于已保存的决策运行记录统计；回退率 = 触发链上回退的运行数 / 决策运行总数，数字只来自本机记录。</p>
        <div class="stat-strip">
          <div class="stat-strip__item">
            <span class="stat-strip__value">{{ agentQuality.totalRuns }}</span>
            <span class="stat-strip__label">决策运行</span>
          </div>
          <div class="stat-strip__item">
            <span class="stat-strip__value">{{ agentQuality.fallbackRuns }}</span>
            <span class="stat-strip__label">触发回退</span>
          </div>
          <div class="stat-strip__item">
            <span class="stat-strip__value">{{ pct(agentQuality.fallbackRate) }}</span>
            <span class="stat-strip__label">回退率</span>
          </div>
          <div class="stat-strip__item">
            <span class="stat-strip__value">{{ (agentQuality.avgDurationMs / 1000).toFixed(1) }}s</span>
            <span class="stat-strip__label">平均决策耗时</span>
          </div>
          <div class="stat-strip__item">
            <span class="stat-strip__value">{{ agentQuality.totalTokens }}</span>
            <span class="stat-strip__label">累计 token</span>
          </div>
        </div>
        <div v-if="Object.keys(agentQuality.byEngine).length > 0" class="tag-row">
          <span class="tag-row__label">按引擎：</span>
          <span v-for="(count, engine) in agentQuality.byEngine" :key="engine" class="tag tag--neutral">
            {{ engineLabel(String(engine)) }} · {{ count }}
          </span>
        </div>
        <div v-if="agentQuality.recentFallbacks.length > 0">
          <h3 class="card__subtitle">最近回退记录</h3>
          <ul class="list list--tight">
            <li v-for="fb in agentQuality.recentFallbacks" :key="`${fb.traceId}-${fb.createdAt}`">
              <RouterLink :to="`/session/${fb.sessionId}`">{{ fb.engineLabel || engineLabel(fb.engine) }}</RouterLink>
              · {{ fb.actionLabel || fb.action }}
              <span class="side-note">回退原因：{{ fb.reason }}</span>
            </li>
          </ul>
        </div>
      </section>

      <section class="card" aria-labelledby="common-title">
        <h2 id="common-title" class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-list-tree" /></span>
          共性问题（基于已保存记录）
        </h2>
        <p v-if="commonIssues.length === 0" class="state-block__message">暂无足够记录统计共性问题。</p>
        <ul v-else class="common-list">
          <li v-for="ci in commonIssues" :key="ci.code" class="common-list__item">
            <span class="tag tag--category">{{ ci.label }}</span>
            <span class="common-list__count">出现 {{ ci.count }} 次</span>
            <span class="common-list__records">
              涉及记录：
              <RouterLink v-for="rid in ci.recordIds" :key="rid" :to="`/session/${rid}`" class="common-list__link">
                {{ titleById.get(rid) ?? rid }}
              </RouterLink>
            </span>
          </li>
        </ul>
      </section>

      <section class="card" aria-labelledby="task-stats-title">
        <h2 id="task-stats-title" class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-chart-column" /></span>
          按任务类型看本机记录
        </h2>
        <p class="side-note">
          只统计已有记录：用过提示才计入「平均最高提示等级」，作答并评过分才计入「平均得分率」，其余情况记作「—」。
        </p>
        <p v-if="byTaskType.length === 0" class="state-block__message">还没有记录可以按任务类型汇总。</p>
        <div v-else class="table-scroll">
          <table class="table">
            <thead>
              <tr>
                <th scope="col">任务类型</th>
                <th scope="col">记录数</th>
                <th scope="col">用过提示</th>
                <th scope="col">平均最高提示等级</th>
                <th scope="col">作答迁移题</th>
                <th scope="col">平均得分率</th>
                <th scope="col">教师介入</th>
                <th scope="col">已复核</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="t in byTaskType" :key="t.code">
                <th scope="row">{{ t.label }}</th>
                <td>{{ t.records }}</td>
                <td>{{ t.hintUsed }}</td>
                <td>{{ t.hintUsed > 0 ? t.avgTopHintLevel.toFixed(1) : '—' }}</td>
                <td>{{ t.transferScored }}</td>
                <td>{{ t.transferScored > 0 ? pct(t.avgTransferRate) : '—' }}</td>
                <td>{{ t.intervention }}</td>
                <td>{{ t.reviewed }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="card" aria-labelledby="transfer-checks-title">
        <h2 id="transfer-checks-title" class="card__title title-with-icon">
          <span class="title-icon"><UIcon name="i-lucide-repeat-2" /></span>
          迁移题来源与去重
        </h2>
        <p class="side-note">
          题目由规则模板组合生成，生成后与示例情境、本机历史题目比对字符二元组相似度；达到阈值判为过近，需要复查。
        </p>
        <p v-if="transferChecks.length === 0" class="state-block__message">还没有生成过迁移题。</p>
        <template v-else>
          <div class="tag-row">
            <span class="tag tag--neutral">共 {{ transferChecks.length }} 道</span>
            <span v-if="flaggedCount > 0" class="tag tag--warning">{{ flaggedCount }} 道需复查</span>
            <label class="tag-row__label">
              <input v-model="onlyFlagged" type="checkbox" />
              只看需复查
            </label>
          </div>
          <div class="table-scroll">
            <table class="table">
              <thead>
                <tr>
                  <th scope="col">记录</th>
                  <th scope="col">任务类型</th>
                  <th scope="col">题目族</th>
                  <th scope="col">来源</th>
                  <th scope="col">最高相似度 / 阈值</th>
                  <th scope="col">结论</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in visibleChecks" :key="c.recordId">
                  <td>
                    <RouterLink :to="`/session/${c.recordId}`" class="record-title">{{ c.title }}</RouterLink>
                  </td>
                  <td>{{ c.taskTypeLabel }}</td>
                  <td>{{ c.familyLabel || '—' }}</td>
                  <td>{{ c.sourceLabel || c.source }}</td>
                  <td class="table__nowrap">{{ c.similarityMax.toFixed(2) }} / {{ c.threshold.toFixed(2) }}</td>
                  <td>
                    <span class="tag" :class="c.duplicate ? 'tag--warning' : 'tag--success'">
                      {{ c.duplicate ? '需复查' : '通过' }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </section>

      <StateBlock
        v-if="records.length === 0"
        variant="empty"
        title="还没有学习记录"
        message="学生完成学习诊断后，这里会显示每条记录的摘要与共性问题。"
      />

      <div v-else class="teacher-list">
        <article v-for="item in records" :key="item.record.id" class="card teacher-card">
          <header class="teacher-card__head">
            <h2 class="teacher-card__title">
              <RouterLink :to="`/session/${item.record.id}`">{{ item.record.title }}</RouterLink>
            </h2>
            <div class="tag-row">
              <span v-if="item.record.isDemo" class="tag tag--demo">模拟案例</span>
              <span class="tag tag--status">{{ item.record.statusLabel }}</span>
              <span v-if="item.intervention" class="tag tag--danger">建议教师介入</span>
              <span v-if="item.record.teacherReview" class="tag tag--success">已复核</span>
            </div>
          </header>
          <dl class="kv">
            <div class="kv__row">
              <dt>创建时间</dt>
              <dd>{{ formatDateTime(item.record.createdAt) }}</dd>
            </div>
            <div class="kv__row">
              <dt>主要问题</dt>
              <dd>{{ item.mainIssue || '—' }}</dd>
            </div>
            <div class="kv__row">
              <dt>智能体</dt>
              <dd>
                <template v-if="item.lastRun || item.record.lastEngine">
                  <span class="tag tag--neutral">
                    {{ item.lastRun?.engineLabel || engineLabel(item.record.lastEngine || item.lastRun?.engine || '') }}
                    <template v-if="lastRunDurationMs(item) > 0"> · {{ (lastRunDurationMs(item) / 1000).toFixed(1) }}s</template>
                  </span>
                  <span v-if="item.lastRun?.totalTokens" class="tag tag--neutral">{{ item.lastRun.totalTokens }} tokens</span>
                  <span v-if="item.lastRun?.fallbackReason" class="tag tag--warning">发生回退</span>
                  <div v-if="item.lastRun?.fallbackReason" class="side-note">
                    回退原因：{{ item.lastRun.fallbackReason }}
                  </div>
                  <div v-if="item.lastRun?.traceId" class="side-note">最近动作：{{ item.lastRun.actionLabel || item.lastRun.action }} · trace {{ item.lastRun.traceId }}</div>
                </template>
                <span v-else>未运行</span>
              </dd>
            </div>
            <div class="kv__row">
              <dt>提示等级</dt>
              <dd>
                <template v-if="item.hintLevels && item.hintLevels.length > 0">
                  <span v-for="l in item.hintLevels" :key="l" class="tag tag--hint">{{ l }} 级</span>
                </template>
                <span v-else>未使用</span>
              </dd>
            </div>
          </dl>
          <div class="teacher-card__summary">
            <h3 class="card__subtitle">教师摘要</h3>
            <p v-if="item.summary" class="side-note side-note--pre">{{ item.summary }}</p>
            <p v-else class="state-block__message">尚未生成学习反馈摘要（该记录可能还未完成迁移测试）。</p>
          </div>

          <div class="teacher-card__review">
            <h3 class="card__subtitle">我的复核</h3>
            <p v-if="item.record.teacherReview" class="side-note">
              当前结论：{{ item.record.teacherReview.verdictLabel }}（{{ formatDateTime(item.record.teacherReview.updatedAt) }}）
            </p>
            <p v-else class="state-block__message">还没有复核过。复核只记录你的判断，不会改动机器给出的诊断。</p>
            <template v-if="reviewDraft[item.record.id]">
              <div class="field">
                <span class="field__label">结论</span>
                <USelect
                  :model-value="reviewDraft[item.record.id].verdict"
                  :items="verdictOptions"
                  aria-label="复核结论"
                  class="w-full"
                  @update:model-value="(v: string) => setVerdict(item.record.id, String(v))"
                />
              </div>
              <div class="field">
                <label class="field__label" :for="`review-note-${item.record.id}`">备注（选填，500 字以内）</label>
                <UTextarea
                  :id="`review-note-${item.record.id}`"
                  v-model="reviewDraft[item.record.id].note"
                  :rows="2"
                  placeholder="例如：诊断指向的问题成立，但学生已经在材料里算过逐类召回率，误判来自粘贴不完整。"
                class="w-full" />
              </div>
            </template>
            <p v-if="reviewErrors[item.record.id]" class="form-error" role="alert">{{ reviewErrors[item.record.id] }}</p>
            <p v-if="reviewMessages[item.record.id]" class="form-ok" role="status">{{ reviewMessages[item.record.id] }}</p>
            <div class="form-actions">
              <UButton
                type="button"
                color="primary"
                size="sm"
                icon="i-lucide-check"
                :loading="reviewSaving === item.record.id"
                @click="saveReview(item)"
              >
                {{ reviewSaving === item.record.id ? '正在保存…' : '保存复核' }}
              </UButton>
              <UButton
                v-if="item.record.teacherReview"
                type="button"
                color="neutral"
                variant="ghost"
                size="sm"
                icon="i-lucide-eraser"
                :disabled="reviewSaving === item.record.id"
                @click="clearReview(item)"
              >
                清除复核
              </UButton>
            </div>
          </div>

          <footer class="teacher-card__foot">
            <UButton :to="`/session/${item.record.id}`" color="neutral" variant="outline" size="sm" icon="i-lucide-eye">查看详情</UButton>
            <UButton v-if="item.summary" type="button" color="neutral" variant="ghost" size="sm" icon="i-lucide-copy" @click="copySummary(item)">
              {{ copiedId === item.record.id ? '已复制' : '复制摘要' }}
            </UButton>
            <UButton v-if="item.summary" :href="exportUrl(item.record.id, 'md')" download color="neutral" variant="ghost" size="sm" icon="i-lucide-download">导出 Markdown</UButton>
          </footer>
        </article>
      </div>
    </template>
  </div>
</template>
