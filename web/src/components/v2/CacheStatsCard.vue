<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Database,
  HardDrive,
  Image,
  CalendarClock,
  RefreshCw,
  AlertCircle,
  Globe,
  ShieldAlert,
  ShieldCheck,
  Clock,
} from 'lucide-vue-next'
import request from '../../utils/request'

interface CacheLayerStats {
  hits: number
  misses: number
  not_modified: number
  errors: number
  stale_hits?: number
  hit_rate: number
  disk_bytes: number
  entry_count: number
}

interface SourceHealthStats {
  animetosho_cooldown_active: boolean
  animetosho_cooldown_remaining_sec: number
  animetosho_cooldown_skipped: number
}

interface SystemCacheStatsResponse {
  image_proxy: CacheLayerStats
  schedule: CacheLayerStats
  parser: CacheLayerStats
  mikan_source?: CacheLayerStats
  source_health?: SourceHealthStats
  uptime_seconds?: number
  disk_total_bytes: number
  updated_at: string
}

const { t, locale } = useI18n()

const loading = ref(false)
const error = ref('')
const stats = ref<SystemCacheStatsResponse | null>(null)

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let idx = 0
  let val = bytes
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
}

function formatUptime(seconds?: number): string {
  if (typeof seconds !== 'number' || !Number.isFinite(seconds) || seconds < 0) return ''
  const total = Math.floor(seconds)
  const days = Math.floor(total / 86400)
  const hours = Math.floor((total % 86400) / 3600)
  const mins = Math.floor((total % 3600) / 60)
  const secs = total % 60
  if (days > 0) return `${days}d ${hours}h ${mins}m`
  if (hours > 0) return `${hours}h ${mins}m`
  if (mins > 0) return `${mins}m ${secs}s`
  return `${secs}s`
}

function isLowHitRate(layer: CacheLayerStats): boolean {
  return layer.hits + layer.misses >= 20 && layer.hit_rate < 35
}

function progressBarClass(layer: CacheLayerStats): string {
  if (isLowHitRate(layer)) return 'bg-red-500/80'
  if (layer.hit_rate >= 70) return 'bg-emerald-500'
  if (layer.hit_rate >= 35) return 'bg-amber-500'
  return 'bg-[var(--v2-accent)]'
}

const layers = computed(() => {
  if (!stats.value) return []
  const list = [
    { key: 'image_proxy', icon: Image, data: stats.value.image_proxy },
    { key: 'schedule', icon: CalendarClock, data: stats.value.schedule },
    { key: 'parser', icon: Database, data: stats.value.parser },
  ]
  if (stats.value.mikan_source) {
    list.push({ key: 'mikan_source', icon: Globe, data: stats.value.mikan_source })
  }
  return list
})

const gridClass = computed(() =>
  layers.value.length >= 4
    ? 'grid-cols-1 sm:grid-cols-2 xl:grid-cols-4'
    : 'grid-cols-1 md:grid-cols-3'
)

const hasAnyActivity = computed(() => {
  if (!stats.value) return false
  return layers.value.some(
    (l) => l.data.hits > 0 || l.data.misses > 0 || l.data.entry_count > 0 || l.data.disk_bytes > 0
  )
})

const uptimeLabel = computed(() => formatUptime(stats.value?.uptime_seconds))

const updatedLabel = computed(() => {
  if (!stats.value?.updated_at) return ''
  try {
    return t('cacheStats.updatedAt', {
      time: new Date(stats.value.updated_at).toLocaleTimeString(locale.value),
    })
  } catch {
    return ''
  }
})

async function fetchStats() {
  loading.value = true
  error.value = ''
  try {
    const res = await request.get<SystemCacheStatsResponse>('/system/cache-stats')
    stats.value = res.data
  } catch (e: any) {
    error.value = e?.response?.data?.error || e?.message || 'HTTP Error'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  fetchStats()
})

defineExpose({ fetchStats, stats, loading, error })
</script>

<template>
  <section class="v2-panel p-5 sm:p-6 space-y-4" data-testid="cache-stats-card">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="min-w-0">
        <h3 class="text-sm font-bold flex flex-wrap items-center gap-2 text-[var(--v2-ink)]">
          <HardDrive :size="16" class="text-[var(--v2-accent)] shrink-0" />
          <span class="min-w-0 truncate">{{ t('cacheStats.title') }}</span>
          <span v-if="stats" class="v2-pill font-mono text-[10px]">
            {{ t('cacheStats.totalDisk') }}: {{ formatBytes(stats.disk_total_bytes) }}
          </span>
          <span
            v-if="stats && uptimeLabel"
            data-testid="cache-stats-uptime"
            class="v2-pill font-mono text-[10px] inline-flex items-center gap-1"
          >
            <Clock :size="11" class="shrink-0" />
            <span>{{ t('cacheStats.uptime') }}: {{ uptimeLabel }}</span>
          </span>
        </h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('cacheStats.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <span
          v-if="updatedLabel"
          data-testid="cache-stats-updated"
          class="text-[11px] font-mono text-[var(--v2-ink-subtle)] inline min-w-0 truncate"
        >
          {{ updatedLabel }}
        </span>
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="loading"
          data-testid="cache-stats-refresh"
          @click="fetchStats"
        >
          <RefreshCw :size="13" :class="{ 'animate-spin': loading }" />
          <span>{{ loading ? t('cacheStats.refreshing') : t('cacheStats.refresh') }}</span>
        </button>
      </div>
    </div>

    <div
      v-if="stats?.source_health"
      data-testid="cache-stats-source-health"
      class="flex flex-wrap items-center gap-2"
    >
      <span
        v-if="stats.source_health.animetosho_cooldown_active"
        data-testid="cache-stats-cooldown-active"
        class="inline-flex items-center gap-1.5 rounded-full border border-amber-500/35 bg-amber-500/15 px-3 py-1 text-[11px] font-medium text-amber-400"
      >
        <ShieldAlert :size="13" class="shrink-0" />
        <span class="min-w-0 break-words">
          {{
            t('cacheStats.sourceHealthActive', {
              sec: stats.source_health.animetosho_cooldown_remaining_sec,
              skipped: stats.source_health.animetosho_cooldown_skipped,
            })
          }}
        </span>
      </span>
      <span
        v-else
        data-testid="cache-stats-cooldown-idle"
        class="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-3 py-1 text-[11px] font-medium text-emerald-400"
      >
        <ShieldCheck :size="13" class="shrink-0" />
        <span class="min-w-0 break-words">
          {{
            t('cacheStats.sourceHealthIdle', {
              skipped: stats.source_health.animetosho_cooldown_skipped,
            })
          }}
        </span>
      </span>
    </div>

    <div
      v-if="error"
      role="alert"
      data-testid="cache-stats-error"
      class="rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 px-3.5 py-2.5 text-xs flex items-center gap-2"
    >
      <AlertCircle :size="15" class="shrink-0" />
      <span class="break-all">{{ t('cacheStats.loadError', { error }) }}</span>
    </div>

    <div
      v-if="loading && !stats"
      class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-3"
      data-testid="cache-stats-skeleton"
    >
      <div v-for="i in 4" :key="i" class="v2-panel-muted p-4 space-y-3 animate-pulse">
        <div class="h-4 w-28 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-2 w-full rounded-full bg-[var(--v2-surface-2)]"></div>
        <div class="grid grid-cols-2 gap-2">
          <div class="h-3 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3 rounded bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>
    </div>

    <div
      v-else-if="stats && !hasAnyActivity"
      data-testid="cache-stats-empty"
      class="v2-panel-muted p-6 text-center text-xs text-[var(--v2-ink-muted)]"
    >
      {{ t('cacheStats.empty') }}
    </div>

    <div v-else-if="stats" class="grid gap-3" :class="gridClass">
      <div
        v-for="layer in layers"
        :key="layer.key"
        class="v2-panel-muted p-4 space-y-3 min-w-0"
        :data-testid="`cache-layer-${layer.key}`"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2 min-w-0">
            <component :is="layer.icon" :size="15" class="text-[var(--v2-accent)] shrink-0" />
            <span class="text-xs font-semibold text-[var(--v2-ink)] truncate">
              {{ t(`cacheStats.layers.${layer.key}`) }}
            </span>
          </div>
          <div class="flex items-center gap-1.5 shrink-0">
            <span
              v-if="isLowHitRate(layer.data)"
              data-testid="cache-low-hit-badge"
              class="rounded-full border border-red-500/35 bg-red-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-red-400"
            >
              {{ t('cacheStats.lowHitRate') }}
            </span>
            <span class="font-mono text-xs font-bold text-[var(--v2-ink)]">
              {{ layer.data.hit_rate.toFixed(1) }}%
            </span>
          </div>
        </div>

        <div class="h-2 w-full rounded-full bg-[var(--v2-surface-2)] overflow-hidden">
          <div
            class="h-full rounded-full transition-all duration-300"
            :class="progressBarClass(layer.data)"
            :style="{ width: `${Math.min(100, Math.max(0, layer.data.hit_rate))}%` }"
          ></div>
        </div>

        <div class="grid grid-cols-2 gap-x-3 gap-y-1.5 text-[11px]">
          <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
            <span>{{ t('cacheStats.hits') }}</span>
            <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ layer.data.hits }}</span>
          </div>
          <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
            <span>{{ t('cacheStats.misses') }}</span>
            <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ layer.data.misses }}</span>
          </div>
          <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
            <span>{{ t('cacheStats.entries') }}</span>
            <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ layer.data.entry_count }}</span>
          </div>
          <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
            <span>{{ layer.key === 'parser' ? t('cacheStats.errors') : t('cacheStats.notModified') }}</span>
            <span
              class="font-mono font-semibold"
              :class="layer.key === 'parser' && layer.data.errors > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'"
            >
              {{ layer.key === 'parser' ? layer.data.errors : layer.data.not_modified }}
            </span>
          </div>
          <div
            v-if="(layer.data.stale_hits ?? 0) > 0"
            data-testid="cache-stale-hits"
            class="col-span-2 flex items-center justify-between text-[var(--v2-ink-muted)]"
          >
            <span>{{ t('cacheStats.staleHits') }}</span>
            <span class="font-mono font-semibold text-amber-400">{{ layer.data.stale_hits }}</span>
          </div>
          <div v-if="layer.data.disk_bytes > 0" class="col-span-2 flex items-center justify-between pt-1 border-t border-[var(--v2-border)] text-[var(--v2-ink-muted)]">
            <span>{{ t('cacheStats.diskSize') }}</span>
            <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ formatBytes(layer.data.disk_bytes) }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
