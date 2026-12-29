<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Clock, HardDrive, RefreshCw } from 'lucide-vue-next'
import { formatBytes } from './cacheStatsFormat'

defineProps<{
  hasStats: boolean
  diskTotalBytes?: number
  uptimeLabel: string
  updatedLabel: string
  loading: boolean
}>()

const emit = defineEmits<{
  (e: 'refresh'): void
}>()

const { t } = useI18n()
</script>

<template>
  <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-3">
    <div class="min-w-0 space-y-1.5">
      <div class="flex items-center gap-2 min-w-0">
        <HardDrive :size="16" class="text-[var(--v2-accent)] shrink-0" />
        <h3 class="text-sm font-bold text-[var(--v2-ink)] truncate">
          {{ t('cacheStats.title') }}
        </h3>
      </div>
      <div v-if="hasStats" class="flex flex-wrap items-center gap-1.5">
        <span class="v2-pill font-mono text-[10px] whitespace-nowrap">
          {{ t('cacheStats.totalDisk') }}: {{ formatBytes(diskTotalBytes || 0) }}
        </span>
        <span
          v-if="uptimeLabel"
          data-testid="cache-stats-uptime"
          class="v2-pill font-mono text-[10px] inline-flex items-center gap-1 whitespace-nowrap"
        >
          <Clock :size="11" class="shrink-0" />
          <span>{{ t('cacheStats.uptime') }}: {{ uptimeLabel }}</span>
        </span>
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('cacheStats.subtitle') }}</p>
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
        @click="emit('refresh')"
      >
        <RefreshCw :size="13" :class="{ 'animate-spin': loading }" />
        <span>{{ loading ? t('cacheStats.refreshing') : t('cacheStats.refresh') }}</span>
      </button>
    </div>
  </div>
</template>
