import { ref, watch } from 'vue'

export type ThemeMode = 'light' | 'dark'

const STORAGE_KEY = 'zhixingqiao-theme'

/** 主题状态：默认浅色；若 HTML 上已有 dark 类，则说明启动脚本恢复了上次保存的深色。 */
export const theme = ref<ThemeMode>(document.documentElement.classList.contains('dark') ? 'dark' : 'light')

function syncDocument(next: ThemeMode): void {
  document.documentElement.classList.toggle('dark', next === 'dark')
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.setAttribute('content', next === 'dark' ? '#0b0f16' : '#f6f8fb')
}

function applyTheme(next: ThemeMode): void {
  theme.value = next
  syncDocument(next)
  try {
    localStorage.setItem(STORAGE_KEY, next)
  } catch {
    // 隐私模式下无法写入本地存储时，只影响下次打开时的默认值。
  }
}

export function toggleTheme(): void {
  applyTheme(theme.value === 'dark' ? 'light' : 'dark')
}

watch(theme, syncDocument, { immediate: true })
