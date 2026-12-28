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
          @change="patchConfig({ enabled: ($event.target as HTMLInputElement).checked })"
        />
        <span class="font-semibold">{{ t('settings.cloud115.strmEnable') }}</span>
      </label>

      <Cloud115StrmPresetFields :config="config" :busy="busy" :placeholder="placeholder" @patch="patchConfig" />

      <Cloud115StrmAutoExportSection :config="config" :busy="busy" :auto-status="autoStatus" @patch="patchConfig" />

      <div>
        <button type="submit" class="btn btn-primary btn-xs" :disabled="busy">{{ t('settings.cloud115.strmSave') }}</button>
      </div>
    </form>
  </div>
</template>
