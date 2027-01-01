<script setup lang="ts">
import type { Component } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  type CacheLayerStats,
  formatBytes,
  isLowHitRate,
  progressBarClass,
} from './cacheStatsFormat'

const { t } = useI18n()

defineProps<{
  layerKey: string
  icon: Component
  data: CacheLayerStats
}>()
</script>

<template>
  <div
    class="v2-panel-muted p-4 space-y-3 min-w-0"
    :data-testid="`cache-layer-${layerKey}`"
  >
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-2 min-w-0">
        <component :is="icon" :size="15" class="text-[var(--v2-accent)] shrink-0" />
        <span class="text-xs font-semibold text-[var(--v2-ink)] truncate">
          {{ t(`cacheStats.layers.${layerKey}`) }}
        </span>
      </div>
      <div class="flex items-center gap-1.5 shrink-0">
        <span
          v-if="isLowHitRate(data)"
          data-testid="cache-low-hit-badge"
          class="rounded-full border border-red-500/35 bg-red-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-red-400"
        >
          {{ t('cacheStats.lowHitRate') }}
        </span>
        <span class="font-mono text-xs font-bold text-[var(--v2-ink)]">
          {{ data.hit_rate.toFixed(1) }}%
        </span>
      </div>
    </div>

    <div class="h-2 w-full rounded-full bg-[var(--v2-surface-2)] overflow-hidden">
      <div
        class="h-full rounded-full transition-all duration-300"
        :class="progressBarClass(data)"
        :style="{ width: `${Math.min(100, Math.max(0, data.hit_rate))}%` }"
      ></div>
    </div>

    <div class="grid grid-cols-2 gap-x-3 gap-y-1.5 text-[11px]">
      <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
        <span>{{ t('cacheStats.hits') }}</span>
        <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ data.hits }}</span>
      </div>
      <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
        <span>{{ t('cacheStats.misses') }}</span>
        <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ data.misses }}</span>
      </div>
      <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
        <span>{{ t('cacheStats.entries') }}</span>
        <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ data.entry_count }}</span>
      </div>
      <div class="flex items-center justify-between text-[var(--v2-ink-muted)]">
        <span>{{ layerKey === 'parser' ? t('cacheStats.errors') : t('cacheStats.notModified') }}</span>
        <span
          class="font-mono font-semibold"
          :class="layerKey === 'parser' && data.errors > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'"
        >
          {{ layerKey === 'parser' ? data.errors : data.not_modified }}
        </span>
      </div>
      <div
        v-if="layerKey === 'parser'"
        data-testid="cache-parser-layers"
        class="col-span-2 mt-0.5 pt-1.5 border-t border-[var(--v2-border)] space-y-1 text-[10px]"
      >
        <div class="flex items-center justify-between gap-2 text-[var(--v2-ink-muted)]">
          <span>{{ t('cacheStats.l1Label') }}</span>
          <span class="font-mono text-[var(--v2-ink)]">
            {{ data.l1_hits ?? 0 }}/{{ data.l1_misses ?? 0 }} ({{ (data.l1_hit_rate ?? 0).toFixed(1) }}%) · {{ t('cacheStats.entriesShort', { count: data.mem_entries ?? 0 }) }}
          </span>
        </div>
        <div class="flex items-center justify-between gap-2 text-[var(--v2-ink-muted)]">
          <span>{{ t('cacheStats.l2Label') }}</span>
          <span class="font-mono text-[var(--v2-ink)]">
            {{ data.db_hits ?? 0 }}/{{ data.db_misses ?? 0 }} ({{ (data.db_hit_rate ?? 0).toFixed(1) }}%) · {{ t('cacheStats.entriesShort', { count: data.db_entries ?? 0 }) }}
          </span>
        </div>
      </div>
      <div
        v-if="(data.stale_hits ?? 0) > 0"
        data-testid="cache-stale-hits"
        class="col-span-2 flex items-center justify-between text-[var(--v2-ink-muted)]"
      >
        <span>{{ t('cacheStats.staleHits') }}</span>
        <span class="font-mono font-semibold text-amber-400">{{ data.stale_hits }}</span>
      </div>
      <div
        v-if="data.disk_bytes > 0"
        class="col-span-2 flex items-center justify-between pt-1 border-t border-[var(--v2-border)] text-[var(--v2-ink-muted)]"
      >
        <span>{{ t('cacheStats.diskSize') }}</span>
        <span class="font-mono font-semibold text-[var(--v2-ink)]">{{ formatBytes(data.disk_bytes) }}</span>
      </div>
    </div>
  </div>
</template>
