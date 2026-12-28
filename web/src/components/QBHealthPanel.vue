<script setup lang="ts">
import { onBeforeUnmount, onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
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
import {
  Activity, AlertTriangle, ChevronDown, ChevronUp, RefreshCw, Search, ShieldAlert, Trash2, Wifi, WifiOff, X,
} from 'lucide-vue-next'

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

onMounted(() => {
  void fetchHealth()
  window.addEventListener?.('keydown', handleCleanupEscape)
})

onBeforeUnmount(() => {
  window.removeEventListener?.('keydown', handleCleanupEscape)
})

onUnmounted(() => {
  dispose()
})

defineExpose({
  fetchHealth,
  scanOrphans,
})
</script>

<template>
  <section
    class="v2-panel overflow-hidden transition-colors"
    :class="hasCriticalAlert ? 'border-red-500/35' : (hasWarningAlert ? 'border-amber-500/30' : '')"
  >
    <!-- 顶部健康状态与操作条 -->
    <div class="p-4 sm:px-5 flex flex-col lg:flex-row lg:items-center justify-between gap-3">
      <div class="flex items-start sm:items-center gap-3 min-w-0">
        <div
          class="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 border"
          :class="hasCriticalAlert
            ? 'bg-red-500/15 text-red-400 border-red-500/35'
            : (hasWarningAlert
              ? 'bg-amber-500/15 text-amber-400 border-amber-500/35'
              : 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25')"
        >
          <ShieldAlert v-if="hasCriticalAlert" :size="17" />
          <AlertTriangle v-else-if="hasWarningAlert" :size="17" />
          <Activity v-else :size="17" />
        </div>

        <div class="min-w-0 space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-bold text-[var(--v2-ink)]">
              {{ $t('downloads.health.title') }}
            </h2>
            <span
              v-if="health"
              class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[11px] font-mono font-semibold"
              :class="connectionBadge.cls"
            >
              <Wifi v-if="connectionBadge.online" :size="11" />
              <WifiOff v-else :size="11" />
              <span>{{ connectionBadge.label }}</span>
            </span>
            <span v-if="health?.downloader" class="v2-pill font-mono text-[11px]">
              {{ health.downloader }}<template v-if="health.version"> {{ health.version }}</template>
            </span>
            <span
              v-if="health && health.connection_status !== 'unsupported' && health.connected"
              class="v2-pill font-mono text-[11px]"
              :class="health.dht_nodes < 10 ? 'border-amber-500/40 text-amber-400' : ''"
            >
              DHT {{ health.dht_nodes }}
            </span>
            <span v-if="health?.checked_at" class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">
              {{ formatTime(health.checked_at) }}
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)]">
            {{ $t('downloads.health.subtitle') }}
          </p>
        </div>
      </div>

      <div class="grid grid-cols-2 sm:flex sm:flex-wrap items-center gap-2 w-full lg:w-auto shrink-0">
        <button
          type="button"
          class="v2-btn v2-btn-sm justify-center"
          :disabled="healthLoading"
          @click="fetchHealth"
        >
          <RefreshCw :size="12" :class="{ 'animate-spin': healthLoading }" />
          <span class="truncate">{{ $t('downloads.health.inspect') }}</span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-sm justify-center"
          :disabled="orphanLoading"
          @click="scanOrphans"
        >
          <Search :size="12" :class="{ 'animate-pulse': orphanLoading }" />
          <span class="truncate">{{ $t('downloads.orphans.scanBtn') }}</span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-sm justify-center border-red-500/35 text-red-400 hover:bg-red-500/12 hover:border-red-500/50 col-span-2 sm:col-span-1"
          :disabled="previewLoading || cleanupExecuting"
          @click="openCleanupPreview"
        >
          <Trash2 :size="12" />
          <span class="truncate">{{ $t('downloads.orphans.cleanupBtn') }}</span>
          <span v-if="selectedOrphanHashes.length > 0" class="font-mono text-[10px] opacity-85">
            ({{ selectedOrphanHashes.length }})
          </span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-ghost v2-btn-sm w-full sm:w-7 h-8 sm:h-7 px-2.5 sm:px-0 col-span-2 sm:col-span-1 justify-center gap-1"
          :aria-expanded="detailsExpanded"
          :title="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
          @click="detailsExpanded = !detailsExpanded"
        >
          <ChevronUp v-if="detailsExpanded" :size="14" />
          <ChevronDown v-else :size="14" />
          <span class="sm:hidden text-xs">
            {{ detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand') }}
          </span>
        </button>
      </div>
    </div>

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
      <div class="text-[11px] text-[var(--v2-ink-subtle)]">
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
