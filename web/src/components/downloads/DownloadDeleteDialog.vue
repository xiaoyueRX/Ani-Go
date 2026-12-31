<script setup lang="ts">
import { ref, watch } from 'vue'
import { X } from 'lucide-vue-next'

const props = defineProps<{
  open: boolean
  taskName: string
  deleteFiles: boolean
  deleting: boolean
  error: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'confirm'): void
  (e: 'update:deleteFiles', val: boolean): void
}>()

const deleteDialog = ref<HTMLDialogElement | null>(null)

watch(() => props.open, open => {
  if (open) deleteDialog.value?.showModal()
  else deleteDialog.value?.close()
})
</script>

<template>
  <dialog
    ref="deleteDialog"
    role="dialog"
    aria-modal="true"
    aria-labelledby="download-delete-title"
    class="fixed inset-0 m-auto w-[min(92vw,28rem)] max-h-[90dvh] rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] p-0 text-[var(--v2-ink)] shadow-2xl backdrop:bg-black/60 backdrop:backdrop-blur-xs"
    @cancel="deleting && $event.preventDefault()"
    @click.self="!deleting && emit('close')"
    @close="emit('close')"
  >
    <div class="p-5 max-h-[90dvh] overflow-y-auto">
      <div class="flex items-center justify-between mb-3">
        <h3 id="download-delete-title" class="text-base font-bold text-[var(--v2-ink)]">{{ $t('downloads.action.deleteTitle') }}</h3>
        <button type="button" class="p-1 rounded hover:bg-[var(--v2-surface-2)]" :aria-label="$t('common.close')" :disabled="deleting" @click="emit('close')"><X :size="14" /></button>
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)] mb-4 leading-relaxed">{{ $t('downloads.action.deleteDesc', { name: taskName }) }}</p>
      <label class="flex items-center gap-2.5 p-3 v2-panel-muted cursor-pointer mb-4">
        <input
          type="checkbox"
          :disabled="deleting"
          :checked="deleteFiles"
          class="h-4 w-4 rounded border border-[var(--v2-border-strong)] accent-red-500 cursor-pointer"
          @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked)"
        />
        <span class="text-xs font-semibold">{{ $t('downloads.action.deleteFiles') }}</span>
      </label>
      <p v-if="error" role="alert" class="text-xs text-red-400 mb-3">{{ error }}</p>
      <div class="flex items-center justify-end gap-2">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('close')" :disabled="deleting">{{ $t('downloads.action.cancel') }}</button>
        <button type="button" class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white" @click="emit('confirm')" :disabled="deleting">
          <span v-if="deleting" class="inline-block h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
          <span v-else>{{ $t('downloads.action.confirmDelete') }}</span>
        </button>
      </div>
    </div>
  </dialog>
</template>
