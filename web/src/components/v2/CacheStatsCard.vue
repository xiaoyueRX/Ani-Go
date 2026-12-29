<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Database, Image, CalendarClock, AlertCircle, Globe } from 'lucide-vue-next'
import request from '../../utils/request'
import { type SystemCacheStatsResponse, formatUptime } from './cacheStatsFormat'
import CacheStatsHeader from './CacheStatsHeader.vue'
import CacheSourceHealthBadge from './CacheSourceHealthBadge.vue'
import CacheLayerCard from './CacheLayerCard.vue'

const { t, locale } = useI18n()

const loading = ref(false)
const error = ref('')
const stats = ref<SystemCacheStatsResponse | null>(null)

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

const skeletonCount = computed(() => (layers.value.length === 3 ? 3 : 4))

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
    <CacheStatsHeader
      :has-stats="!!stats"
      :disk-total-bytes="stats?.disk_total_bytes"
      :uptime-label="uptimeLabel"
      :updated-label="updatedLabel"
      :loading="loading"
      @refresh="fetchStats"
    />

    <CacheSourceHealthBadge
      v-if="stats?.source_health"
      :source-health="stats.source_health"
    />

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
      <div v-for="i in skeletonCount" :key="i" class="v2-panel-muted p-4 space-y-3 animate-pulse">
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
      <CacheLayerCard
        v-for="layer in layers"
        :key="layer.key"
        :layer-key="layer.key"
        :icon="layer.icon"
        :data="layer.data"
      />
    </div>
  </section>
</template>
