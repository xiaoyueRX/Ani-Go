<script setup lang="ts">
defineProps<{
  open: boolean
  count: number
  deleteFiles: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'confirm'): void
  (e: 'update:deleteFiles', val: boolean): void
}>()
</script>

<template>
  <!-- 批量删除确认 Modal -->
  <dialog v-if="open" role="dialog" aria-modal="true" class="modal modal-open" @click.self="emit('close')" @cancel.prevent="emit('close')">
    <div class="modal-box max-h-[90vh] overflow-y-auto">
      <h3 class="text-base font-bold mb-2 min-w-0 truncate">{{ $t('subs.modal.batchDeleteTitle', { count }) }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)] mb-4">{{ $t('subs.modal.deleteDesc') }}</p>
      <label class="flex items-center gap-2.5 p-3 v2-panel-muted cursor-pointer mb-5">
        <input
          type="checkbox"
          :checked="deleteFiles"
          class="checkbox checkbox-primary checkbox-sm"
          @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked)"
        />
        <span class="text-xs font-semibold">{{ $t('subs.modal.deleteFiles') }}</span>
      </label>
      <div class="flex flex-wrap gap-2 justify-end">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('close')">{{ $t('common.cancel') }}</button>
        <button type="button" class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white" @click="emit('confirm')">{{ $t('subs.modal.confirmDelete') }}</button>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('close')"></div>
  </dialog>
</template>
