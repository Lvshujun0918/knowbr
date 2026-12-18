import type { Directive } from 'vue'

/**
 * 滚动入场指令：元素进入视口后加上 is-revealed，由样式完成透明度与位移动画。
 * 用法：
 *   v-reveal                      普通入场
 *   v-reveal="{ delay: 80 }"      错峰延迟（毫秒）
 *   v-reveal:line                 只标记容器（不隐藏），用于流程顶线绘制
 */
export interface RevealOptions {
  delay?: number
}

type RevealValue = RevealOptions | number | undefined

interface RevealElement extends HTMLElement {
  __revealCleanup?: () => void
}

function prefersReducedMotion(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  )
}

function resolveDelay(value: RevealValue): number {
  if (typeof value === 'number') return value
  return value?.delay ?? 0
}

const callbacks = new WeakMap<Element, () => void>()
let observer: IntersectionObserver | null = null

function getObserver(): IntersectionObserver | null {
  if (typeof IntersectionObserver === 'undefined') return null
  if (observer) return observer
  observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue
        const reveal = callbacks.get(entry.target)
        if (reveal) reveal()
        callbacks.delete(entry.target)
        observer?.unobserve(entry.target)
      }
    },
    { rootMargin: '0px 0px -8% 0px', threshold: 0.12 },
  )
  return observer
}

export const vReveal: Directive<RevealElement, RevealValue> = {
  beforeMount(el, binding) {
    const delay = resolveDelay(binding.value)
    if (delay > 0) el.style.setProperty('--reveal-delay', `${delay}ms`)
    el.classList.add(binding.arg === 'line' ? 'reveal-line' : 'reveal')

    const io = prefersReducedMotion() ? null : getObserver()
    if (!io) {
      el.classList.add('is-revealed')
      return
    }

    callbacks.set(el, () => el.classList.add('is-revealed'))
    el.__revealCleanup = () => {
      callbacks.delete(el)
      io.unobserve(el)
    }
    io.observe(el)
  },
  unmounted(el) {
    el.__revealCleanup?.()
    delete el.__revealCleanup
  },
}
