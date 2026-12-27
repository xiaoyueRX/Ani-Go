<script setup lang="ts">
import { AlertTriangle, HardDrive } from 'lucide-vue-next'
import type { QBHealthReport, TorrentStats } from '../composables/useQBHealthPanel'
import { isAlertStateKey } from '../composables/useQBHealthPanel'

defineProps<{
  health: QBHealthReport
  healthStats: TorrentStats
  stalledDLCount: number
  clientErrorCount: number
  diskBadgeClass: string
  stateBreakdown: [string, number][]
  healthWarnings: string[]
  hasCriticalAlert: boolean
}>()
</script>

<template>
  <div class="px-4 sm:px-5 pb-4 space-y-3">
    <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2.5">
      <!-- 活跃 -->
      <div class="v2-panel-muted px-3 py-2.5 min-w-0">
        <div class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.health.stats.active') }}</div>
        <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
          <span class="text-base font-bold" :class="healthStats.active > 0 ? 'text-emerald-400' : 'text-[var(--v2-ink)]'">
            {{ healthStats.active }}
          </span>
          <span class="text-[10px] text-[var(--v2-ink-subtle)]">/ {{ healthStats.total }}</span>
        </div>
      </div>

      <!-- 死种 / stalledDL -->
      <div
        class="rounded-xl border px-3 py-2.5 min-w-0 transition-colors"
        :class="healthStats.stalled > 0
          ? 'border-amber-500/40 bg-amber-500/12 text-amber-400'
          : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
      >
        <div class="text-[11px] truncate" :class="healthStats.stalled > 0 ? 'text-amber-400 font-semibold' : 'text-[var(--v2-ink-muted)]'">
          {{ $t('downloads.health.stats.stalled') }}
        </div>
        <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
          <span class="text-base font-bold" :class="healthStats.stalled > 0 ? 'text-amber-400' : 'text-[var(--v2-ink)]'">
            {{ healthStats.stalled }}
          </span>
          <span v-if="stalledDLCount > 0" class="text-[10px] font-semibold text-amber-400 truncate">
            stalledDL {{ stalledDLCount }}
          </span>
        </div>
      </div>

      <!-- 文件缺失 / missingFiles -->
      <div
        class="rounded-xl border px-3 py-2.5 min-w-0 transition-colors"
        :class="healthStats.missing_files > 0
          ? 'border-red-500/50 bg-red-500/15 text-red-400'
          : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
      >
        <div class="text-[11px] truncate" :class="healthStats.missing_files > 0 ? 'text-red-400 font-semibold' : 'text-[var(--v2-ink-muted)]'">
          {{ $t('downloads.health.stats.missingFiles') }}
        </div>
        <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
          <span class="text-base font-bold" :class="healthStats.missing_files > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'">
            {{ healthStats.missing_files }}
          </span>
          <span v-if="healthStats.missing_files > 0" class="text-[10px] font-semibold text-red-400 truncate">
            missingFiles
          </span>
        </div>
      </div>

      <!-- 错误任务 -->
      <div
        class="rounded-xl border px-3 py-2.5 min-w-0 transition-colors"
        :class="clientErrorCount > 0
          ? 'border-red-500/45 bg-red-500/12 text-red-400'
          : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
      >
        <div class="text-[11px] truncate" :class="clientErrorCount > 0 ? 'text-red-400 font-semibold' : 'text-[var(--v2-ink-muted)]'">
          {{ $t('downloads.health.stats.clientError') }}
        </div>
        <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
          <span class="text-base font-bold" :class="clientErrorCount > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'">
            {{ clientErrorCount }}
          </span>
          <span v-if="healthStats.checking > 0" class="text-[10px] text-sky-400 truncate">
            {{ $t('downloads.status.checking') }} {{ healthStats.checking }}
          </span>
        </div>
      </div>

      <!-- 暂停 / 做种停滞 -->
      <div class="v2-panel-muted px-3 py-2.5 min-w-0">
        <div class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.health.stats.paused') }}</div>
        <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
          <span class="text-base font-bold text-[var(--v2-ink)]">{{ healthStats.paused }}</span>
          <span v-if="healthStats.stalled_upload > 0" class="text-[10px] text-[var(--v2-ink-subtle)] truncate">
            stalledUP {{ healthStats.stalled_upload }}
          </span>
        </div>
      </div>

      <!-- 磁盘剩余空间 -->
      <div
        class="rounded-xl border px-3 py-2.5 min-w-0"
        :class="diskBadgeClass"
        :title="health.disk?.message || health.disk?.path || ''"
      >
        <div class="flex items-center gap-1 text-[11px]">
          <HardDrive :size="11" class="shrink-0" />
          <span class="truncate">{{ $t('downloads.health.stats.diskFree') }}</span>
        </div>
        <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
          <span class="text-base font-bold truncate">
            {{ health.disk?.source && health.disk.source !== 'none' ? `${health.disk.free_gb.toFixed(1)} GB` : '--' }}
          </span>
          <span v-if="health.disk?.used_percent" class="text-[10px] opacity-80 shrink-0">
            {{ Math.round(health.disk.used_percent) }}%
          </span>
        </div>
      </div>
    </div>

    <!-- 原始状态分布标签 -->
    <div v-if="stateBreakdown.length > 0" class="flex flex-wrap items-center gap-1.5">
      <span class="text-[11px] text-[var(--v2-ink-subtle)] mr-1">{{ $t('downloads.health.byState') }}</span>
      <span
        v-for="[stateKey, count] in stateBreakdown"
        :key="stateKey"
        class="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border font-mono text-[11px]"
        :class="isAlertStateKey(stateKey) === 'critical'
          ? 'bg-red-500/15 text-red-400 border-red-500/35 font-semibold'
          : (isAlertStateKey(stateKey) === 'warning'
            ? 'bg-amber-500/12 text-amber-400 border-amber-500/35 font-semibold'
            : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]')"
      >
        <span>{{ stateKey }}</span>
        <span class="opacity-80">{{ count }}</span>
      </span>
    </div>

    <!-- 告警横幅 -->
    <div
      v-if="healthWarnings.length > 0"
      role="alert"
      class="rounded-xl border p-3 space-y-1.5"
      :class="hasCriticalAlert
        ? 'border-red-500/40 bg-red-500/10 text-red-400'
        : 'border-amber-500/35 bg-amber-500/10 text-amber-400'"
    >
      <div class="flex items-center gap-1.5 text-xs font-semibold">
        <AlertTriangle :size="13" class="shrink-0" />
        <span>{{ $t('downloads.health.warningsTitle', { count: healthWarnings.length }) }}</span>
      </div>
      <ul class="space-y-1 pl-5 list-disc text-xs opacity-90">
        <li v-for="(warn, idx) in healthWarnings" :key="idx">{{ warn }}</li>
      </ul>
    </div>
  </div>
</template>
