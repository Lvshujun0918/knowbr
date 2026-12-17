import { reactive } from 'vue'
import { api } from './api/client'
import type { Meta } from './types'

/** 跨页面共享的轻量状态：元信息缓存。 */
export const appState = reactive({
  meta: null as Meta | null,
  metaError: '',
})

let metaPromise: Promise<void> | null = null

/** 拉取并缓存 /api/meta；失败时记录错误，不阻断页面使用。 */
export function ensureMeta(): Promise<void> {
  if (appState.meta) return Promise.resolve()
  if (!metaPromise) {
    metaPromise = api
      .getMeta()
      .then((res) => {
        const { ok: _ok, ...meta } = res
        appState.meta = meta
        appState.metaError = ''
      })
      .catch((err: unknown) => {
        appState.metaError = err instanceof Error ? err.message : '元信息加载失败'
      })
      .finally(() => {
        metaPromise = null
      })
  }
  return metaPromise ?? Promise.resolve()
}

