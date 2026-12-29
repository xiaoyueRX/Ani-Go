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
  <dialog ref="deleteDialog" class="modal" aria-labelledby="download-delete-title" @cancel="deleting && $event.preventDefault()" @close="emit('close')">
    <div class="modal-box max-w-md max-h-[90vh] overflow-y-auto">
      <div class="flex items-center justify-between mb-3">
        <h3 id="download-delete-title" class="text-base font-bold">{{ $t('downloads.action.deleteTitle') }}</h3>
        <button type="button" class="p-1 rounded hover:bg-[var(--v2-surface-2)]" :aria-label="$t('common.close')" :disabled="deleting" @click="emit('close')"><X :size="14" /></button>
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)] mb-4 leading-relaxed">{{ $t('downloads.action.deleteDesc', { name: taskName }) }}</p>
      <label class="flex items-center gap-2.5 p-3 v2-panel-muted cursor-pointer mb-4">
        <input
          type="checkbox"
          :disabled="deleting"
          :checked="deleteFiles"
          class="checkbox checkbox-error checkbox-sm"
          @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked)"
        />
        <span class="text-xs font-semibold">{{ $t('downloads.action.deleteFiles') }}</span>
      </label>
      <p v-if="error" role="alert" class="text-xs text-red-400 mb-3">{{ error }}</p>
      <div class="flex items-center justify-end gap-2">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('close')" :disabled="deleting">{{ $t('downloads.action.cancel') }}</button>
        <button type="button" class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white" @click="emit('confirm')" :disabled="deleting">
          <span v-if="deleting" class="loading loading-spinner loading-xs"></span>
          <span v-else>{{ $t('downloads.action.confirmDelete') }}</span>
        </button>
      </div>
    </div>
    <div class="modal-backdrop" @click="!deleting && emit('close')"></div>
  </dialog>
</template>
