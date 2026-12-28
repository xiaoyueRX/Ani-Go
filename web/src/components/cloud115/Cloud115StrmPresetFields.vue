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
</template>
