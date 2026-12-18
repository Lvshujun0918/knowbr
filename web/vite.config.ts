import { execFileSync } from 'node:child_process'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import ui from '@nuxt/ui/vite'

// 构建时把当前提交注入前端：优先读取 CI/镜像构建传入的环境变量，本地回退到 git。
function resolveAppCommit(): string {
  const injected = process.env.APP_COMMIT || process.env.GITHUB_SHA || process.env.VITE_APP_COMMIT || ''
  if (injected.trim() !== '') return injected.trim()
  try {
    return execFileSync('git', ['rev-parse', 'HEAD'], {
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim()
  } catch {
    return ''
  }
}

export default defineConfig({
  define: {
    __APP_COMMIT__: JSON.stringify(resolveAppCommit()),
  },
  plugins: [
    vue(),
    ui({
      colorMode: false,
      icon: {
        mode: 'svg',
        clientBundle: { scan: true },
      },
      experimental: {
        componentDetection: true,
      },
      ui: {
        colors: {
          primary: 'brand',
          neutral: 'slate',
        },
      },
    }),
  ],
  resolve: {
    alias: {
      '@': new URL('./src', import.meta.url).pathname,
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
    },
  },
})
