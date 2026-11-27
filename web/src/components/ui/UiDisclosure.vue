<script setup lang="ts">
import { CollapsibleContent, CollapsibleRoot, CollapsibleTrigger } from 'reka-ui'
import { ref } from 'vue'

const props = withDefaults(defineProps<{ title: string; defaultOpen?: boolean }>(), { defaultOpen: false })

const open = ref(props.defaultOpen)
</script>

<template>
  <CollapsibleRoot v-model:open="open" class="border-t border-line pt-3">
    <CollapsibleTrigger
      class="group flex w-full items-center justify-between gap-3 text-left text-[13px] font-medium text-primary hover:underline hover:underline-offset-4"
    >
      <span>{{ props.title }}</span>
      <svg
        class="size-3 shrink-0 transition-transform group-data-[state=open]:rotate-180"
        viewBox="0 0 12 12"
        fill="none"
        aria-hidden="true"
      >
        <path d="M2.5 4.5 6 8l3.5-3.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
      </svg>
    </CollapsibleTrigger>
    <CollapsibleContent class="space-y-2 pt-2 text-[13px] leading-relaxed text-ink-2">
      <slot />
    </CollapsibleContent>
  </CollapsibleRoot>
</template>
