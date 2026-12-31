<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Loader2, WifiOff, X } from 'lucide-vue-next'
import type { OrphanCleanupResult, OrphanTorrent } from './QBHealthPanel.vue'
import QBOrphanPreviewLists from './qb/QBOrphanPreviewLists.vue'

const props = defineProps<{
  open: boolean
  previewLoading: boolean
  previewResult: OrphanCleanupResult | null
  cleanupExecuting: boolean
  cleanupError: string
  isPreviewDisconnected: boolean
  executableBatchCandidates: OrphanTorrent[]
  executableBytes: number
  executableBatchOverflow: number
  executableHashes: string[]
  maxBatch: number
  deleteFiles: boolean
  confirmDeleteFiles: boolean
  canConfirmCleanup: boolean
  formatSize: (bytes?: number) => string
  translateReason: (reason: string) => string
  formatBlockReason: (reason: string) => string
}>()

const emit = defineEmits<{
  close: []
  confirm: []
  cancel: [event: Event]
  dialogClose: []
  'update:deleteFiles': [value: boolean]
  'update:confirmDeleteFiles': [value: boolean]
  deleteFilesToggle: []
}>()

const dialogEl = ref<HTMLDialogElement | null>(null)
watch(() => props.open, async isOpen => {
  if (isOpen) { dialogEl.value?.showModal?.(); await nextTick(); dialogEl.value?.focus() }
  else dialogEl.value?.close?.()
})
function handleEscapeKey(e: KeyboardEvent) { if (e.key === 'Escape' && props.open && !props.cleanupExecuting) emit('close') }
onMounted(() => { window.addEventListener?.('keydown', handleEscapeKey) })
onBeforeUnmount(() => { window.removeEventListener?.('keydown', handleEscapeKey) })
</script>

<template>
  <!-- 两步防误删清理确认弹窗（Step 1 dry_run=true 预览 -> Step 2 用户确认后 dry_run=false 执行） -->
  <dialog
    ref="dialogEl"
    role="dialog"
    aria-modal="true"
    tabindex="-1"
    class="m-auto w-full max-w-2xl bg-transparent p-4 backdrop:bg-black/60 backdrop:backdrop-blur-xs"
    aria-labelledby="qb-orphan-cleanup-title"
    @click.self="!cleanupExecuting && emit('close')"
    @cancel="emit('cancel', $event)"
    @close="emit('dialogClose')"
  >
    <div class="v2-panel w-full max-h-[90dvh] overflow-y-auto overscroll-contain p-5 sm:p-6 space-y-4 border border-[var(--v2-border-strong)] shadow-2xl">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h3 id="qb-orphan-cleanup-title" class="text-base font-bold text-[var(--v2-ink)] truncate">
            {{ $t('downloads.orphans.modal.title') }}
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('downloads.orphans.modal.subtitle') }}</p>
        </div>
        <button type="button" class="p-1 rounded hover:bg-[var(--v2-surface-2)]" :aria-label="$t('common.close')" :disabled="cleanupExecuting" @click="emit('close')">
          <X :size="14" />
        </button>
      </div>

      <div v-if="previewLoading" class="py-8 text-center space-y-2">
        <Loader2 :size="20" class="animate-spin text-[var(--v2-accent)] mx-auto" />
        <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.previewing') }}</p>
      </div>

      <div v-if="cleanupError" role="alert" class="p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs">
        {{ cleanupError }}
      </div>

      <template v-if="previewResult && !previewLoading">
        <div class="rounded-xl border border-sky-500/30 bg-sky-500/10 text-sky-300 px-3 py-2 text-xs">
          {{ previewResult.message }}
        </div>

        <div
          v-if="isPreviewDisconnected"
          role="alert"
          class="rounded-xl border border-red-500/45 bg-red-500/12 text-red-400 px-3 py-2.5 text-xs font-semibold flex items-center gap-2"
        >
          <WifiOff :size="14" class="shrink-0" />
          <span>{{ $t('downloads.orphans.modal.disconnectedGuard') }}</span>
        </div>

        <QBOrphanPreviewLists
          :preview-result="previewResult"
          :executable-batch-candidates="executableBatchCandidates"
          :executable-bytes="executableBytes"
          :executable-batch-overflow="executableBatchOverflow"
          :max-batch="maxBatch"
          :format-size="formatSize"
          :translate-reason="translateReason"
          :format-block-reason="formatBlockReason"
        />

        <!-- 可选删除物理文件二次确认防线（默认关闭） -->
        <div class="space-y-2 pt-1">
          <label class="flex items-center gap-2.5 p-2.5 v2-panel-muted cursor-pointer">
            <input
              :checked="deleteFiles"
              type="checkbox"
              class="w-3.5 h-3.5 rounded border border-red-500/40 accent-red-500 cursor-pointer"
              :disabled="cleanupExecuting || previewLoading"
              @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked); emit('deleteFilesToggle')"
            />
            <span class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('downloads.orphans.modal.deleteFilesLabel') }}</span>
          </label>

          <label
            v-if="deleteFiles"
            class="flex items-start gap-2.5 p-2.5 rounded-xl border border-red-500/45 bg-red-500/10 cursor-pointer"
          >
            <input
              :checked="confirmDeleteFiles"
              type="checkbox"
              class="w-3.5 h-3.5 rounded border border-red-500/40 accent-red-500 cursor-pointer mt-0.5"
              :disabled="cleanupExecuting || previewLoading"
              @change="emit('update:confirmDeleteFiles', ($event.target as HTMLInputElement).checked)"
            />
            <span class="text-xs font-semibold text-red-400 leading-relaxed">{{ $t('downloads.orphans.modal.confirmDeleteFilesLabel') }}</span>
          </label>
        </div>
      </template>

      <div class="flex items-center justify-end gap-2 pt-1">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="cleanupExecuting" @click="emit('close')">
          {{ $t('downloads.action.cancel') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white hover:bg-red-600 hover:border-red-600"
          :disabled="!canConfirmCleanup"
          @click="emit('confirm')"
        >
          <Loader2 v-if="cleanupExecuting" :size="13" class="animate-spin" />
          <span v-else>{{ $t('downloads.orphans.modal.confirmBtn', { count: executableHashes.length }) }}</span>
        </button>
      </div>
    </div>
  </dialog>
</template>
