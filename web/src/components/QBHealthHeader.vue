<script setup lang="ts">
import {
  Activity, AlertTriangle, ChevronDown, ChevronUp, RefreshCw, Search, ShieldAlert, Trash2, Wifi, WifiOff,
} from 'lucide-vue-next'
import type { QBHealthReport } from '../composables/useQBHealthPanel'

defineProps<{
  health: QBHealthReport | null
  healthLoading: boolean
  orphanLoading: boolean
  previewLoading: boolean
  cleanupExecuting: boolean
  detailsExpanded: boolean
  hasCriticalAlert: boolean
  hasWarningAlert: boolean
  connectionBadge: { online: boolean; cls: string; label: string }
  selectedOrphanCount: number
  formatTime: (iso: string) => string
}>()

const emit = defineEmits<{
  (e: 'fetch-health'): void
  (e: 'scan-orphans'): void
  (e: 'open-cleanup-preview'): void
  (e: 'toggle-details'): void
}>()
</script>

<template>
  <div class="px-3.5 py-2.5 sm:px-5 sm:py-3 flex flex-col lg:flex-row lg:items-center justify-between gap-2 sm:gap-3">
    <div class="flex items-center gap-2.5 sm:gap-3 min-w-0 flex-1">
      <div
        class="w-8 h-8 sm:w-9 sm:h-9 rounded-xl flex items-center justify-center shrink-0 border"
        :class="hasCriticalAlert
          ? 'bg-red-500/15 text-red-400 border-red-500/35'
          : (hasWarningAlert
            ? 'bg-amber-500/15 text-amber-400 border-amber-500/35'
            : 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25')"
      >
        <ShieldAlert v-if="hasCriticalAlert" :size="16" />
        <AlertTriangle v-else-if="hasWarningAlert" :size="16" />
        <Activity v-else :size="16" />
      </div>

      <div class="min-w-0 flex-1 space-y-0.5">
        <div class="flex items-center gap-1.5 sm:gap-2 min-w-0 flex-wrap">
          <h2 class="text-xs sm:text-sm font-bold text-[var(--v2-ink)] truncate">
            {{ $t('downloads.health.title') }}
          </h2>
          <span
            v-if="health"
            class="inline-flex items-center gap-1 px-1.5 sm:px-2 py-0.5 rounded-full border text-[10px] sm:text-[11px] font-semibold whitespace-nowrap shrink-0"
            :class="connectionBadge.cls"
          >
            <Wifi v-if="connectionBadge.online" :size="10" />
            <WifiOff v-else :size="10" />
            <span>{{ connectionBadge.label }}</span>
          </span>
          <span
            v-if="health && !detailsExpanded && health.disk?.source && health.disk.source !== 'none'"
            class="v2-pill font-mono tabular-nums text-[10px] sm:text-[11px] whitespace-nowrap shrink-0"
          >
            {{ health.disk.free_gb.toFixed(1) }} GB
          </span>
          <span v-if="health?.downloader && detailsExpanded" class="v2-pill font-mono tabular-nums text-[11px] whitespace-nowrap">
            {{ health.downloader }}<template v-if="health.version"> {{ health.version }}</template>
          </span>
          <span
            v-if="health && detailsExpanded && health.connection_status !== 'unsupported' && health.connected"
            class="v2-pill font-mono tabular-nums text-[11px] whitespace-nowrap"
            :class="health.dht_nodes < 10 ? 'border-amber-500/40 text-amber-400' : ''"
          >
            DHT {{ health.dht_nodes }}
          </span>
          <span
            v-if="health?.checked_at && detailsExpanded"
            class="text-[11px] font-mono tabular-nums text-[var(--v2-ink-subtle)] min-w-0 truncate"
          >
            {{ formatTime(health.checked_at) }}
          </span>
        </div>
        <p v-if="detailsExpanded" class="hidden sm:block text-xs text-[var(--v2-ink-muted)] truncate">
          {{ $t('downloads.health.subtitle') }}
        </p>
      </div>

      <button
        type="button"
        class="v2-btn v2-btn-ghost v2-btn-sm sm:hidden w-8 h-8 min-w-[32px] px-0 justify-center shrink-0"
        :aria-expanded="detailsExpanded"
        :aria-label="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
        :title="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
        @click="emit('toggle-details')"
      >
        <ChevronUp v-if="detailsExpanded" :size="15" />
        <ChevronDown v-else :size="15" />
      </button>
    </div>

    <div class="flex flex-nowrap sm:flex-wrap items-center gap-1.5 sm:gap-2 w-full lg:w-auto overflow-x-auto overscroll-x-contain touch-pan-x sm:overflow-visible shrink-0">
      <button
        type="button"
        class="v2-btn v2-btn-sm justify-center whitespace-nowrap shrink-0 px-2.5 text-[11px] sm:text-xs"
        :disabled="healthLoading"
        @click="emit('fetch-health')"
      >
        <RefreshCw :size="12" class="shrink-0" :class="{ 'animate-spin': healthLoading }" />
        <span>{{ $t('downloads.health.inspect') }}</span>
      </button>

      <button
        type="button"
        class="v2-btn v2-btn-sm justify-center whitespace-nowrap shrink-0 px-2.5 text-[11px] sm:text-xs"
        :disabled="orphanLoading"
        @click="emit('scan-orphans')"
      >
        <Search :size="12" class="shrink-0" :class="{ 'animate-pulse': orphanLoading }" />
        <span>{{ $t('downloads.orphans.scanBtn') }}</span>
      </button>

      <button
        type="button"
        class="v2-btn v2-btn-sm justify-center whitespace-nowrap shrink-0 px-2.5 text-[11px] sm:text-xs border-red-500/35 text-red-400 hover:bg-red-500/12 hover:border-red-500/50"
        :disabled="previewLoading || cleanupExecuting"
        @click="emit('open-cleanup-preview')"
      >
        <Trash2 :size="12" class="shrink-0" />
        <span>{{ $t('downloads.orphans.cleanupBtn') }}</span>
        <span v-if="selectedOrphanCount > 0" class="font-mono tabular-nums text-[10px] opacity-85">
          ({{ selectedOrphanCount }})
        </span>
      </button>

      <button
        type="button"
        class="hidden sm:inline-flex v2-btn v2-btn-ghost v2-btn-sm w-7 h-7 px-0 justify-center shrink-0"
        :aria-expanded="detailsExpanded"
        :aria-label="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
        :title="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
        @click="emit('toggle-details')"
      >
        <ChevronUp v-if="detailsExpanded" :size="14" />
        <ChevronDown v-else :size="14" />
      </button>
    </div>
  </div>
</template>
