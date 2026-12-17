<script setup lang="ts">
import type { MetaMode } from '../types'

defineProps<{
  mode: MetaMode
}>()
</script>

<template>
  <UBadge
    :color="mode.llmConfigured ? 'info' : 'success'"
    variant="subtle"
    size="sm"
    class="mode-badge"
    :title="mode.notice"
  >
    {{ mode.label }}
  </UBadge>
</template>
