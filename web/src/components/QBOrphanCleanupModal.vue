<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { WifiOff, X } from 'lucide-vue-next'
import type { OrphanCleanupResult, OrphanTorrent } from './QBHealthPanel.vue'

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

watch(() => props.open, isOpen => {
  if (isOpen) {
    dialogEl.value?.showModal()
  } else {
    dialogEl.value?.close()
  }
})

function handleEscapeKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open && !props.cleanupExecuting) {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener?.('keydown', handleEscapeKey)
})

onBeforeUnmount(() => {
  window.removeEventListener?.('keydown', handleEscapeKey)
})
</script>

<template>
  <!-- 两步防误删清理确认弹窗（Step 1 dry_run=true 预览 -> Step 2 用户确认后 dry_run=false 执行） -->
  <dialog
    ref="dialogEl"
    role="dialog"
    aria-modal="true"
    class="modal"
    aria-labelledby="qb-orphan-cleanup-title"
    @cancel="emit('cancel', $event)"
    @close="emit('dialogClose')"
  >
    <div class="modal-box max-w-2xl max-h-[90vh] overflow-y-auto space-y-4">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h3 id="qb-orphan-cleanup-title" class="text-base font-bold text-[var(--v2-ink)] truncate">
            {{ $t('downloads.orphans.modal.title') }}
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">
            {{ $t('downloads.orphans.modal.subtitle') }}
          </p>
        </div>
        <button
          type="button"
          class="p-1 rounded hover:bg-[var(--v2-surface-2)]"
          :disabled="cleanupExecuting"
          @click="emit('close')"
        >
          <X :size="14" />
        </button>
      </div>

      <!-- Dry-Run 预览加载中 -->
      <div v-if="previewLoading" class="py-8 text-center space-y-2">
        <span class="loading loading-spinner loading-md text-[var(--v2-accent)]"></span>
        <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.previewing') }}</p>
      </div>

      <!-- 错误提示 -->
      <div v-if="cleanupError" role="alert" class="p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs">
        {{ cleanupError }}
      </div>

      <!-- Dry-Run 预览结果与二次确认区 -->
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

        <!-- 影响摘要 3 卡（375px 单列，sm+ 三列） -->
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <div class="v2-panel-muted p-3">
            <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.willDelete') }}</div>
            <div
              class="text-lg font-bold font-mono tabular-nums mt-0.5"
              :class="executableBatchCandidates.length > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'"
            >
              {{ executableBatchCandidates.length }}
            </div>
          </div>
          <div class="v2-panel-muted p-3">
            <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.impactSpace') }}</div>
            <div class="text-lg font-bold font-mono tabular-nums text-[var(--v2-ink)] mt-0.5">
              {{ formatSize(executableBytes) }}
            </div>
          </div>
          <div class="v2-panel-muted p-3">
            <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.willSkip') }}</div>
            <div class="text-lg font-bold font-mono tabular-nums text-sky-400 mt-0.5">
              {{ previewResult.skipped.length }}
            </div>
          </div>
        </div>

        <p v-if="executableBatchOverflow > 0" class="text-[11px] text-amber-400">
          {{ $t('downloads.orphans.modal.batchLimitHint', {
            max: maxBatch,
            overflow: executableBatchOverflow,
          }) }}
        </p>

        <!-- 待清理影响清单 -->
        <div class="space-y-1.5">
          <div class="text-xs font-semibold text-[var(--v2-ink)]">
            {{ $t('downloads.orphans.modal.impactListTitle', { count: executableBatchCandidates.length }) }}
          </div>
          <div v-if="executableBatchCandidates.length === 0" class="v2-panel-muted p-3 text-xs text-[var(--v2-ink-muted)]">
            {{ $t('downloads.orphans.modal.noExecutable') }}
          </div>
          <div v-else class="max-h-52 overflow-y-auto space-y-1.5 pr-0.5">
            <div
              v-for="item in executableBatchCandidates"
              :key="item.hash"
              class="v2-panel-muted px-3 py-2 flex items-center justify-between gap-2 text-xs"
            >
              <div class="min-w-0 flex-1">
                <div class="font-semibold text-[var(--v2-ink)] truncate" :title="item.name">{{ item.name }}</div>
                <div class="text-[11px] font-mono text-[var(--v2-ink-subtle)] flex flex-wrap items-center gap-1.5">
                  <span>#{{ item.hash.slice(0, 8) }}</span>
                  <span>•</span>
                  <span>{{ item.status }}</span>
                  <span>•</span>
                  <span>{{ item.reasons.map(translateReason).join(' / ') }}</span>
                </div>
              </div>
              <span class="font-mono text-[11px] text-[var(--v2-ink-muted)] shrink-0">
                {{ formatSize(item.size) }}
              </span>
            </div>
          </div>
        </div>

        <!-- 后端拦截跳过清单 -->
        <div v-if="previewResult.skipped.length > 0" class="space-y-1.5">
          <div class="text-xs font-semibold text-[var(--v2-ink-muted)]">
            {{ $t('downloads.orphans.modal.skippedListTitle', { count: previewResult.skipped.length }) }}
          </div>
          <div class="max-h-32 overflow-y-auto space-y-1 pr-0.5">
            <div
              v-for="item in previewResult.skipped"
              :key="`${item.hash}-${item.reason}`"
              class="px-2.5 py-1.5 rounded-lg bg-[var(--v2-surface-2)]/70 border border-[var(--v2-border)] text-[11px] flex items-center justify-between gap-2"
            >
              <span class="truncate text-[var(--v2-ink-muted)]">
                #{{ item.hash.slice(0, 8) }} {{ item.name || '' }}
              </span>
              <span class="text-sky-400 shrink-0">{{ formatBlockReason(item.reason || '') }}</span>
            </div>
          </div>
        </div>

        <!-- 可选删除物理文件二次确认防线（默认关闭） -->
        <div class="space-y-2 pt-1">
          <label class="flex items-center gap-2.5 p-2.5 v2-panel-muted cursor-pointer">
            <input
              :checked="deleteFiles"
              type="checkbox"
              class="checkbox checkbox-error checkbox-xs"
              :disabled="cleanupExecuting || previewLoading"
              @change="emit('update:deleteFiles', ($event.target as HTMLInputElement).checked); emit('deleteFilesToggle')"
            />
            <span class="text-xs font-semibold text-[var(--v2-ink)]">
              {{ $t('downloads.orphans.modal.deleteFilesLabel') }}
            </span>
          </label>

          <label
            v-if="deleteFiles"
            class="flex items-start gap-2.5 p-2.5 rounded-xl border border-red-500/45 bg-red-500/10 cursor-pointer"
          >
            <input
              :checked="confirmDeleteFiles"
              type="checkbox"
              class="checkbox checkbox-error checkbox-xs mt-0.5"
              :disabled="cleanupExecuting || previewLoading"
              @change="emit('update:confirmDeleteFiles', ($event.target as HTMLInputElement).checked)"
            />
            <span class="text-xs font-semibold text-red-400 leading-relaxed">
              {{ $t('downloads.orphans.modal.confirmDeleteFilesLabel') }}
            </span>
          </label>
        </div>
      </template>

      <div class="flex items-center justify-end gap-2 pt-1">
        <button
          type="button"
          class="v2-btn v2-btn-ghost v2-btn-sm"
          :disabled="cleanupExecuting"
          @click="emit('close')"
        >
          {{ $t('downloads.action.cancel') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white hover:bg-red-600 hover:border-red-600"
          :disabled="!canConfirmCleanup"
          @click="emit('confirm')"
        >
          <span v-if="cleanupExecuting" class="loading loading-spinner loading-xs"></span>
          <span v-else>
            {{ $t('downloads.orphans.modal.confirmBtn', { count: executableHashes.length }) }}
          </span>
        </button>
      </div>
    </div>
    <div class="modal-backdrop" @click="!cleanupExecuting && emit('close')"></div>
  </dialog>
</template>
