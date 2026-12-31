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
  <dialog
    v-if="open"
    open
    class="fixed inset-0 z-[100] m-0 h-full w-full max-h-none max-w-none flex items-center justify-center p-4 bg-black/60 backdrop-blur-xs border-0"
    @click.self="!deleting && emit('close')"
    @cancel.prevent="!deleting && emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      class="v2-panel w-full max-w-md max-h-[90dvh] overflow-y-auto overscroll-contain p-5 sm:p-6 space-y-4 shadow-2xl border border-[var(--v2-border-strong)]"
    >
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
          class="w-4 h-4 rounded border border-red-500/40 accent-red-500 cursor-pointer"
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
  </dialog>
</template>
