<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{
  pluginUrl?: string
  credentialLabel: string
  credentialRequired?: boolean
  config: { configured: boolean; source: 'environment' | 'stored' | 'none' } | null
  busy: boolean
  tokenInput: string
  official: boolean
}>()

const emit = defineEmits<{
  (e: 'update:tokenInput', value: string): void
  (e: 'retry-config'): void
  (e: 'save-token'): void
  (e: 'clear-token'): void
}>()

const { t, te } = useI18n()
const label = (value: string, official: boolean) => (official && te(value) ? t(value) : value)
const copy = (key: string) => t('settings.pluginPanel.' + key)
</script>

<template>
  <div class="space-y-2">
    <p v-if="pluginUrl" class="break-all [overflow-wrap:anywhere] text-[var(--v2-ink-muted)] font-mono">
      {{ t('settings.pluginPanel.credentialTarget', { url: pluginUrl }) }}
    </p>
    <p v-if="config" class="text-[var(--v2-ink-muted)]">{{ copy('source.' + config.source) }}</p>
    <button v-else-if="!busy" type="button" class="v2-btn v2-btn-sm" :disabled="busy" @click="emit('retry-config')">
      {{ copy('retryConfig') }}
    </button>
    <form v-if="config && config.source !== 'environment'" class="space-y-2" @submit.prevent="emit('save-token')">
      <label class="block">
        <span class="mb-1 block font-semibold">
          {{ label(credentialLabel, official) }}
          <span v-if="!credentialRequired" class="font-normal">{{ t('settings.pluginPanel.optional') }}</span>
        </span>
        <input
          :value="tokenInput"
          type="password"
          autocomplete="new-password"
          :spellcheck="false"
          :disabled="busy"
          class="v2-input v2-input-sm w-full"
          @input="emit('update:tokenInput', ($event.target as HTMLInputElement).value)"
        />
      </label>
      <div class="flex flex-wrap gap-2">
        <button type="submit" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="busy || !tokenInput.trim()">
          {{ copy('saveToken') }}
        </button>
        <button v-if="config.source === 'stored'" type="button" class="v2-btn v2-btn-sm" :disabled="busy" @click="emit('clear-token')">
          {{ copy('clearToken') }}
        </button>
      </div>
    </form>
  </div>
</template>
