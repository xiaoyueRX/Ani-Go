<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { StrmAutoStatus, StrmConfig } from '../../composables/useCloud115Strm'

defineProps<{
  config: StrmConfig
  busy: boolean
  autoStatus: StrmAutoStatus | null
}>()

const emit = defineEmits<{
  (e: 'patch', partial: Partial<StrmConfig>): void
}>()

const { t } = useI18n()

function onCheckboxField(field: 'auto_export' | 'refresh_media_library', event: Event) {
  emit('patch', { [field]: (event.target as HTMLInputElement).checked })
}

function onIntervalInput(event: Event) {
  const parsed = Number((event.target as HTMLInputElement).value)
  emit('patch', { auto_export_interval_minutes: Number.isFinite(parsed) ? parsed : 15 })
}
</script>

<template>
  <div class="space-y-2 border-t border-[var(--v2-border)] pt-2">
    <label class="flex items-center gap-1.5 cursor-pointer">
      <input
        :checked="config.auto_export"
        type="checkbox"
        class="h-3.5 w-3.5 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer"
        :disabled="busy || !config.enabled"
        @change="onCheckboxField('auto_export', $event)"
      />
      <span>{{ t('settings.cloud115.strmAutoExport') }}</span>
    </label>
    <label v-if="config.auto_export" class="block max-w-xs">
      <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmAutoExportInterval') }}</span>
      <input
        :value="config.auto_export_interval_minutes"
        type="number"
        min="5"
        step="1"
        :disabled="busy"
        class="v2-input v2-input-sm w-full"
        @input="onIntervalInput"
      />
    </label>
    <label class="flex items-center gap-1.5 cursor-pointer">
      <input
        :checked="config.refresh_media_library"
        type="checkbox"
        class="h-3.5 w-3.5 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer"
        :disabled="busy || !config.enabled"
        @change="onCheckboxField('refresh_media_library', $event)"
      />
      <span>{{ t('settings.cloud115.strmRefreshMediaLibrary') }}</span>
    </label>
  </div>

  <div
    v-if="autoStatus && (autoStatus.last_run_at || autoStatus.exported_tasks > 0 || autoStatus.failed_tasks > 0 || autoStatus.retry_exhausted > 0)"
    class="space-y-0.5 rounded bg-[var(--v2-surface-2)]/60 p-2 text-[11px] text-[var(--v2-ink-muted)]"
  >
    <div class="font-semibold text-[var(--v2-ink)]">{{ t('settings.cloud115.strmAutoStatusTitle') }}</div>
    <div v-if="autoStatus.last_run_at">{{ t('settings.cloud115.strmAutoLastRun', { time: autoStatus.last_run_at }) }}</div>
    <div>
      {{ t('settings.cloud115.strmAutoExportedCount', { tasks: autoStatus.exported_tasks, total: autoStatus.total_exported }) }}
      <span v-if="autoStatus.failed_tasks > 0"> · {{ t('settings.cloud115.strmAutoFailedCount', { count: autoStatus.failed_tasks }) }}</span>
      <span v-if="autoStatus.retry_exhausted > 0" data-testid="strm-auto-retry-exhausted"> · {{ t('settings.cloud115.strmAutoRetryExhausted', { count: autoStatus.retry_exhausted }) }}</span>
    </div>
    <div v-if="autoStatus.last_refreshed" class="text-emerald-400">{{ t('settings.cloud115.strmAutoRefreshed') }}</div>
    <div v-if="autoStatus.last_refresh_error" class="text-red-400">{{ t('settings.cloud115.strmAutoRefreshError', { error: autoStatus.last_refresh_error }) }}</div>
    <div v-if="autoStatus.last_error" class="text-red-400 break-words">{{ autoStatus.last_error }}</div>
  </div>
</template>
