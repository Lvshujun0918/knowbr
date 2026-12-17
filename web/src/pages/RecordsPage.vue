<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { api } from '../api/client'
import type { RecordDTO, SessionListStorage } from '../types'
import { errorMessage, formatDateTime, transferScoreText } from '../lib/utils'
import AlertBox from '../components/AlertBox.vue'
import StateBlock from '../components/StateBlock.vue'
import UiConfirm from '../components/ui/UiConfirm.vue'

const records = ref<RecordDTO[]>([])
const storage = ref<SessionListStorage | null>(null)
const loading = ref(true)
const loadError = ref('')
const actionError = ref('')
const deletingId = ref('')
const clearing = ref(false)

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const res = await api.listSessions()
    records.value = res.records
    storage.value = res.storage
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

/** 待确认的操作：删除单条或清空全部。确认框自己不做请求，只回传意图。 */
const pending = ref<{ kind: 'delete'; record: RecordDTO } | { kind: 'clear' } | null>(null)

const confirmOpen = computed({
  get: () => pending.value !== null,
  set: (value: boolean) => {
    if (!value) pending.value = null
  },
})

const confirmTitle = computed(() => {
  const p = pending.value
  if (!p) return ''
  return p.kind === 'delete' ? `删除学习记录「${p.record.title}」？` : `清空全部 ${records.value.length} 条学习记录？`
})

const confirmDescription = computed(() =>
  pending.value?.kind === 'delete' ? '记录、提示轨迹与迁移结果会一起删除，无法恢复。' : '本机保存的所有记录都会删除，无法恢复。',
)

const confirmBusy = computed(() => (pending.value?.kind === 'delete' ? deletingId.value !== '' : clearing.value))

const confirmText = computed(() => (pending.value?.kind === 'delete' ? '删除' : '清空'))

function askRemove(record: RecordDTO): void {
  pending.value = { kind: 'delete', record }
}

function askClear(): void {
  pending.value = { kind: 'clear' }
}

/** 从上传报告进入对话的记录打开对话页；旧记录只保留列表信息。 */
function recordLink(record: RecordDTO): string | null {
  return record.materialId ? `/chat/${record.id}` : null
}

async function runConfirm(): Promise<void> {
  const p = pending.value
  if (!p) return
  if (p.kind === 'delete') await performDelete(p.record)
  else await performClear()
}

async function performDelete(record: RecordDTO): Promise<void> {
  actionError.value = ''
  deletingId.value = record.id
  try {
    await api.deleteSession(record.id)
    records.value = records.value.filter((r) => r.id !== record.id)
    if (storage.value) {
      // 说明文字里的三条计数必须同时跟着变，否则删除后会与列表实际条数不一致。
      storage.value = {
        ...storage.value,
        total: Math.max(0, storage.value.total - 1),
        demoRecords: Math.max(0, storage.value.demoRecords - (record.isDemo ? 1 : 0)),
        realRecords: Math.max(0, storage.value.realRecords - (record.isDemo ? 0 : 1)),
      }
    }
  } catch (err) {
    actionError.value = errorMessage(err)
  } finally {
    deletingId.value = ''
    pending.value = null
  }
}

async function performClear(): Promise<void> {
  actionError.value = ''
  clearing.value = true
  try {
    await api.clearSessions()
    records.value = []
    if (storage.value) storage.value = { ...storage.value, total: 0, demoRecords: 0, realRecords: 0 }
  } catch (err) {
    actionError.value = errorMessage(err)
  } finally {
    clearing.value = false
    pending.value = null
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <header class="page-head page-head--row">
      <div>
        <h1 class="page-title">
          <span class="page-title__icon"><UIcon name="i-lucide-clipboard-list" /></span>
          学习记录
        </h1>
        <p class="page-lead">保存在本机服务端数据库中的学习过程记录。</p>
      </div>
      <div class="page-head__actions">
        <UButton to="/app" color="primary" icon="i-lucide-plus">开始新的学习诊断</UButton>
        <UButton v-if="records.length > 0" type="button" color="error" variant="solid" icon="i-lucide-trash" :loading="clearing" @click="askClear">
          {{ clearing ? '正在清空…' : '清空全部' }}
        </UButton>
      </div>
    </header>

    <AlertBox v-if="storage" kind="info" title="记录保存说明">
      {{ storage.note }}（当前共 {{ storage.total }} 条：演示记录 {{ storage.demoRecords }} 条，真实提交 {{ storage.realRecords }} 条。）
    </AlertBox>

    <StateBlock v-if="loading" variant="loading" title="正在读取学习记录…" />
    <StateBlock v-else-if="loadError" variant="error" title="读取失败" :message="loadError">
      <UButton type="button" color="neutral" variant="outline" icon="i-lucide-refresh-cw" @click="load">重试</UButton>
    </StateBlock>
    <StateBlock v-else-if="records.length === 0" variant="empty" title="还没有学习记录" message="提交一次实验材料并完成诊断后，记录会显示在这里。">
      <UButton to="/app" color="primary" icon="i-lucide-plus">开始学习诊断</UButton>
    </StateBlock>

    <template v-else>
      <AlertBox v-if="actionError" kind="danger">{{ actionError }}</AlertBox>
      <div class="table-scroll card card--flush">
        <table class="table table--records" aria-label="学习记录列表">
          <thead>
            <tr>
              <th scope="col">记录</th>
              <th scope="col">创建时间</th>
              <th scope="col">状态</th>
              <th scope="col">主要问题</th>
              <th scope="col">提示等级</th>
              <th scope="col">迁移得分</th>
              <th scope="col">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in records" :key="r.id">
              <td>
                <RouterLink v-if="recordLink(r)" :to="recordLink(r)!" class="record-title">{{ r.title }}</RouterLink>
                <span v-else class="record-title">{{ r.title }}</span>
                <div class="tag-row">
                  <span v-if="r.isDemo" class="tag tag--demo">演示报告</span>
                  <span v-if="!recordLink(r)" class="tag tag--neutral">历史记录</span>
                  <span v-if="r.teacherIntervention" class="tag tag--danger">建议教师介入</span>
                </div>
              </td>
              <td class="table__nowrap">{{ formatDateTime(r.createdAt) }}</td>
              <td><span class="tag tag--status">{{ r.statusLabel }}</span></td>
              <td class="table__ellipsis" :title="r.mainIssue">{{ r.mainIssue || '—' }}</td>
              <td>
                <template v-if="r.hintLevelsUsed && r.hintLevelsUsed.length > 0">
                  <span v-for="l in r.hintLevelsUsed" :key="l" class="tag tag--hint">{{ l }} 级</span>
                </template>
                <span v-else>未使用</span>
              </td>
              <td class="table__nowrap">{{ transferScoreText(r.transferScore, r.transferMaxScore) }}</td>
              <td class="table__nowrap">
                <div class="row-actions">
                  <UButton v-if="recordLink(r)" :to="recordLink(r)!" color="neutral" variant="ghost" size="xs" trailing-icon="i-lucide-chevron-right">查看详情</UButton>
                  <UButton type="button" color="error" variant="ghost" size="xs" icon="i-lucide-trash" :loading="deletingId === r.id" @click="askRemove(r)">
                    {{ deletingId === r.id ? '删除中…' : '删除' }}
                  </UButton>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <UiConfirm
      v-model:open="confirmOpen"
      :title="confirmTitle"
      :description="confirmDescription"
      :confirm-text="confirmText"
      tone="danger"
      :busy="confirmBusy"
      @confirm="runConfirm"
    />
  </div>
</template>
