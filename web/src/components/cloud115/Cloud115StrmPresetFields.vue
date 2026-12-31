<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { StrmConfig } from '../../composables/useCloud115Strm'

defineProps<{
  config: StrmConfig
  busy: boolean
  placeholder?: string
}>()

const emit = defineEmits<{
  (e: 'patch', partial: Partial<StrmConfig>): void
}>()

const { t } = useI18n()

function onTextField(field: 'base_prefix' | 'url_template' | 'strip_prefix' | 'output_dir', event: Event) {
  emit('patch', { [field]: (event.target as HTMLInputElement).value })
}

function onCheckboxField(field: 'url_encode' | 'overwrite', event: Event) {
  emit('patch', { [field]: (event.target as HTMLInputElement).checked })
}

function onPresetChange(event: Event) {
  const val = (event.target as HTMLSelectElement).value
  const preset: StrmConfig['preset'] = val === 'local_mount' || val === 'custom' ? val : 'openlist'
  emit('patch', { preset })
}
</script>

<template>
  <div class="block">
    <label for="cloud115-strm-preset" class="mb-1 block font-semibold">{{ t('settings.cloud115.strmPreset') }}</label>
    <select
      id="cloud115-strm-preset"
      :value="config.preset"
      class="v2-input v2-input-sm w-full"
      :disabled="busy"
      @change="onPresetChange"
    >
      <option value="local_mount">{{ t('settings.cloud115.strmPresetLocal') }}</option>
      <option value="openlist">{{ t('settings.cloud115.strmPresetOpenList') }}</option>
      <option value="custom">{{ t('settings.cloud115.strmPresetCustom') }}</option>
    </select>
  </div>

  <div v-if="config.preset !== 'custom'" class="block">
    <label for="cloud115-strm-base-prefix" class="mb-1 block font-semibold">
      {{ config.preset === 'local_mount' ? t('settings.cloud115.strmBasePrefixLocal') : t('settings.cloud115.strmBasePrefixOpenList') }}
    </label>
    <input
      id="cloud115-strm-base-prefix"
      :value="config.base_prefix"
      type="text"
      :placeholder="config.preset === 'local_mount' ? '/mnt/115' : 'http://127.0.0.1:5244/d/115'"
      :spellcheck="false"
      autocomplete="off"
      :disabled="busy"
      class="v2-input v2-input-sm w-full"
      @input="onTextField('base_prefix', $event)"
    />
  </div>
  <div v-else class="block">
    <label for="cloud115-strm-url-template" class="mb-1 block font-semibold">{{ t('settings.cloud115.strmTemplateLabel') }}</label>
    <input
      id="cloud115-strm-url-template"
      :value="config.url_template"
      type="text"
      placeholder="http://127.0.0.1:8095/redirect?pick_code={pick_code}"
      :spellcheck="false"
      autocomplete="off"
      :disabled="busy"
      class="v2-input v2-input-sm w-full"
      @input="onTextField('url_template', $event)"
    />
    <span class="mt-1 block text-[11px] text-[var(--v2-ink-muted)]">{{ t('settings.cloud115.strmTemplateHint') }}</span>
  </div>

  <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
    <div class="block">
      <label for="cloud115-strm-strip-prefix" class="mb-1 block font-semibold">{{ t('settings.cloud115.strmStripPrefix') }}</label>
      <input
        id="cloud115-strm-strip-prefix"
        :value="config.strip_prefix"
        type="text"
        :placeholder="placeholder ?? t('settings.cloud115.strmStripPrefixPlaceholder')"
        :spellcheck="false"
        autocomplete="off"
        :disabled="busy"
        class="v2-input v2-input-sm w-full"
        @input="onTextField('strip_prefix', $event)"
      />
    </div>
    <div class="block">
      <label for="cloud115-strm-output-dir" class="mb-1 block font-semibold">{{ t('settings.cloud115.strmOutputDir') }}</label>
      <input
        id="cloud115-strm-output-dir"
        :value="config.output_dir"
        type="text"
        placeholder=""
        :spellcheck="false"
        autocomplete="off"
        :disabled="busy"
        class="v2-input v2-input-sm w-full"
        @input="onTextField('output_dir', $event)"
      />
    </div>
  </div>

  <div class="flex flex-wrap gap-4">
    <label v-if="config.preset === 'openlist'" for="cloud115-strm-url-encode" class="flex items-center gap-1.5 cursor-pointer">
      <input
        id="cloud115-strm-url-encode"
        :checked="config.url_encode"
        type="checkbox"
        class="h-3.5 w-3.5 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer"
        :disabled="busy"
        @change="onCheckboxField('url_encode', $event)"
      />
      <span>{{ t('settings.cloud115.strmUrlEncode') }}</span>
    </label>
    <label for="cloud115-strm-overwrite" class="flex items-center gap-1.5 cursor-pointer">
      <input
        id="cloud115-strm-overwrite"
        :checked="config.overwrite"
        type="checkbox"
        class="h-3.5 w-3.5 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer"
        :disabled="busy"
        @change="onCheckboxField('overwrite', $event)"
      />
      <span>{{ t('settings.cloud115.strmOverwrite') }}</span>
    </label>
  </div>
</template>
