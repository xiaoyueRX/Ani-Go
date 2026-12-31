<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle, Check, Download, FileCheck2,
  History, RefreshCw, Shield, Trash2, X,
} from 'lucide-vue-next'

defineProps<{
  show: boolean
  disabled: boolean
  selectedCount: number
  verifyingFiles: boolean
}>()

const emit = defineEmits<{
  (e: 'verify-selected'): void
  (e: 'bulk-recheck'): void
  (e: 'bulk-update-status', status: string): void
  (e: 'bulk-delete', deleteFiles: boolean): void
  (e: 'add-to-blacklist'): void
  (e: 'clear-selection'): void
}>()

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <Transition name="slide">
    <fieldset
      v-if="show"
      :disabled="disabled"
      class="fixed bottom-[calc(4rem+env(safe-area-inset-bottom,0px))] lg:bottom-[calc(1.5rem+env(safe-area-inset-bottom,0px))] left-3 right-3 sm:left-auto sm:right-6 z-50 v2-glass border border-[var(--v2-accent)]/40 rounded-2xl shadow-2xl p-3 sm:p-4 flex flex-col sm:flex-row gap-2 sm:gap-3 max-h-[55dvh] overflow-y-auto overscroll-contain max-w-2xl"
    >
      <span class="text-xs font-bold text-[var(--v2-accent)] self-center px-2 whitespace-nowrap shrink-0">
        {{ t('detail.bulk.selected', { count: selectedCount }) }}
      </span>
      <div class="grid grid-cols-2 sm:flex sm:flex-wrap items-center sm:justify-center gap-1.5">
        <button type="button" class="v2-btn v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center" :disabled="verifyingFiles" @click="emit('verify-selected')">
          <FileCheck2 :size="14" /> {{ t('detail.files.selected') }}
        </button>
        <button type="button" class="v2-btn v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center text-amber-400 border-amber-500/35" @click="emit('bulk-recheck')">
          <RefreshCw :size="14" /> {{ t('detail.bulk.recheck') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center" @click="emit('bulk-update-status', 'pending')">
          <History :size="14" /> {{ t('detail.logs.status.pending') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center" @click="emit('bulk-update-status', 'downloading')">
          <Download :size="14" /> {{ t('detail.logs.status.active') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center" @click="emit('bulk-update-status', 'completed')">
          <Check :size="14" /> {{ t('detail.logs.status.finished') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center text-amber-400" @click="emit('bulk-update-status', 'failed')">
          <AlertTriangle :size="14" /> {{ t('detail.logs.status.failed') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center" @click="emit('bulk-update-status', '')">
          <X :size="14" /> {{ t('detail.clearMarks') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center text-red-400" @click="emit('bulk-delete', false)">
          <Trash2 :size="14" /> {{ t('detail.bulk.deleteRecords') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center text-red-400" @click="emit('bulk-delete', true)">
          <Trash2 :size="14" /> {{ t('detail.bulk.deleteFiles') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center text-amber-400" @click="emit('add-to-blacklist')">
          <Shield :size="14" /> {{ t('detail.bulk.blacklist') }}
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm px-2.5 py-1.5 text-[11px] sm:text-xs justify-center" @click="emit('clear-selection')">
          <X :size="14" /> {{ t('detail.bulk.cancel') }}
        </button>
      </div>
    </fieldset>
  </Transition>
</template>

<style scoped>
.slide-enter-active, .slide-leave-active {
  transition: all 0.22s ease;
}
.slide-enter-from {
  opacity: 0;
  transform: translateY(14px) scale(0.97);
}
.slide-leave-to {
  opacity: 0;
  transform: translateY(10px) scale(0.97);
}
</style>
