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
        <div class="flex flex-wrap items-center gap-2 min-w-0">
          <h2 class="text-sm font-bold text-[var(--v2-ink)]">
            {{ $t('downloads.health.title') }}
          </h2>
          <span
            v-if="health"
            class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[11px] font-mono font-semibold whitespace-nowrap"
            :class="connectionBadge.cls"
          >
            <Wifi v-if="connectionBadge.online" :size="11" />
            <WifiOff v-else :size="11" />
            <span>{{ connectionBadge.label }}</span>
          </span>
          <span v-if="health?.downloader" class="v2-pill font-mono text-[11px] whitespace-nowrap">
            {{ health.downloader }}<template v-if="health.version"> {{ health.version }}</template>
          </span>
          <span
            v-if="health && health.connection_status !== 'unsupported' && health.connected"
            class="v2-pill font-mono text-[11px] whitespace-nowrap"
            :class="health.dht_nodes < 10 ? 'border-amber-500/40 text-amber-400' : ''"
          >
            DHT {{ health.dht_nodes }}
          </span>
          <span
            v-if="health?.checked_at"
            class="text-[11px] font-mono text-[var(--v2-ink-subtle)] min-w-0 truncate"
          >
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
        @click="emit('fetch-health')"
      >
        <RefreshCw :size="12" :class="{ 'animate-spin': healthLoading }" />
        <span class="truncate">{{ $t('downloads.health.inspect') }}</span>
      </button>

      <button
        type="button"
        class="v2-btn v2-btn-sm justify-center"
        :disabled="orphanLoading"
        @click="emit('scan-orphans')"
      >
        <Search :size="12" :class="{ 'animate-pulse': orphanLoading }" />
        <span class="truncate">{{ $t('downloads.orphans.scanBtn') }}</span>
      </button>

      <button
        type="button"
        class="v2-btn v2-btn-sm justify-center border-red-500/35 text-red-400 hover:bg-red-500/12 hover:border-red-500/50 col-span-2 sm:col-span-1"
        :disabled="previewLoading || cleanupExecuting"
        @click="emit('open-cleanup-preview')"
      >
        <Trash2 :size="12" />
        <span class="truncate">{{ $t('downloads.orphans.cleanupBtn') }}</span>
        <span v-if="selectedOrphanCount > 0" class="font-mono text-[10px] opacity-85">
          ({{ selectedOrphanCount }})
        </span>
      </button>

      <button
        type="button"
        class="v2-btn v2-btn-ghost v2-btn-sm w-full sm:w-7 h-8 sm:h-7 px-2.5 sm:px-0 col-span-2 sm:col-span-1 justify-center gap-1"
        :aria-expanded="detailsExpanded"
        :title="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
        @click="emit('toggle-details')"
      >
        <ChevronUp v-if="detailsExpanded" :size="14" />
        <ChevronDown v-else :size="14" />
        <span class="sm:hidden text-xs">
          {{ detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand') }}
        </span>
      </button>
    </div>
  </div>
</template>
