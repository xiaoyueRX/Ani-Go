<script setup lang="ts">
import { onBeforeUnmount, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import QBHealthHeader from './QBHealthHeader.vue'
import QBHealthStatsGrid from './QBHealthStatsGrid.vue'
import QBAbnormalTasksSection from './QBAbnormalTasksSection.vue'
import QBLastCleanupBanner from './QBLastCleanupBanner.vue'
import QBOrphanSection from './QBOrphanSection.vue'
import QBOrphanCleanupModal from './QBOrphanCleanupModal.vue'
import {
  useQBHealthPanel, MAX_ORPHAN_DELETE_BATCH, formatSize, formatProgress, formatTime,
  type QueueTaskSummary, type TorrentStats, type DiskHealthStatus, type QBHealthReport,
  type OrphanTorrent, type OrphanScanReport, type OrphanCleanupRequest, type OrphanActionItem, type OrphanCleanupResult,
} from '../composables/useQBHealthPanel'
import { AlertTriangle, RefreshCw, X } from 'lucide-vue-next'

export type {
  QueueTaskSummary, TorrentStats, DiskHealthStatus, QBHealthReport,
  OrphanTorrent, OrphanScanReport, OrphanCleanupRequest, OrphanActionItem, OrphanCleanupResult,
}

const { t } = useI18n()

const props = withDefaults(defineProps<{
  tasks?: QueueTaskSummary[]
}>(), {
  tasks: () => [],
})

const emit = defineEmits<{
  (e: 'refresh-queue'): void
  (e: 'locate-task', hash: string): void
}>()

const {
  health,
  healthLoading,
  healthError,
  detailsExpanded,
  orphanReport,
  orphanLoading,
  orphanError,
  checkLocalFiles,
  selectedOrphanHashes,
  showOrphanSection,
  showCleanupModal,
  previewLoading,
  previewResult,
  deleteFiles,
  confirmDeleteFiles,
  cleanupExecuting,
  cleanupError,
  lastCleanupResult,
  healthStats,
  stalledDLCount,
  clientErrorCount,
  stateBreakdown,
  abnormalTasks,
  healthWarnings,
  hasCriticalAlert,
  hasWarningAlert,
  connectionBadge,
  diskBadgeClass,
  removableOrphans,
  selectedOrphanSet,
  selectedOrphanBytes,
  executableBatchCandidates,
  executableBatchOverflow,
  executableHashes,
  executableBytes,
  isPreviewDisconnected,
  canConfirmCleanup,
  translateReason,
  formatBlockReason,
  fetchHealth,
  scanOrphans,
  toggleOrphanSelection,
  selectAllRemovableOrphans,
  clearOrphanSelection,
  openCleanupPreview,
  onDeleteFilesToggle,
  closeCleanupModal,
  onDialogCancel,
  onDialogClose,
  confirmCleanup,
  handleCleanupEscape,
  dispose,
} = useQBHealthPanel({
  tasks: () => props.tasks || [],
  t,
  onRefreshQueue: () => emit('refresh-queue'),
})

onMounted(() => { void fetchHealth(); window.addEventListener?.('keydown', handleCleanupEscape) })
onBeforeUnmount(() => { window.removeEventListener?.('keydown', handleCleanupEscape) })
onUnmounted(() => { dispose() })
defineExpose({ fetchHealth, scanOrphans })
</script>

<template>
  <section
    class="v2-panel overflow-hidden transition-colors"
    :class="hasCriticalAlert ? 'border-red-500/35' : (hasWarningAlert ? 'border-amber-500/30' : '')"
  >
    <!-- 顶部健康状态与操作条 -->
    <QBHealthHeader
      :health="health"
      :health-loading="healthLoading"
      :orphan-loading="orphanLoading"
      :preview-loading="previewLoading"
      :cleanup-executing="cleanupExecuting"
      :details-expanded="detailsExpanded"
      :has-critical-alert="hasCriticalAlert"
      :has-warning-alert="hasWarningAlert"
      :connection-badge="connectionBadge"
      :selected-orphan-count="selectedOrphanHashes.length"
      :format-time="formatTime"
      @fetch-health="fetchHealth"
      @scan-orphans="scanOrphans"
      @open-cleanup-preview="openCleanupPreview"
      @toggle-details="detailsExpanded = !detailsExpanded"
    />

    <!-- 首次巡检骨架屏 -->
    <div
      v-if="healthLoading && !health"
      data-testid="qb-health-skeleton"
      class="px-4 sm:px-5 pb-4 space-y-2.5"
      aria-busy="true"
    >
      <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2.5">
        <div
          v-for="idx in 6"
          :key="idx"
          class="v2-panel-muted px-3 py-2.5 space-y-2 animate-pulse"
        >
          <div class="h-3 w-16 rounded bg-[var(--v2-surface-3)]" />
          <div class="h-5 w-12 rounded bg-[var(--v2-surface-3)]" />
        </div>
      </div>
      <div class="text-[11px] text-[var(--v2-ink-subtle)] sm:hidden">
        {{ $t('downloads.health.loading') }}
      </div>
    </div>

    <!-- 健康巡检请求失败提示 -->
    <div
      v-if="healthError"
      role="alert"
      class="mx-4 sm:mx-5 mb-4 p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs flex flex-wrap items-center justify-between gap-2"
    >
      <div class="flex items-start gap-2 min-w-0 flex-1">
        <AlertTriangle :size="14" class="shrink-0 mt-0.5" />
        <span class="break-words line-clamp-2">{{ healthError }}</span>
      </div>
      <div class="flex items-center gap-1.5 shrink-0">
        <button
          type="button"
          data-testid="qb-health-retry"
          class="v2-btn v2-btn-sm border-red-500/40 text-red-400 hover:bg-red-500/15"
          :disabled="healthLoading"
          @click="fetchHealth"
        >
          <RefreshCw :size="11" :class="{ 'animate-spin': healthLoading }" />
          <span>{{ $t('downloads.health.retry') }}</span>
        </button>
        <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="healthError = ''">
          <X :size="13" />
        </button>
      </div>
    </div>

    <!-- 核心健康指标摘要条 -->
    <QBHealthStatsGrid
      v-if="health"
      :health="health"
      :health-stats="healthStats"
      :stalled-d-l-count="stalledDLCount"
      :client-error-count="clientErrorCount"
      :disk-badge-class="diskBadgeClass"
      :state-breakdown="stateBreakdown"
      :health-warnings="healthWarnings"
      :has-critical-alert="hasCriticalAlert"
    />

    <!-- 展开详情区域：异常任务列表 + 清理结果 + 孤儿种子面板 -->
    <div v-if="detailsExpanded" class="border-t border-[var(--v2-border)] divide-y divide-[var(--v2-border)]">
      <QBAbnormalTasksSection
        :abnormal-tasks="abnormalTasks"
        :format-size="formatSize"
        :format-progress="formatProgress"
        @locate-task="emit('locate-task', $event)"
      />

      <QBLastCleanupBanner
        v-if="lastCleanupResult"
        :result="lastCleanupResult"
        @dismiss="lastCleanupResult = null"
      />

      <QBOrphanSection
        :show="showOrphanSection"
        :report="orphanReport"
        :loading="orphanLoading"
        :error="orphanError"
        v-model:check-local-files="checkLocalFiles"
        :removable-orphans="removableOrphans"
        :selected-hashes="selectedOrphanHashes"
        :selected-set="selectedOrphanSet"
        :selected-bytes="selectedOrphanBytes"
        :max-batch="MAX_ORPHAN_DELETE_BATCH"
        :format-size="formatSize"
        :format-progress="formatProgress"
        :format-time="formatTime"
        :translate-reason="translateReason"
        @clear-error="orphanError = ''"
        @select-all-removable="selectAllRemovableOrphans"
        @clear-selection="clearOrphanSelection"
        @toggle-selection="toggleOrphanSelection"
      />
    </div>

    <!-- 两步防误删清理确认弹窗 -->
    <QBOrphanCleanupModal
      :open="showCleanupModal"
      :preview-loading="previewLoading"
      :preview-result="previewResult"
      :cleanup-executing="cleanupExecuting"
      :cleanup-error="cleanupError"
      :is-preview-disconnected="isPreviewDisconnected"
      :executable-batch-candidates="executableBatchCandidates"
      :executable-bytes="executableBytes"
      :executable-batch-overflow="executableBatchOverflow"
      :executable-hashes="executableHashes"
      :max-batch="MAX_ORPHAN_DELETE_BATCH"
      v-model:delete-files="deleteFiles"
      v-model:confirm-delete-files="confirmDeleteFiles"
      :can-confirm-cleanup="canConfirmCleanup"
      :format-size="formatSize"
      :translate-reason="translateReason"
      :format-block-reason="formatBlockReason"
      @close="closeCleanupModal"
      @confirm="confirmCleanup"
      @cancel="onDialogCancel"
      @dialog-close="onDialogClose"
      @delete-files-toggle="onDeleteFilesToggle"
    />
  </section>
</template>
