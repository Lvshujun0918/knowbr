<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    kind?: 'info' | 'success' | 'warning' | 'danger'
    title?: string
    live?: boolean
  }>(),
  { kind: 'info', title: '', live: false },
)

const colors = {
  info: 'info',
  success: 'success',
  warning: 'warning',
  danger: 'error',
} as const

const icons = {
  info: 'i-lucide-info',
  success: 'i-lucide-circle-check',
  warning: 'i-lucide-triangle-exclamation-point',
  danger: 'i-lucide-circle-exclamation-point',
} as const
</script>

<template>
  <UAlert
    :color="colors[props.kind]"
    variant="subtle"
    :icon="icons[props.kind]"
    :title="props.title || undefined"
    :class="`alert-box alert-box--${props.kind}`"
    :role="props.kind === 'danger' ? 'alert' : undefined"
    :aria-live="props.live ? 'polite' : undefined"
  >
    <template #description>
      <div class="alert-box__body">
        <slot />
      </div>
    </template>
  </UAlert>
</template>
