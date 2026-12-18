import type {
  AnswerProcessPayload,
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

export interface SseProgress {
  stage?: string
  message?: string
  elapsedMs?: number
}

export type ProgressHandler = (progress: SseProgress) => void

export interface SseDelta {
  capability?: string
  field?: string
  text?: string
  elapsedMs?: number
}

export type DeltaHandler = (delta: SseDelta) => void

function networkError(): ApiError {
  return new ApiError(
    'NETWORK_ERROR',
    '无法连接服务端。请确认后端已启动（默认 http://127.0.0.1:8080），你已填写的内容不会丢失。',
    0,
  )
}

function errorFromBody(res: Response, data: unknown): ApiError | null {
  const body = isRecord(data) ? data : {}
  if (res.ok && body.ok !== false) return null
  const err = (body.error ?? {}) as Partial<ApiErrorBody>
  const status = typeof body.status === 'number' ? body.status : res.status
  return new ApiError(
    typeof err.code === 'string' ? err.code : `HTTP_${status}`,
    typeof err.message === 'string' && err.message !== '' ? err.message : '请求失败，请稍后重试。',
    status,
    typeof err.field === 'string' ? err.field : undefined,
    typeof err.detail === 'string' ? err.detail : undefined,
  )
}

async function requestRaw<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, init)
  } catch {
    throw networkError()
  }

  let data: unknown
  try {
    data = await res.json()
  } catch {
    throw new ApiError('BAD_RESPONSE', `服务端返回了无法解析的内容（HTTP ${res.status}）。`, res.status)
  }

  const err = errorFromBody(res, data)
  if (err) throw err
  return data as T
}

/** 读取 SSE 流：解析 progress/result/error 事件，返回 result 数据；非 SSE 响应自动回退 JSON。 */
async function requestStream<T>(
  path: string,
  init: RequestInit = {},
  onProgress?: ProgressHandler,
  onDelta?: DeltaHandler,
): Promise<T> {
  const headers = new Headers(init.headers ?? {})
  headers.set('Accept', 'text/event-stream')
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  let res: Response
  try {
    res = await fetch(path, { ...init, headers })
  } catch {
    throw networkError()
  }

  const contentType = (res.headers.get('content-type') ?? '').toLowerCase()
  if (!contentType.includes('text/event-stream')) {
    let data: unknown
    try {
      data = await res.json()
    } catch {
      throw new ApiError('BAD_RESPONSE', `服务端返回了无法解析的内容（HTTP ${res.status}）。`, res.status)
    }
    const err = errorFromBody(res, data)
    if (err) throw err
    return data as T
  }
  if (!res.body) {
    throw new ApiError('BAD_RESPONSE', '服务端返回了空的流式响应。', res.status)
  }

  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let result: T | undefined
  let errorData: unknown = undefined

  const handleBlock = (block: string): void => {
    let event = 'message'
    const dataLines: string[] = []
    for (const rawLine of block.split('\n')) {
      const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine
      if (line === '' || line.startsWith(':')) continue
      if (line.startsWith('event:')) event = line.slice(6).trim()
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).trimStart())
    }
    if (dataLines.length === 0) return
    let data: unknown
    try {
      data = JSON.parse(dataLines.join('\n'))
    } catch {
      return
    }
    if (event === 'progress') {
      if (isRecord(data)) {
        onProgress?.({
          stage: typeof data.stage === 'string' ? data.stage : undefined,
          message: typeof data.message === 'string' ? data.message : undefined,
          elapsedMs: typeof data.elapsedMs === 'number' ? data.elapsedMs : undefined,
        })
      }
    } else if (event === 'delta') {
      if (isRecord(data)) {
        onDelta?.({
          capability: typeof data.capability === 'string' ? data.capability : undefined,
          field: typeof data.field === 'string' ? data.field : undefined,
          text: typeof data.text === 'string' ? data.text : undefined,
          elapsedMs: typeof data.elapsedMs === 'number' ? data.elapsedMs : undefined,
        })
      }
    } else if (event === 'result') {
      result = data as T
    } else if (event === 'error') {
      errorData = data
    }
  }

  try {
    while (result === undefined && errorData === undefined) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      buffer = buffer.replace(/\r\n/g, '\n')
      let sep = buffer.indexOf('\n\n')
      while (sep >= 0) {
        const block = buffer.slice(0, sep)
        buffer = buffer.slice(sep + 2)
        handleBlock(block)
        if (result !== undefined || errorData !== undefined) break
        sep = buffer.indexOf('\n\n')
      }
    }
  } catch {
    throw new ApiError('BAD_RESPONSE', '与服务端的流式连接中断，请稍后重试。', res.status)
  } finally {
    void reader.cancel().catch(() => {})
  }

  if (errorData !== undefined) {
    const body = isRecord(errorData) ? errorData : {}
    const err = (body.error ?? {}) as Partial<ApiErrorBody>
    const status = typeof body.status === 'number' ? body.status : res.status
    throw new ApiError(
      typeof err.code === 'string' ? err.code : `HTTP_${status}`,
      typeof err.message === 'string' && err.message !== '' ? err.message : '请求失败，请稍后重试。',
      status,
      typeof err.field === 'string' ? err.field : undefined,
      typeof err.detail === 'string' ? err.detail : undefined,
    )
  }
  if (result === undefined) {
    throw new ApiError('BAD_RESPONSE', '服务端流式响应提前结束，请稍后重试。', res.status)
  }
  return result
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  return requestRaw<T>(path, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...(init?.headers ?? {}) },
  })
}

export const api = {
  getMeta: () => request<MetaResponse>('/api/meta'),

  createDemoMaterial: (demo: DemoReport = 'classification', onProgress?: ProgressHandler) =>
    requestStream<MaterialResponse>(`/api/demo/materials${demoQuery(demo)}`, { method: 'POST', body: '{}' }, onProgress),

  // 上传报告材料（MinerU 外部解析）与两页对话流程
  createMaterialFile: (file: File, title = '', onProgress?: ProgressHandler) => {
    const form = new FormData()
    form.append('file', file)
    if (title.trim() !== '') form.append('title', title.trim())
    return requestStream<MaterialResponse>('/api/materials', { method: 'POST', body: form }, onProgress)
  },

  getMaterial: (id: string) => request<MaterialResponse>(`/api/materials/${encodeURIComponent(id)}`),

  createSessionFromMaterial: (materialId: string) =>
    request<SessionResponse>(`/api/materials/${encodeURIComponent(materialId)}/sessions`, {
      method: 'POST',
      body: '{}',
    }),

  getChat: (sessionId: string) =>
    request<ChatResponse>(`/api/sessions/${encodeURIComponent(sessionId)}/chat`),

  postChat: (
    sessionId: string,
    message: string,
    onProgress?: ProgressHandler,
    onDelta?: DeltaHandler,
    process?: AnswerProcessPayload,
  ) =>
    requestStream<ChatResponse>(
      `/api/sessions/${encodeURIComponent(sessionId)}/chat`,
      { method: 'POST', body: JSON.stringify(process ? { message, process } : { message }) },
      onProgress,
      onDelta,
    ),

  postChatAction: (
    sessionId: string,
    action: 'hint' | 'revision' | 'transfer' | 'transfer_answer' | 'complete',
    payload: { content?: string; answer?: string; rationale?: string; process?: AnswerProcessPayload } = {},
    onProgress?: ProgressHandler,
    onDelta?: DeltaHandler,
  ) =>
    requestStream<ChatResponse>(
      `/api/sessions/${encodeURIComponent(sessionId)}/chat/action`,
      { method: 'POST', body: JSON.stringify({ action, ...payload }) },
      onProgress,
      onDelta,
    ),

  exportSummary: (sessionId: string, format: 'md' | 'txt', onProgress?: ProgressHandler) =>
    requestStream<ExportSummaryResponse>(
      `/api/sessions/${encodeURIComponent(sessionId)}/export?format=${format}&download=1`,
      { method: 'GET' },
      onProgress,
    ),

  listSessions: () => request<SessionListResponse>('/api/sessions'),

  deleteSession: (id: string) =>
    request<DeleteResponse>(`/api/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  clearSessions: () => request<DeleteResponse>('/api/sessions', { method: 'DELETE' }),

  getTeacherOverview: () => request<TeacherOverviewResponse>('/api/teacher/overview'),

  // 教师复核：只保存人工结论、备注与口头复核记录，不改动机器诊断。
  saveTeacherReview: (id: string, verdict: string, note: string, oralChecked = false, oralNote = '') =>
    request<TeacherReviewResponse>(`/api/teacher/records/${encodeURIComponent(id)}/review`, {
      method: 'POST',
      body: JSON.stringify({ verdict, note, oralChecked, oralNote }),
    }),

  clearTeacherReview: (id: string) =>
    request<{ ok: boolean; recordId: string }>(`/api/teacher/records/${encodeURIComponent(id)}/review`, {
      method: 'DELETE',
    }),
}

export type DemoReport = 'classification' | 'rnn'

function demoQuery(demo: DemoReport): string {
  return `?case=${demo}`
}

export const demoReportUrl = (demo: DemoReport) => `/api/demo/report.pdf${demoQuery(demo)}`

/** 教师端离线评测与标注导出地址（CSV）。 */
export const evalExportUrl = () => '/api/teacher/eval-export'

export interface ExportSummaryResponse {
  ok: boolean
  contentType?: string
  contentDisposition?: string
  content: string
}

/** 导出下载地址（非流式兼容入口，前端按钮改走 SSE 后由 downloadSummary 触发下载）。 */
export function exportUrl(id: string, format: 'md' | 'txt'): string {
  return `/api/sessions/${encodeURIComponent(id)}/export?format=${format}&download=1`
}

function filenameFromDisposition(disposition: string | undefined): string {
  if (!disposition) return ''
  const star = /filename\*=UTF-8''([^;]+)/i.exec(disposition)
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1])
    } catch {
      return star[1]
    }
  }
  const plain = /filename="?([^";]+)"?/i.exec(disposition)
  return plain?.[1] ?? ''
}

/** 通过 SSE 等待后端生成摘要，再用 Blob 触发浏览器下载（避免大模型耗时被网关截断）。 */
export async function downloadSummary(
  id: string,
  format: 'md' | 'txt',
  fallbackName = '学习反馈',
  onProgress?: ProgressHandler,
): Promise<void> {
  const res = await api.exportSummary(id, format, onProgress)
  const blob = new Blob([res.content ?? ''], {
    type: res.contentType || (format === 'txt' ? 'text/plain;charset=utf-8' : 'text/markdown;charset=utf-8'),
  })
  const url = URL.createObjectURL(blob)
  const filename = filenameFromDisposition(res.contentDisposition) || `${fallbackName}.${format === 'txt' ? 'txt' : 'md'}`
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
