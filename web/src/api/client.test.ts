import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './client'

function sseResponse(blocks: string[], chunkSize = 7): Response {
  const encoder = new TextEncoder()
  const raw = encoder.encode(blocks.join(''))
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      for (let i = 0; i < raw.length; i += chunkSize) {
        controller.enqueue(raw.slice(i, i + chunkSize))
      }
      controller.close()
    },
  })
  return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
}

describe('requestStream SSE 解析', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('跨分块解析 progress 与 result 事件', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      sseResponse([
        'event: progress\ndata: {"stage":"started","message":"开始处理…","elapsedMs":0}\n\n',
        'event: progress\ndata: {"stage":"heartbeat","elapsedMs":5000}\n\n',
        'event: result\ndata: {"ok":true,"messages":[],"session":{"id":"s1"}}\n\n',
      ]),
    )
    vi.stubGlobal('fetch', fetchMock)
    const progress: Array<{ message?: string; stage?: string }> = []
    const res = await api.postChat('s1', '你好', (p) => progress.push(p))
    expect(res.session.id).toBe('s1')
    expect(progress[0]?.message).toBe('开始处理…')
    expect(progress[1]?.stage).toBe('heartbeat')
    const init = fetchMock.mock.calls[0]?.[1] as RequestInit
    expect((init.headers as Headers).get('Accept')).toBe('text/event-stream')
  })

  it('解析 delta 事件并拼成流式回复预览与结构化字段', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        sseResponse([
          'event: progress\ndata: {"stage":"answer","message":"正在组织回答…"}\n\n',
          'event: delta\ndata: {"capability":"ask.answer","text":"早晨"}\n\n',
          'event: delta\ndata: {"capability":"ask.answer","text":"湿度更高"}\n\n',
          'event: delta\ndata: {"capability":"diagnosis.analyze","field":"mainIssue","text":"模型只预测多数类"}\n\n',
          'event: delta\ndata: {"capability":"diagnosis.analyze","field":"claims[0].judgment","text":"判断"}\n\n',
          'event: result\ndata: {"ok":true,"messages":[],"session":{"id":"s1"}}\n\n',
        ], 5),
      ),
    )
    const deltas: Array<{ capability?: string; field?: string; text?: string }> = []
    const res = await api.postChat('s1', '你好', undefined, (d) => deltas.push(d))
    expect(res.session.id).toBe('s1')
    expect(deltas.map((d) => `${d.capability}:${d.field ?? ''}:${d.text}`).join('|')).toBe(
      'ask.answer::早晨|ask.answer::湿度更高|diagnosis.analyze:mainIssue:模型只预测多数类|diagnosis.analyze:claims[0].judgment:判断',
    )
  })

  it('error 事件转换为 ApiError 并保留原状态码', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        sseResponse([
          'event: progress\ndata: {"stage":"started","message":"处理中…"}\n\n',
          'event: error\ndata: {"ok":false,"status":400,"error":{"code":"BAD_JSON","message":"消息格式不正确"}}\n\n',
        ]),
      ),
    )
    await expect(api.postChat('s1', '你好')).rejects.toMatchObject({
      name: 'ApiError',
      code: 'BAD_JSON',
      message: '消息格式不正确',
      status: 400,
    })
  })

  it('服务端未返回 SSE 时回退 JSON', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ ok: true, messages: [], session: { id: 'json-id' } }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    const res = await api.postChat('s1', '你好')
    expect(res.session.id).toBe('json-id')
  })

  it('流提前结束抛出 BAD_RESPONSE', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(sseResponse(['event: progress\ndata: {"stage":"started"}\n\n'])))
    await expect(api.postChat('s1', '你好')).rejects.toBeInstanceOf(ApiError)
  })

  it('提交作答过程元数据时随请求体发送 process', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      sseResponse(['event: result\ndata: {"ok":true,"messages":[],"session":{"id":"s1"}}\n\n']),
    )
    vi.stubGlobal('fetch', fetchMock)
    const process = { elapsedMs: 4200, inputEvents: 3, pasteCount: 1, pastedChars: 18 }
    await api.postChat('s1', '你好', undefined, undefined, process)
    const init = fetchMock.mock.calls[0]?.[1] as RequestInit
    expect(JSON.parse(String(init.body))).toMatchObject({ message: '你好', process })
  })
})
