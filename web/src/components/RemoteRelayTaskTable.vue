<script setup lang="ts">
import {
  ChevronDown,
  ChevronUp,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  XCircle,
} from 'lucide-vue-next'
import type { RelayTaskView } from './RemoteRelayPanel.vue'

defineProps<{
  visibleTasks: RelayTaskView[]
  statusFilter: 'all' | 'active' | 'history'
  tasksLoading: boolean
  actionTaskId: number | null
  expandedTaskIds: Set<number>
  isActiveTask: (state: string) => boolean
  canRetryTask: (state: string) => boolean
  stateBadgeClass: (state: string) => string
  stateLabel: (state: string) => string
  formatSpeed: (bps: number) => string
  formatBytes: (bytes: number) => string
  transferPercent: (task: RelayTaskView) => number
  formatTime: (iso?: string) => string
}>()

const emit = defineEmits<{
  (e: 'filter-change', tab: 'all' | 'active' | 'history'): void
  (e: 'refresh'): void
  (e: 'cancel', task: RelayTaskView): void
  (e: 'retry', task: RelayTaskView): void
  (e: 'toggle-expand', taskId: number): void
}>()
</script>

<template>
  <!-- 中转队列与历史记录表 -->
  <div class="v2-panel p-5 sm:p-6 space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.tasksTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.tasksDesc') }}</p>
      </div>
      <div class="flex items-center gap-2 flex-wrap">
        <div class="inline-flex rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface-muted)] p-0.5 text-xs">
          <button
            v-for="tab in (['all', 'active', 'history'] as const)"
            :key="tab"
            type="button"
            @click="emit('filter-change', tab)"
            class="px-2.5 py-1 rounded-md font-medium transition-colors cursor-pointer"
            :class="statusFilter === tab ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
          >
            {{ $t(`settings.relay.filters.${tab}`) }}
          </button>
        </div>
        <button type="button" class="v2-btn v2-btn-sm" :disabled="tasksLoading" @click="emit('refresh')">
          <RefreshCw :size="13" :class="{ 'animate-spin': tasksLoading }" />
          <span>{{ $t('settings.relay.refreshTasks') }}</span>
        </button>
      </div>
    </div>

    <div v-if="visibleTasks.length === 0" class="v2-panel-muted p-8 text-center text-xs text-[var(--v2-ink-muted)]">
      {{ $t('settings.relay.emptyTasks') }}
    </div>

    <div v-else class="space-y-2.5">
      <div
        v-for="task in visibleTasks"
        :key="task.id"
        class="v2-panel-muted p-3.5 space-y-2.5"
      >
        <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-2.5">
          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex items-center gap-2 flex-wrap min-w-0">
              <span class="font-mono text-[11px] text-[var(--v2-ink-muted)] shrink-0">#{{ task.id }}</span>
              <span class="text-xs font-semibold text-[var(--v2-ink)] truncate max-w-md min-w-0">{{ task.torrent_name || task.local_hash }}</span>
              <span class="px-2 py-0.5 rounded-full text-[10px] font-semibold border shrink-0" :class="stateBadgeClass(task.state)">
                {{ stateLabel(task.state) }}
              </span>
              <span class="v2-pill text-[10px] font-mono shrink-0">{{ task.transfer_mode }}</span>
              <span v-if="task.remote_cleaned" class="v2-pill text-[10px] text-emerald-400 border-emerald-500/30 shrink-0">
                <ShieldCheck :size="10" class="inline mr-0.5" />{{ $t('settings.relay.remoteCleanedBadge') }}
              </span>
            </div>
            <div class="flex items-center gap-3 flex-wrap text-[11px] font-mono text-[var(--v2-ink-muted)]">
              <span>Hash: {{ task.local_hash.slice(0, 12) }}</span>
              <span>{{ $t('settings.relay.localSpeed') }}: {{ formatSpeed(task.local_speed_bps) }}</span>
              <span>{{ $t('settings.relay.remoteSpeed') }}: {{ formatSpeed(task.remote_speed_bps) }}</span>
              <span>{{ $t('settings.relay.transferSpeed') }}: {{ formatSpeed(task.transfer_speed_bps) }}</span>
              <span>{{ formatBytes(task.transferred_bytes) }} / {{ formatBytes(task.total_bytes) }} ({{ transferPercent(task) }}%)</span>
            </div>
          </div>

          <div class="flex items-center gap-1.5 flex-wrap shrink-0">
            <button
              v-if="isActiveTask(task.state)"
              type="button"
              class="v2-btn v2-btn-sm text-red-400"
              :disabled="actionTaskId === task.id"
              @click="emit('cancel', task)"
            >
              <XCircle :size="13" />
              <span>{{ $t('settings.relay.cancelBtn') }}</span>
            </button>
            <button
              v-if="canRetryTask(task.state)"
              type="button"
              class="v2-btn v2-btn-sm"
              :disabled="actionTaskId === task.id"
              @click="emit('retry', task)"
            >
              <RotateCcw :size="13" />
              <span>{{ $t('settings.relay.retryBtn') }}</span>
            </button>
            <button
              type="button"
              class="v2-btn v2-btn-sm"
              @click="emit('toggle-expand', task.id)"
            >
              <ChevronUp v-if="expandedTaskIds.has(task.id)" :size="13" />
              <ChevronDown v-else :size="13" />
              <span>{{ $t('settings.relay.timelineBtn') }}</span>
            </button>
          </div>
        </div>

        <p v-if="task.last_error" class="text-[11px] text-red-400 bg-red-500/8 border border-red-500/20 rounded-lg px-2.5 py-1.5 break-all">
          {{ task.last_error }}
        </p>

        <div v-if="expandedTaskIds.has(task.id)" class="border-t border-[var(--v2-border)] pt-2.5 space-y-1.5">
          <div
            v-for="(entry, idx) in task.timeline"
            :key="idx"
            class="flex flex-col sm:flex-row sm:items-baseline gap-1 sm:gap-2.5 text-[11px]"
          >
            <span class="font-mono text-[var(--v2-ink-subtle)] shrink-0">{{ formatTime(entry.at) }}</span>
            <span class="font-mono font-semibold text-[var(--v2-accent)] shrink-0">[{{ stateLabel(entry.state) }}]</span>
            <span class="text-[var(--v2-ink)]">{{ entry.message }}</span>
            <span v-if="entry.detail" class="text-[var(--v2-ink-muted)] break-all">— {{ entry.detail }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
