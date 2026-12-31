<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Clock, Zap } from 'lucide-vue-next'
import type { WashConfig } from '../composables/useAutoWash'

defineProps<{
  config: WashConfig
}>()

const emit = defineEmits<{
  (e: 'update', patch: Partial<WashConfig>): void
}>()

const { t } = useI18n()

function onNumberInput(key: 'min_score_delta' | 'cleanup_delay_hours', event: Event) {
  const val = Number((event.target as HTMLInputElement).value)
  emit('update', { [key]: Number.isNaN(val) ? 0 : val })
}
</script>

<template>
  <div class="space-y-5">
    <div class="grid grid-cols-1 md:grid-cols-2 gap-3.5">
      <div class="v2-panel-muted p-4 flex items-center justify-between gap-4">
        <div class="min-w-0">
          <div class="text-xs font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.enableLabel') }}</div>
          <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.enableDesc') }}</p>
        </div>
        <button
          type="button"
          role="switch"
          class="v2-switch shrink-0"
          :aria-checked="config.enabled"
          :aria-label="t('settings.washTab.enableLabel')"
          @click="emit('update', { enabled: !config.enabled })"
        >
          <span class="v2-switch-thumb"></span>
        </button>
      </div>

      <div class="v2-panel-muted p-4 flex items-center justify-between gap-4">
        <div class="min-w-0">
          <div class="text-xs font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.dryRunLabel') }}</div>
          <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.dryRunDesc') }}</p>
        </div>
        <button
          type="button"
          role="switch"
          class="v2-switch shrink-0"
          :aria-checked="config.dry_run"
          :aria-label="t('settings.washTab.dryRunLabel')"
          @click="emit('update', { dry_run: !config.dry_run })"
        >
          <span class="v2-switch-thumb"></span>
        </button>
      </div>
    </div>

    <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
      <div class="v2-panel-muted p-4 space-y-2">
        <label for="auto-wash-min-score-delta" class="block text-xs font-semibold text-[var(--v2-ink)]">{{ t('settings.washTab.minScoreDeltaLabel') }}</label>
        <input
          id="auto-wash-min-score-delta"
          :value="config.min_score_delta"
          type="number"
          min="0"
          max="10000"
          class="v2-input font-mono text-xs"
          @input="onNumberInput('min_score_delta', $event)"
        />
        <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ t('settings.washTab.minScoreDeltaHint') }}</p>
      </div>

      <div class="v2-panel-muted p-4 space-y-2 lg:col-span-2">
        <span class="block text-xs font-semibold text-[var(--v2-ink)]">{{ t('settings.washTab.cleanupPolicyLabel') }}</span>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <button
            type="button"
            class="text-left p-3 rounded-lg border transition-colors"
            :class="config.cleanup_policy === 'delayed'
              ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/10'
              : 'border-[var(--v2-border)] bg-[var(--v2-surface)] hover:border-[var(--v2-ink-subtle)]'"
            @click="emit('update', { cleanup_policy: 'delayed' })"
          >
            <div class="flex items-center gap-2 text-xs font-bold text-[var(--v2-ink)]">
              <Clock :size="14" class="text-amber-400" />
              <span>{{ t('settings.washTab.policyDelayed') }}</span>
            </div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.policyDelayedDesc') }}</p>
          </button>

          <button
            type="button"
            class="text-left p-3 rounded-lg border transition-colors"
            :class="config.cleanup_policy === 'immediate'
              ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/10'
              : 'border-[var(--v2-border)] bg-[var(--v2-surface)] hover:border-[var(--v2-ink-subtle)]'"
            @click="emit('update', { cleanup_policy: 'immediate' })"
          >
            <div class="flex items-center gap-2 text-xs font-bold text-[var(--v2-ink)]">
              <Zap :size="14" class="text-emerald-400" />
              <span>{{ t('settings.washTab.policyImmediate') }}</span>
            </div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.policyImmediateDesc') }}</p>
          </button>
        </div>

        <div v-if="config.cleanup_policy === 'delayed'" class="pt-2 flex flex-wrap items-center gap-3">
          <label for="auto-wash-delay-hours" class="text-xs font-medium text-[var(--v2-ink-muted)]">{{ t('settings.washTab.delayHoursLabel') }}</label>
          <input
            id="auto-wash-delay-hours"
            :value="config.cleanup_delay_hours"
            type="number"
            min="1"
            max="720"
            class="v2-input font-mono text-xs w-28"
            @input="onNumberInput('cleanup_delay_hours', $event)"
          />
          <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ t('settings.washTab.delayHoursHint') }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
