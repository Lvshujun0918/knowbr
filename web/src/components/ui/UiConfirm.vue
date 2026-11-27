<script setup lang="ts">
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    description?: string
    confirmText?: string
    cancelText?: string
    tone?: 'default' | 'danger'
    busy?: boolean
  }>(),
  { description: '', confirmText: '确定', cancelText: '取消', tone: 'default', busy: false },
)

const emit = defineEmits<{
  'update:open': [value: boolean]
  confirm: []
}>()
</script>

<template>
  <DialogRoot :open="props.open" @update:open="(v: boolean) => emit('update:open', v)">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-40 bg-ink/35 backdrop-blur-[2px]" />
      <DialogContent
        class="fixed top-1/2 left-1/2 z-50 w-[min(440px,calc(100vw-32px))] -translate-x-1/2 -translate-y-1/2 rounded-sm border border-line bg-surface p-6 shadow-[0_16px_48px_rgba(18,24,22,0.18)] focus:outline-none"
      >
        <DialogTitle class="font-serif text-[20px] leading-snug text-ink">{{ props.title }}</DialogTitle>
        <DialogDescription v-if="props.description" class="mt-2 text-[13px] leading-relaxed text-ink-3">
          {{ props.description }}
        </DialogDescription>
        <div class="mt-6 flex justify-end gap-3">
          <button type="button" class="btn btn--secondary" :disabled="props.busy" @click="emit('update:open', false)">
            {{ props.cancelText }}
          </button>
          <button
            type="button"
            :class="props.tone === 'danger' ? 'btn btn--danger' : 'btn btn--primary'"
            :disabled="props.busy"
            @click="emit('confirm')"
          >
            {{ props.busy ? '正在处理…' : props.confirmText }}
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
