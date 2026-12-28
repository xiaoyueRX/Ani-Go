<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { StrmAutoStatus, StrmConfig } from '../composables/useCloud115Strm'

const props = defineProps<{
  open: boolean
  loaded: boolean
  busy: boolean
  error: string
  config: StrmConfig
  autoStatus: StrmAutoStatus | null
  placeholder?: string
}>()

const emit = defineEmits<{
  (e: 'toggle'): void
  (e: 'retry'): void
  (e: 'save'): void
  (e: 'update:config', value: StrmConfig): void
}>()

const { t } = useI18n()

function patchConfig(partial: Partial<StrmConfig>) {
  emit('update:config', { ...props.config, ...partial })
}

function onTextField(field: 'base_prefix' | 'url_template' | 'strip_prefix' | 'output_dir', event: Event) {
  patchConfig({ [field]: (event.target as HTMLInputElement).value })
}

function onCheckboxField(
  field: 'enabled' | 'url_encode' | 'overwrite' | 'auto_export' | 'refresh_media_library',
  event: Event,
) {
  patchConfig({ [field]: (event.target as HTMLInputElement).checked })
}

function onPresetChange(event: Event) {
  const val = (event.target as HTMLSelectElement).value
  const preset: StrmConfig['preset'] = val === 'local_mount' || val === 'custom' ? val : 'openlist'
  patchConfig({ preset })
}

function onIntervalInput(event: Event) {
  const parsed = Number((event.target as HTMLInputElement).value)
  patchConfig({ auto_export_interval_minutes: Number.isFinite(parsed) ? parsed : 15 })
}
</script>

<template>
  <div class="space-y-2 border-t border-[var(--v2-border)] pt-2">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-semibold">{{ t('settings.cloud115.strmTitle') }}</h4>
      <button type="button" class="btn btn-outline btn-xs" :disabled="busy" @click="emit('toggle')">
        {{ t('settings.cloud115.strmToggle') }}
      </button>
    </div>

    <div
      v-if="open && busy && !loaded"
      data-testid="cloud115-strm-skeleton"
      class="v2-panel-muted animate-pulse space-y-2 rounded-lg p-3"
    >
      <div class="h-3.5 w-40 rounded bg-[var(--v2-surface-2)]"></div>
      <div class="h-8 w-full rounded bg-[var(--v2-surface-2)]"></div>
      <div class="h-8 w-3/4 rounded bg-[var(--v2-surface-2)]"></div>
    </div>

    <div
      v-else-if="open && !loaded && !busy"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--v2-border)] p-3"
    >
      <span class="min-w-0 flex-1 break-words text-error">{{ error || t('settings.cloud115.strmLoadFailed') }}</span>
      <button
        type="button"
        data-testid="cloud115-strm-retry"
        class="btn btn-outline btn-xs shrink-0"
        :disabled="busy"
        @click="emit('retry')"
      >
        {{ t('settings.cloud115.strmRetry') }}
      </button>
    </div>

    <form
      v-else-if="open"
      class="space-y-2 rounded-lg border border-[var(--v2-border)] p-3"
      @submit.prevent="emit('save')"
    >
      <label class="flex items-center gap-2 cursor-pointer">
        <input
          :checked="config.enabled"
          type="checkbox"
          class="checkbox checkbox-xs"
          :disabled="busy"
          @change="onCheckboxField('enabled', $event)"
        />
        <span class="font-semibold">{{ t('settings.cloud115.strmEnable') }}</span>
      </label>

      <label class="block">
        <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmPreset') }}</span>
        <select
          :value="config.preset"
          class="select select-bordered select-sm w-full"
          :disabled="busy"
          @change="onPresetChange"
        >
          <option value="local_mount">{{ t('settings.cloud115.strmPresetLocal') }}</option>
          <option value="openlist">{{ t('settings.cloud115.strmPresetOpenList') }}</option>
          <option value="custom">{{ t('settings.cloud115.strmPresetCustom') }}</option>
        </select>
      </label>

      <label v-if="config.preset !== 'custom'" class="block">
        <span class="mb-1 block font-semibold">
          {{ config.preset === 'local_mount' ? t('settings.cloud115.strmBasePrefixLocal') : t('settings.cloud115.strmBasePrefixOpenList') }}
        </span>
        <input
          :value="config.base_prefix"
          type="text"
          :placeholder="config.preset === 'local_mount' ? '/mnt/115' : 'http://127.0.0.1:5244/d/115'"
          :spellcheck="false"
          autocomplete="off"
          :disabled="busy"
          class="input input-bordered input-sm w-full"
          @input="onTextField('base_prefix', $event)"
        />
      </label>
      <label v-else class="block">
        <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmTemplateLabel') }}</span>
        <input
          :value="config.url_template"
          type="text"
          placeholder="http://127.0.0.1:8095/redirect?pick_code={pick_code}"
          :spellcheck="false"
          autocomplete="off"
          :disabled="busy"
          class="input input-bordered input-sm w-full"
          @input="onTextField('url_template', $event)"
        />
        <span class="mt-1 block text-[11px] text-[var(--v2-ink-muted)]">{{ t('settings.cloud115.strmTemplateHint') }}</span>
      </label>

      <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <label class="block">
          <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmStripPrefix') }}</span>
          <input
            :value="config.strip_prefix"
            type="text"
            :placeholder="placeholder ?? t('settings.cloud115.strmStripPrefixPlaceholder')"
            :spellcheck="false"
            autocomplete="off"
            :disabled="busy"
            class="input input-bordered input-sm w-full"
            @input="onTextField('strip_prefix', $event)"
          />
        </label>
        <label class="block">
          <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmOutputDir') }}</span>
          <input
            :value="config.output_dir"
            type="text"
            placeholder=""
            :spellcheck="false"
            autocomplete="off"
            :disabled="busy"
            class="input input-bordered input-sm w-full"
            @input="onTextField('output_dir', $event)"
          />
        </label>
      </div>

      <div class="flex flex-wrap gap-4">
        <label v-if="config.preset === 'openlist'" class="flex items-center gap-1.5 cursor-pointer">
          <input
            :checked="config.url_encode"
            type="checkbox"
            class="checkbox checkbox-xs"
            :disabled="busy"
            @change="onCheckboxField('url_encode', $event)"
          />
          <span>{{ t('settings.cloud115.strmUrlEncode') }}</span>
        </label>
        <label class="flex items-center gap-1.5 cursor-pointer">
          <input
            :checked="config.overwrite"
            type="checkbox"
            class="checkbox checkbox-xs"
            :disabled="busy"
            @change="onCheckboxField('overwrite', $event)"
          />
          <span>{{ t('settings.cloud115.strmOverwrite') }}</span>
        </label>
      </div>

      <div class="space-y-2 border-t border-[var(--v2-border)] pt-2">
        <label class="flex items-center gap-1.5 cursor-pointer">
          <input
            :checked="config.auto_export"
            type="checkbox"
            class="checkbox checkbox-xs"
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
            class="input input-bordered input-sm w-full"
            @input="onIntervalInput"
          />
        </label>
        <label class="flex items-center gap-1.5 cursor-pointer">
          <input
            :checked="config.refresh_media_library"
            type="checkbox"
            class="checkbox checkbox-xs"
            :disabled="busy || !config.enabled"
            @change="onCheckboxField('refresh_media_library', $event)"
          />
          <span>{{ t('settings.cloud115.strmRefreshMediaLibrary') }}</span>
        </label>
      </div>

      <div
        v-if="autoStatus && (autoStatus.last_run_at || autoStatus.exported_tasks > 0 || autoStatus.failed_tasks > 0)"
        class="space-y-0.5 rounded bg-base-200/60 p-2 text-[11px] text-[var(--v2-ink-muted)]"
      >
        <div class="font-semibold text-[var(--v2-ink)]">{{ t('settings.cloud115.strmAutoStatusTitle') }}</div>
        <div v-if="autoStatus.last_run_at">{{ t('settings.cloud115.strmAutoLastRun', { time: autoStatus.last_run_at }) }}</div>
        <div>
          {{ t('settings.cloud115.strmAutoExportedCount', { tasks: autoStatus.exported_tasks, total: autoStatus.total_exported }) }}
          <span v-if="autoStatus.failed_tasks > 0"> · {{ t('settings.cloud115.strmAutoFailedCount', { count: autoStatus.failed_tasks }) }}</span>
        </div>
        <div v-if="autoStatus.last_refreshed" class="text-success">{{ t('settings.cloud115.strmAutoRefreshed') }}</div>
        <div v-if="autoStatus.last_refresh_error" class="text-error">{{ t('settings.cloud115.strmAutoRefreshError', { error: autoStatus.last_refresh_error }) }}</div>
        <div v-if="autoStatus.last_error" class="text-error break-all">{{ autoStatus.last_error }}</div>
      </div>

      <div>
        <button type="submit" class="btn btn-primary btn-xs" :disabled="busy">{{ t('settings.cloud115.strmSave') }}</button>
      </div>
    </form>
  </div>
</template>
