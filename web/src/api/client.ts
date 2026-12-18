import type {
  ApiErrorBody,
  ChatResponse,
  DeleteResponse,
  MaterialResponse,
  MetaResponse,
  SessionListResponse,
  SessionResponse,
  TeacherOverviewResponse,
  TeacherReviewResponse,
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

  createDemoMaterial: (demo: DemoReport = 'rnn') =>
    request<MaterialResponse>(`/api/demo/materials${demoQuery(demo)}`, { method: 'POST', body: '{}' }),

  // 上传报告材料（MinerU 外部解析）与两页对话流程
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

  deleteSession: (id: string) =>
    request<DeleteResponse>(`/api/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  clearSessions: () => request<DeleteResponse>('/api/sessions', { method: 'DELETE' }),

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

export type DemoReport = 'rnn' | 'classification'

function demoQuery(demo: DemoReport): string {
  return demo === 'classification' ? '?case=classification' : ''
}

export const demoReportUrl = (demo: DemoReport) => `/api/demo/report.pdf${demoQuery(demo)}`

/** 导出下载地址（浏览器直接触发下载）。 */
export function exportUrl(id: string, format: 'md' | 'txt'): string {
  return `/api/sessions/${encodeURIComponent(id)}/export?format=${format}&download=1`
}
