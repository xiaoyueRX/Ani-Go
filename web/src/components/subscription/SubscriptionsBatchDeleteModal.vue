<script setup lang="ts">
import { ref } from 'vue'
import { useFocusTrap } from '../../composables/useFocusTrap'

const props = defineProps<{
  open: boolean
  count: number
  deleteFiles: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'confirm'): void
  (e: 'update:deleteFiles', val: boolean): void
}>()

const dialogRef = ref<HTMLElement | null>(null)
useFocusTrap(dialogRef, {
  active: () => props.open,
  onEscape: () => emit('close'),
})
</script>

<template>
  <!-- 批量删除确认 Modal -->
  <div
    v-if="open"
    class="fixed inset-0 z-[100] flex items-center justify-center p-4 bg-black/60 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <div
      ref="dialogRef"
      role="dialog"
      aria-modal="true"
      aria-labelledby="subs-batch-delete-title"
      tabindex="-1"
      class="v2-panel w-full max-w-md max-h-[90dvh] overflow-y-auto overscroll-contain p-5 sm:p-6 shadow-2xl border border-[var(--v2-border-strong)] focus:outline-none"
    >
      <h3 id="subs-batch-delete-title" class="text-base font-bold mb-2 min-w-0 truncate">{{ $t('subs.modal.batchDeleteTitle', { count }) }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)] mb-4">{{ $t('subs.modal.deleteDesc') }}</p>
      <label for="subs-batch-delete-files-checkbox" class="flex items-center gap-2.5 p-3 v2-panel-muted cursor-pointer mb-5">
        <input
          id="subs-batch-delete-files-checkbox"
          type="checkbox"
          :checked="deleteFiles"
          class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer"
          @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked)"
        />
        <span class="text-xs font-semibold">{{ $t('subs.modal.deleteFiles') }}</span>
      </label>
      <div class="flex flex-wrap gap-2 justify-end">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('close')">{{ $t('common.cancel') }}</button>
        <button type="button" class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white" @click="emit('confirm')">{{ $t('subs.modal.confirmDelete') }}</button>
      </div>
    </div>
  </div>
</template>
