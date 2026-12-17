<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    kind?: 'info' | 'success' | 'warning' | 'danger'
    title?: string
    live?: boolean
  }>(),
  { kind: 'info', title: '', live: false },
)

const icons = {
  info: 'i-lucide-info',
  success: 'i-lucide-circle-check',
  warning: 'i-lucide-triangle-exclamation-point',
  danger: 'i-lucide-circle-exclamation-point',
} as const
</script>

<template>
  <div
    class="callout"
    :class="`callout--${props.kind}`"
    :role="props.kind === 'danger' ? 'alert' : undefined"
    :aria-live="props.live ? 'polite' : undefined"
  >
    <UIcon :name="icons[props.kind]" class="callout__icon" aria-hidden="true" />
    <div class="callout__content">
      <strong v-if="props.title" class="callout__title">{{ props.title }}</strong>
      <slot />
    </div>
  </div>
</template>
