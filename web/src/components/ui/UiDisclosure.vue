<script setup lang="ts">
import { ref } from 'vue'

const props = withDefaults(defineProps<{ title: string; defaultOpen?: boolean }>(), { defaultOpen: false })

const open = ref(props.defaultOpen)
</script>

<template>
  <UCollapsible v-model:open="open" class="disclosure">
    <button type="button" class="disclosure__trigger">
      <span>{{ props.title }}</span>
      <span class="disclosure__icon" :class="{ 'is-open': open }" aria-hidden="true">
        <svg viewBox="0 0 12 12" fill="none">
          <path d="M2.5 4.5 6 8l3.5-3.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
        </svg>
      </span>
    </button>
    <template #content>
      <div class="disclosure__content">
        <slot />
      </div>
    </template>
  </UCollapsible>
</template>
