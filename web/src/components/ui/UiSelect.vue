<script setup lang="ts">
import {
  SelectContent,
  SelectItem,
  SelectItemIndicator,
  SelectItemText,
  SelectPortal,
  SelectRoot,
  SelectTrigger,
  SelectValue,
  SelectViewport,
} from 'reka-ui'
import { cn } from '../../lib/cn'

const props = defineProps<{
  modelValue: string
  options: { value: string; label: string }[]
  id?: string
  placeholder?: string
  ariaLabel?: string
  disabled?: boolean
}>()

const emit = defineEmits<{ 'update:modelValue': [value: string] }>()

defineOptions({ inheritAttrs: false })

function onChange(value: unknown): void {
  if (value != null) emit('update:modelValue', String(value))
}
</script>

<template>
  <SelectRoot :model-value="props.modelValue" :disabled="props.disabled" @update:model-value="onChange">
    <SelectTrigger
      :id="props.id"
      :aria-label="props.ariaLabel"
      :class="
        cn(
          'flex w-full items-center justify-between gap-2 rounded-sm border border-line-strong bg-surface px-3 py-2 text-left text-[15px] leading-6 text-ink',
          'hover:border-ink-3 focus:border-primary focus:outline-none focus-visible:ring-[3px] focus-visible:ring-primary/15',
          'disabled:cursor-not-allowed disabled:opacity-50',
        )
      "
    >
      <SelectValue :placeholder="props.placeholder ?? '请选择'" />
      <svg
        class="size-3.5 shrink-0 text-ink-3 transition-transform"
        viewBox="0 0 12 12"
        fill="none"
        aria-hidden="true"
      >
        <path d="M2.5 4.5 6 8l3.5-3.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
      </svg>
    </SelectTrigger>
    <SelectPortal>
      <SelectContent
        position="popper"
        :side-offset="4"
        class="z-50 min-w-[var(--reka-select-trigger-width)] overflow-hidden rounded-sm border border-line bg-surface shadow-[0_8px_24px_rgba(18,24,22,0.12)]"
      >
        <SelectViewport class="p-1">
          <SelectItem
            v-for="option in props.options"
            :key="option.value"
            :value="option.value"
            :class="
              cn(
                'relative flex cursor-pointer select-none items-center rounded-xs py-1.5 pl-3 pr-8 text-[13px] text-ink outline-none',
                'data-[highlighted]:bg-surface-2 data-[state=checked]:text-primary',
              )
            "
          >
            <SelectItemText>{{ option.label }}</SelectItemText>
            <SelectItemIndicator class="absolute right-2 text-primary">
              <svg class="size-3" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path d="M2 6.5 4.5 9 10 3.5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
              </svg>
            </SelectItemIndicator>
          </SelectItem>
        </SelectViewport>
      </SelectContent>
    </SelectPortal>
  </SelectRoot>
</template>
