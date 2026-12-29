<script setup lang="ts">
import {
  RefreshCw, AlertTriangle,
  Download, Pause, History,
  Upload, Check, MoreVertical,
  Folder, Play, Trash2, ArrowUp, ArrowDown, Clock,
} from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import {
  type DownloadTask,
  formatSize,
  formatSpeed,
  formatDuration,
  formatHumanTaskTitle,
  formatEta,
  calcPercent,
} from '../../utils/downloadFormat'

const { t } = useI18n()

defineProps<{
  tasks: DownloadTask[]
  batchActionLoading: boolean
  changingTasks: Set<string>
  embedded?: boolean
}>()

const emit = defineEmits<{
  (e: 'resume', task: DownloadTask): void
  (e: 'pause', task: DownloadTask): void
  (e: 'delete', task: DownloadTask): void
}>()

function statusInfo(status: string): { label: string; icon: any; cls: string } {
  const m: Record<string, { label: string; icon: any; cls: string }> = {
    downloading: { label: t('downloads.status.downloading') || t('downloadsP6.statusDownloading'), icon: Download, cls: 'bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
    paused: { label: t('downloads.status.paused') || t('downloadsP6.statusPaused'), icon: Pause, cls: 'bg-amber-500/15 text-amber-400 border-amber-500/25' },
    queued: { label: t('downloads.status.queued') || t('downloadsP6.statusQueued'), icon: History, cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]' },
    checking: { label: t('downloads.status.checking') || t('downloadsP6.statusChecking'), icon: RefreshCw, cls: 'bg-sky-500/15 text-sky-400 border-sky-500/25' },
    seeding: { label: t('downloads.status.seeding') || t('downloadsP6.statusSeeding'), icon: Upload, cls: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/25' },
    completed: { label: t('downloads.status.completed') || t('downloadsP6.statusCompleted'), icon: Check, cls: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/25' },
    error: { label: t('downloads.status.error') || t('downloadsP6.statusError'), icon: AlertTriangle, cls: 'bg-red-500/15 text-red-400 border-red-500/25' },
  }
  return m[status] || { label: status, icon: MoreVertical, cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]' }
}

function pipelineInfo(status?: string): { label: string; cls: string } {
  switch (status) {
    case 'imported':
      return { label: t('downloads.pipeline.imported'), cls: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30' }
    case 'pending_import':
      return { label: t('downloads.pipeline.pending_import'), cls: 'bg-amber-500/15 text-amber-400 border-amber-500/30' }
    case 'downloading':
      return { label: t('downloads.pipeline.downloading'), cls: 'bg-sky-500/15 text-sky-400 border-sky-500/30' }
    default:
      return { label: t('downloads.pipeline.unlinked'), cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-subtle)] border-[var(--v2-border)]' }
  }
}

function hasHumanLabel(task: DownloadTask): boolean {
  return formatHumanTaskTitle(task) !== task.name
}
</script>

<template>
  <div :class="embedded ? 'divide-y divide-[var(--v2-border)]' : 'v2-panel overflow-hidden divide-y divide-[var(--v2-border)]'">
    <div
      v-for="task in tasks"
      :key="task.hash"
      class="p-3.5 sm:px-5 hover:bg-[var(--v2-surface-2)]/50 transition-colors space-y-2.5"
    >
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0 flex-1">
          <div
            class="w-9 h-9 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] flex items-center justify-center shrink-0"
            :class="task.display_status === 'downloading' ? 'text-[var(--v2-accent)]' : (task.display_status === 'seeding' || task.display_status === 'completed' ? 'text-emerald-400' : 'text-[var(--v2-ink-muted)]')"
          >
            <component :is="statusInfo(task.display_status).icon" :size="17" />
          </div>

          <div class="min-w-0 flex-1 space-y-1">
            <h3 class="text-sm font-semibold truncate text-[var(--v2-ink)] select-all" :title="task.name">
              {{ formatHumanTaskTitle(task) }}
            </h3>
            <p v-if="hasHumanLabel(task)" class="text-[11px] text-[var(--v2-ink-muted)] truncate font-mono" :title="task.name">
              {{ task.name }}
            </p>
            <div class="flex items-center gap-2 text-[11px] font-mono text-[var(--v2-ink-subtle)] truncate">
              <Folder :size="11" class="shrink-0" />
              <span class="truncate">{{ task.save_path }}</span>
              <span>•</span>
              <span class="shrink-0">#{{ task.hash.slice(0, 8) }}</span>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-2 flex-wrap justify-between sm:justify-end sm:shrink-0">
          <span v-if="task.speed_down > 0 || task.display_status === 'downloading'" class="text-xs font-mono font-semibold text-[var(--v2-accent)] flex items-center gap-0.5 tabular-nums">
            <ArrowDown :size="12" /> {{ formatSpeed(task.speed_down) }}
          </span>
          <span v-if="task.speed_up && task.speed_up > 0" class="text-xs font-mono font-semibold text-emerald-400 flex items-center gap-0.5 tabular-nums">
            <ArrowUp :size="12" /> {{ formatSpeed(task.speed_up) }}
          </span>

          <span class="text-[11px] font-mono font-semibold px-2 py-0.5 rounded-full border" :class="statusInfo(task.display_status).cls">
            {{ statusInfo(task.display_status).label }}
          </span>
          <span v-if="task.pipeline_status" class="text-[11px] font-semibold px-2 py-0.5 rounded-full border" :class="pipelineInfo(task.pipeline_status).cls">
            {{ pipelineInfo(task.pipeline_status).label }}
          </span>

          <div class="flex items-center gap-1">
            <button
              v-if="task.can_resume"
              type="button"
              class="v2-btn v2-btn-sm w-9 h-9 min-w-[36px] min-h-[36px] px-0 text-[var(--v2-accent)]"
              :title="$t('downloads.action.resume')"
              :aria-label="$t('downloads.action.resume')"
              :disabled="batchActionLoading || changingTasks.has(task.hash)"
              @click="emit('resume', task)"
            >
              <Play :size="12" />
            </button>
            <button
              v-else-if="task.can_pause"
              type="button"
              class="v2-btn v2-btn-sm w-9 h-9 min-w-[36px] min-h-[36px] px-0"
              :title="$t('downloads.action.pause')"
              :aria-label="$t('downloads.action.pause')"
              :disabled="batchActionLoading || changingTasks.has(task.hash)"
              @click="emit('pause', task)"
            >
              <Pause :size="12" />
            </button>
            <button
              type="button"
              class="v2-btn v2-btn-sm w-9 h-9 min-w-[36px] min-h-[36px] px-0 hover:text-red-400 hover:border-red-500/40"
              :title="$t('downloads.action.delete')"
              :aria-label="$t('downloads.action.delete')"
              :disabled="batchActionLoading || changingTasks.has(task.hash)"
              @click="emit('delete', task)"
            >
              <Trash2 :size="12" />
            </button>
          </div>
        </div>
      </div>

      <div class="space-y-1.5">
        <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[11px] font-mono tabular-nums text-[var(--v2-ink-muted)]">
          <span>{{ formatSize(task.done) }} / {{ formatSize(task.size) }}</span>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span v-if="formatEta(task)" class="text-[var(--v2-accent)]">
              {{ $t('downloads.group.eta', { eta: formatEta(task) }) }}
            </span>
            <span v-if="task.uploaded !== undefined && task.uploaded > 0">{{ $t('downloads.stats.uploaded') }}: {{ formatSize(task.uploaded) }}</span>
            <span v-if="task.ratio !== undefined">{{ $t('downloads.stats.ratio') }}: <span class="text-emerald-400">{{ task.ratio.toFixed(2) }}</span></span>
            <span v-if="task.seeding_time && task.seeding_time > 0" class="flex items-center gap-1"><Clock :size="10" /> {{ formatDuration(task.seeding_time) }}</span>
            <span class="font-bold" :class="calcPercent(task) === 100 ? 'text-emerald-400' : 'text-[var(--v2-accent)]'">{{ calcPercent(task) }}%</span>
          </div>
        </div>
        <div class="h-1.5 w-full bg-[var(--v2-surface-3)] rounded-full overflow-hidden">
          <div
            class="h-full rounded-full transition-all duration-500"
            :class="task.display_status === 'downloading' ? 'bg-[var(--v2-accent)]' : (task.display_status === 'seeding' || task.display_status === 'completed' ? 'bg-emerald-500' : 'bg-amber-500')"
            :style="{ width: `${calcPercent(task)}%` }"
          ></div>
        </div>
      </div>
    </div>
  </div>
</template>
