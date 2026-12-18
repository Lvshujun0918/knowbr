/** 构建时注入的当前提交（短哈希展示，完整哈希放在悬浮提示中）。 */
export function normalizeCommit(raw: string | null | undefined): string {
  const value = (raw ?? '').trim().toLowerCase()
  return /^[0-9a-f]{7,40}$/.test(value) ? value : ''
}

export function shortCommit(commit: string): string {
  return commit.slice(0, 7)
}

declare const __APP_COMMIT__: string

export const appCommit = normalizeCommit(__APP_COMMIT__)

export const appVersionLabel = appCommit ? `版本 ${shortCommit(appCommit)}` : '版本 dev'

export const appVersionTitle = appCommit ? `提交 ${appCommit}` : '当前构建未注入提交版本'
