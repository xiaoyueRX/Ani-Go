<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Trash2, X } from 'lucide-vue-next'

defineProps<{
  open: boolean
  title: string
  deleteFiles: boolean
  deleting: boolean
}>()

const emit = defineEmits<{
  (e: 'update:deleteFiles', value: boolean): void
  (e: 'close'): void
  (e: 'confirm'): void
}>()

const { t } = useI18n()
</script>

<template>
  <dialog :class="['modal', { 'modal-open': open }]" @cancel.prevent="!deleting && emit('close')">
    <div class="modal-box max-w-md max-h-[90vh] overflow-y-auto space-y-4">
      <div class="flex items-center justify-between border-b border-[var(--v2-border)] pb-3">
        <h3 class="text-base font-bold text-[var(--v2-ink)]">{{ t('detail.deleteModal.title') }}</h3>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2" :aria-label="t('common.close')" :disabled="deleting" @click="emit('close')">
          <X :size="15" />
        </button>
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
        {{ t('detail.deleteModal.desc', { title }) }}
      </p>
      <label class="flex items-center gap-2.5 p-3 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] cursor-pointer text-xs text-[var(--v2-ink)]">
        <input
          :checked="deleteFiles"
          type="checkbox"
          class="checkbox checkbox-sm checkbox-error"
          :disabled="deleting"
          @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked)"
        />
        <span>{{ t('detail.deleteModal.deleteFilesLabel') }}</span>
      </label>
      <div class="flex justify-end gap-2 pt-1">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="deleting" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button type="button" class="v2-btn v2-btn-sm bg-red-500 text-white border-red-500 hover:bg-red-600" :disabled="deleting" @click="emit('confirm')">
          <Trash2 :size="14" />
          <span>{{ deleting ? t('detail.deleteModal.deleting') : t('detail.deleteModal.confirm') }}</span>
        </button>
      </div>
    </div>
    <div class="modal-backdrop" @click="!deleting && emit('close')"></div>
  </dialog>
</template>
