<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { StrmAutoStatus, StrmConfig } from '../composables/useCloud115Strm'
import Cloud115StrmPresetFields from './cloud115/Cloud115StrmPresetFields.vue'
import Cloud115StrmAutoExportSection from './cloud115/Cloud115StrmAutoExportSection.vue'

const props = defineProps<{
  open: boolean
  loaded: boolean
  busy: boolean
  error: string
  conflictHint?: string
  notice?: string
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
  const next = { ...props.config, ...partial }
  if (partial.enabled === false) {
    next.auto_export = false
  }
  emit('update:config', next)
}
</script>

<template>
  <div class="space-y-2 border-t border-[var(--v2-border)] pt-2">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="font-semibold">{{ t('settings.cloud115.strmTitle') }}</h4>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="busy" @click="emit('toggle')">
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
      v-else-if="open && !loaded && !busy && conflictHint"
      role="status"
      data-testid="cloud115-strm-conflict-hint"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3"
    >
      <div class="min-w-0 flex-1 space-y-0.5 break-words">
        <p class="font-medium text-amber-300">{{ conflictHint }}</p>
        <p class="text-[11px] text-[var(--v2-text-muted)]">{{ t('settings.cloud115.strmEnablePluginGuide') }}</p>
      </div>
      <button
        type="button"
        data-testid="cloud115-strm-retry"
        class="v2-btn v2-btn-sm shrink-0"
        :disabled="busy"
        @click="emit('retry')"
      >
        {{ t('settings.cloud115.strmRetry') }}
      </button>
    </div>

    <div
      v-else-if="open && !loaded && !busy"
      class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--v2-border)] p-3"
    >
      <span class="min-w-0 flex-1 break-words text-[var(--v2-error)]">{{ error || t('settings.cloud115.strmLoadFailed') }}</span>
      <button
        type="button"
        data-testid="cloud115-strm-retry"
        class="v2-btn v2-btn-sm shrink-0"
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
          class="w-3.5 h-3.5 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer"
          :disabled="busy"
          @change="patchConfig({ enabled: ($event.target as HTMLInputElement).checked })"
        />
        <span class="font-semibold">{{ t('settings.cloud115.strmEnable') }}</span>
      </label>

      <Cloud115StrmPresetFields :config="config" :busy="busy" :placeholder="placeholder" @patch="patchConfig" />

      <Cloud115StrmAutoExportSection :config="config" :busy="busy" :auto-status="autoStatus" @patch="patchConfig" />

      <div class="flex flex-wrap items-center gap-2">
        <button type="submit" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="busy">{{ t('settings.cloud115.strmSave') }}</button>
        <span v-if="notice" role="status" class="text-[11px] text-emerald-400 break-words">{{ notice }}</span>
        <span v-if="conflictHint" role="status" class="text-[11px] text-amber-300 break-words">{{ conflictHint }}</span>
        <span v-if="error" role="alert" class="text-[11px] text-[var(--v2-error)] break-words">{{ error }}</span>
      </div>
    </form>
  </div>
</template>
