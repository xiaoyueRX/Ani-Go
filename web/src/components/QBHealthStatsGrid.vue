<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, HardDrive } from 'lucide-vue-next'
import type { QBHealthReport, TorrentStats } from '../composables/useQBHealthPanel'
import { isAlertStateKey } from '../composables/useQBHealthPanel'
import QBHealthMetricTile from './QBHealthMetricTile.vue'

const { t } = useI18n()

const props = defineProps<{
  health: QBHealthReport
  healthStats: TorrentStats
  stalledDLCount: number
  clientErrorCount: number
  diskBadgeClass: string
  stateBreakdown: [string, number][]
  healthWarnings: string[]
  hasCriticalAlert: boolean
}>()

const isListDegraded = computed(() => Boolean(props.health.list_degraded) || (props.health.cooldown_remaining_sec ?? 0) > 0)
const cooldownSec = computed(() => Math.max(0, Math.round(props.health.cooldown_remaining_sec ?? 0)))

const tiles = computed(() => [
  {
    key: 'active', label: t('downloads.health.stats.active'),
    value: isListDegraded.value ? '--' : props.healthStats.active,
    subtext: isListDegraded.value ? '' : `/ ${props.healthStats.total}`,
    valueClass: !isListDegraded.value && props.healthStats.active > 0 ? 'text-emerald-400' : 'text-[var(--v2-ink)]',
  },
  {
    key: 'stalled', label: t('downloads.health.stats.stalled'),
    value: isListDegraded.value ? '--' : props.healthStats.stalled, subtext: !isListDegraded.value && props.stalledDLCount > 0 ? `stalledDL ${props.stalledDLCount}` : '',
    cardClass: !isListDegraded.value && props.healthStats.stalled > 0 ? 'border-amber-500/40 bg-amber-500/12 text-amber-400' : '',
    labelClass: !isListDegraded.value && props.healthStats.stalled > 0 ? 'text-amber-400 font-semibold' : '',
    valueClass: !isListDegraded.value && props.healthStats.stalled > 0 ? 'text-amber-400' : 'text-[var(--v2-ink)]',
    subtextClass: 'font-semibold text-amber-400',
  },
  {
    key: 'missing', label: t('downloads.health.stats.missingFiles'),
    value: isListDegraded.value ? '--' : props.healthStats.missing_files, subtext: !isListDegraded.value && props.healthStats.missing_files > 0 ? 'missingFiles' : '',
    cardClass: !isListDegraded.value && props.healthStats.missing_files > 0 ? 'border-red-500/50 bg-red-500/15 text-red-400' : '',
    labelClass: !isListDegraded.value && props.healthStats.missing_files > 0 ? 'text-red-400 font-semibold' : '',
    valueClass: !isListDegraded.value && props.healthStats.missing_files > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]',
    subtextClass: 'font-semibold text-red-400',
  },
  {
    key: 'error', label: t('downloads.health.stats.clientError'),
    value: isListDegraded.value ? '--' : props.clientErrorCount,
    subtext: !isListDegraded.value && props.healthStats.checking > 0 ? `${t('downloads.status.checking')} ${props.healthStats.checking}` : '',
    cardClass: !isListDegraded.value && props.clientErrorCount > 0 ? 'border-red-500/45 bg-red-500/12 text-red-400' : '',
    labelClass: !isListDegraded.value && props.clientErrorCount > 0 ? 'text-red-400 font-semibold' : '',
    valueClass: !isListDegraded.value && props.clientErrorCount > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]',
    subtextClass: 'text-sky-400',
  },
  {
    key: 'paused', label: t('downloads.health.stats.paused'), value: isListDegraded.value ? '--' : props.healthStats.paused,
    subtext: !isListDegraded.value && props.healthStats.stalled_upload > 0 ? `stalledUP ${props.healthStats.stalled_upload}` : '',
  },
  {
    key: 'disk', label: t('downloads.health.stats.diskFree'),
    value: props.health.disk?.source && props.health.disk.source !== 'none' ? `${props.health.disk.free_gb.toFixed(1)} GB` : '--',
    subtext: props.health.disk?.used_percent ? `${Math.round(props.health.disk.used_percent)}%` : '',
    cardClass: props.diskBadgeClass, labelClass: '', valueClass: '', subtextClass: 'opacity-80 shrink-0',
    title: props.health.disk?.message || props.health.disk?.path || '', icon: HardDrive,
  },
])
</script>

<template>
  <div class="px-3.5 sm:px-5 pb-3.5 pt-2.5 border-t border-[var(--v2-border)] space-y-2.5">
    <div v-if="isListDegraded" role="status" data-testid="qb-list-degraded-banner" class="rounded-xl border border-amber-500/40 bg-amber-500/10 text-amber-400 px-3 py-2 text-xs flex items-start sm:items-center gap-2">
      <AlertTriangle :size="14" class="shrink-0 mt-0.5 sm:mt-0" />
      <span class="min-w-0 break-words leading-relaxed">{{ cooldownSec > 0 ? $t('downloads.health.listDegradedWithCooldown', { sec: cooldownSec }) : $t('downloads.health.listDegraded') }}</span>
    </div>

    <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2">
      <QBHealthMetricTile
        v-for="tile in tiles"
        :key="tile.key"
        :label="tile.label" :value="tile.value" :subtext="tile.subtext"
        :card-class="tile.cardClass" :label-class="tile.labelClass" :value-class="tile.valueClass"
        :subtext-class="tile.subtextClass" :title="tile.title" :icon="tile.icon"
      />
    </div>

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
