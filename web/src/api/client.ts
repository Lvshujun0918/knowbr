import type {
  AgentDecisionResponse,
  AgentRunsResponse,
  AskResponse,
  AgentStepResponse,
  ApiErrorBody,
  DeleteResponse,
  DemoCasesResponse,
  HintResponse,
  MetaResponse,
  MetricsComputeRequest,
  MetricsComputeResponse,
  RevisionResponse,
  ChatResponse,
  MaterialResponse,
  SessionListResponse,
  SessionResponse,
  Submission,
  SummaryResponse,
  TeacherOverviewResponse,
  TeacherReviewResponse,
  TransferCompleteResponse,
  TransferQuestionResponse,
  TransferResponse,
} from '../types'

/** 统一 API 错误：message 始终为可直接展示的中文提示。 */
export class ApiError extends Error {
  readonly code: string
  readonly field?: string
  readonly detail?: string
  readonly status: number

  constructor(code: string, message: string, status: number, field?: string, detail?: string) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
    this.field = field
    this.detail = detail
  }
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null
}

async function requestRaw<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, init)
  } catch {
    throw new ApiError(
      'NETWORK_ERROR',
      '无法连接服务端。请确认后端已启动（默认 http://127.0.0.1:8080），你已填写的内容不会丢失。',
      0,
    )
  }

  let data: unknown
  try {
    data = await res.json()
  } catch {
    throw new ApiError('BAD_RESPONSE', `服务端返回了无法解析的内容（HTTP ${res.status}）。`, res.status)
  }

  const body = isRecord(data) ? data : {}
  if (!res.ok || body.ok === false) {
    const err = (body.error ?? {}) as Partial<ApiErrorBody>
    throw new ApiError(
      typeof err.code === 'string' ? err.code : `HTTP_${res.status}`,
      typeof err.message === 'string' && err.message !== '' ? err.message : '请求失败，请稍后重试。',
      res.status,
      typeof err.field === 'string' ? err.field : undefined,
      typeof err.detail === 'string' ? err.detail : undefined,
    )
  }
  return data as T
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  return requestRaw<T>(path, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...(init?.headers ?? {}) },
  })
}

export const api = {
  getMeta: () => request<MetaResponse>('/api/meta'),

  getDemoCases: () => request<DemoCasesResponse>('/api/demo-cases'),

  computeMetrics: (body: MetricsComputeRequest) =>
    request<MetricsComputeResponse>('/api/metrics/compute', { method: 'POST', body: JSON.stringify(body) }),

  createSession: (submission: Submission) =>
    request<SessionResponse>('/api/sessions', { method: 'POST', body: JSON.stringify(submission) }),

  // 上传报告材料（MinerU 外部解析）与两页对话流程
  createMaterialText: (content: string, title = '') =>
    requestRaw<MaterialResponse>('/api/materials', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ title, content }),
    }),

  createMaterialFile: (file: File, title = '') => {
    const form = new FormData()
    form.append('file', file)
    if (title.trim() !== '') form.append('title', title.trim())
    return requestRaw<MaterialResponse>('/api/materials', { method: 'POST', body: form })
  },

  getMaterial: (id: string) => request<MaterialResponse>(`/api/materials/${encodeURIComponent(id)}`),

  createSessionFromMaterial: (materialId: string) =>
    request<SessionResponse>(`/api/materials/${encodeURIComponent(materialId)}/sessions`, {
      method: 'POST',
      body: '{}',
    }),

  getChat: (sessionId: string) =>
    request<ChatResponse>(`/api/sessions/${encodeURIComponent(sessionId)}/chat`),

  postChat: (sessionId: string, message: string) =>
    request<ChatResponse>(`/api/sessions/${encodeURIComponent(sessionId)}/chat`, {
      method: 'POST',
      body: JSON.stringify({ message }),
    }),

  postChatAction: (
    sessionId: string,
    action: 'hint' | 'revision' | 'transfer' | 'transfer_answer' | 'complete',
    payload: { content?: string; answer?: string } = {},
  ) =>
    request<ChatResponse>(`/api/sessions/${encodeURIComponent(sessionId)}/chat/action`, {
      method: 'POST',
      body: JSON.stringify({ action, ...payload }),
    }),

  listSessions: () => request<SessionListResponse>('/api/sessions'),

  getSession: (id: string) => request<SessionResponse>(`/api/sessions/${encodeURIComponent(id)}`),

  deleteSession: (id: string) =>
    request<DeleteResponse>(`/api/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  clearSessions: () => request<DeleteResponse>('/api/sessions', { method: 'DELETE' }),

  addHint: (id: string, level: number) =>
    request<HintResponse>(`/api/sessions/${encodeURIComponent(id)}/hints`, {
      method: 'POST',
      body: JSON.stringify({ level, requestedByStudent: true }),
    }),

  askAgent: (id: string, question: string) =>
    request<AskResponse>(`/api/sessions/${encodeURIComponent(id)}/ask`, {
      method: 'POST',
      body: JSON.stringify({ question }),
    }),

  addRevision: (id: string, content: string) =>
    request<RevisionResponse>(`/api/sessions/${encodeURIComponent(id)}/revisions`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  // 智能体：先看决策（无副作用），再执行一跳（可能自动给出提示或标记教师介入）。
  getAgent: (id: string) =>
    request<AgentDecisionResponse>(`/api/sessions/${encodeURIComponent(id)}/agent`),

  agentStep: (id: string) =>
    request<AgentStepResponse>(`/api/sessions/${encodeURIComponent(id)}/agent/step`, {
      method: 'POST',
      body: '{}',
    }),

  agentRuns: (id: string, limit = 10) =>
    request<AgentRunsResponse>(
      `/api/sessions/${encodeURIComponent(id)}/agent/runs?limit=${encodeURIComponent(String(limit))}`,
    ),

  transferQuestion: (id: string) =>
    request<TransferQuestionResponse>(`/api/sessions/${encodeURIComponent(id)}/transfer/question`, {
      method: 'POST',
      body: '{}',
    }),

  transferAnswer: (id: string, answer: string) =>
    request<TransferResponse>(`/api/sessions/${encodeURIComponent(id)}/transfer/answer`, {
      method: 'POST',
      body: JSON.stringify({ answer }),
    }),

  transferReference: (id: string) =>
    request<TransferResponse>(`/api/sessions/${encodeURIComponent(id)}/transfer/reference`, {
      method: 'POST',
      body: '{}',
    }),

  transferComplete: (id: string) =>
    request<TransferCompleteResponse>(`/api/sessions/${encodeURIComponent(id)}/transfer/complete`, {
      method: 'POST',
      body: '{}',
    }),

  getSummary: (id: string) => request<SummaryResponse>(`/api/sessions/${encodeURIComponent(id)}/summary`),

  getTeacherOverview: () => request<TeacherOverviewResponse>('/api/teacher/overview'),

  // 教师复核：只保存人工结论与备注，不改动机器诊断。
  saveTeacherReview: (id: string, verdict: string, note: string) =>
    request<TeacherReviewResponse>(`/api/teacher/records/${encodeURIComponent(id)}/review`, {
      method: 'POST',
      body: JSON.stringify({ verdict, note }),
    }),

  clearTeacherReview: (id: string) =>
    request<{ ok: boolean; recordId: string }>(`/api/teacher/records/${encodeURIComponent(id)}/review`, {
      method: 'DELETE',
    }),
}

/** 导出下载地址（浏览器直接触发下载）。 */
export function exportUrl(id: string, format: 'md' | 'txt'): string {
  return `/api/sessions/${encodeURIComponent(id)}/export?format=${format}&download=1`
}
