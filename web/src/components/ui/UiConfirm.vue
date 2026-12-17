<script setup lang="ts">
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
  <UModal
    :open="props.open"
    :title="props.title"
    :description="props.description"
    :dismissible="!props.busy"
    @update:open="(value: boolean) => emit('update:open', value)"
  >
    <template #footer>
      <div class="modal-actions">
        <UButton color="neutral" variant="outline" :disabled="props.busy" @click="emit('update:open', false)">
          {{ props.cancelText }}
        </UButton>
        <UButton
          :color="props.tone === 'danger' ? 'error' : 'primary'"
          :loading="props.busy"
          @click="emit('confirm')"
        >
          {{ props.confirmText }}
        </UButton>
      </div>
    </template>
  </UModal>
</template>
