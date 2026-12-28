<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Check, RefreshCw, RotateCcw, SlidersHorizontal } from 'lucide-vue-next'

defineProps<{
  enabled: boolean
  dryRun: boolean
  savingConfig: boolean
  loadingConfig: boolean
  configSaved: boolean
}>()

const emit = defineEmits<{
  (e: 'reset'): void
  (e: 'save'): void
}>()

const { t } = useI18n()
</script>

<template>
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
    <div class="min-w-0">
      <div class="flex items-center gap-2 flex-wrap">
        <SlidersHorizontal :size="16" class="text-[var(--v2-accent)] shrink-0" />
        <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.title') }}</h3>
        <span
          class="v2-pill text-[10px] font-semibold"
          :class="enabled ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'"
        >
          {{ enabled ? t('settings.washTab.statusEnabled') : t('settings.washTab.statusDisabled') }}
        </span>
        <span v-if="dryRun" class="v2-pill text-[10px] font-semibold text-purple-300">
          {{ t('settings.washTab.dryRunBadge') }}
        </span>
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.desc') }}</p>
    </div>

    <div class="flex flex-wrap items-center gap-2 shrink-0">
      <button
        type="button"
        class="v2-btn v2-btn-ghost v2-btn-sm"
        :disabled="savingConfig || loadingConfig"
        @click="emit('reset')"
      >
        <RotateCcw :size="13" />
        <span>{{ t('settings.washTab.resetDefaults') }}</span>
      </button>
      <button
        type="button"
        class="v2-btn v2-btn-primary v2-btn-sm"
        :disabled="savingConfig || loadingConfig"
        @click="emit('save')"
      >
        <RefreshCw v-if="savingConfig" :size="13" class="animate-spin" />
        <Check v-else :size="13" />
        <span>{{ configSaved ? t('settings.washTab.savedSuccess') : t('settings.washTab.saveHot') }}</span>
      </button>
    </div>
  </div>
</template>
