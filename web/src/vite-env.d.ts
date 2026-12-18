/// <reference types="vite/client" />

declare const __APP_COMMIT__: string

declare module '*.vue' {
  import type { Component } from 'vue'
  const component: Component
  export default component
}
