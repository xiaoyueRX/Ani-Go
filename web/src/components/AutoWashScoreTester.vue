<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertCircle, Play, RefreshCw, Sparkles } from 'lucide-vue-next'
import type { WashScoreResult } from '../composables/useAutoWash'

const { t } = useI18n()

defineProps<{
  testTitle: string
  testCompareTitle: string
  testGroupName: string
  testLoading: boolean
  testError: string
  testResult: WashScoreResult | null
}>()

defineEmits<{
  'update:testTitle': [value: string]
  'update:testCompareTitle': [value: string]
  'update:testGroupName': [value: string]
  run: []
}>()
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-4">
    <div>
      <div class="flex items-center gap-2">
        <Sparkles :size="15" class="text-[var(--v2-accent)]" />
        <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.testerTitle') }}</h3>
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.testerDesc') }}</p>
    </div>

    <div class="grid grid-cols-1 lg:grid-cols-3 gap-3">
      <div class="space-y-1.5">
        <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.testerCandidateLabel') }}</label>
        <input
          :value="testTitle"
          type="text"
          class="v2-input font-mono text-xs"
          :placeholder="t('settings.washTab.testerCandidatePlaceholder')"
          @input="$emit('update:testTitle', ($event.target as HTMLInputElement).value)"
          @keydown.enter="$emit('run')"
        />
      </div>
      <div class="space-y-1.5">
        <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.testerCompareLabel') }}</label>
        <input
          :value="testCompareTitle"
          type="text"
          class="v2-input font-mono text-xs"
          :placeholder="t('settings.washTab.testerComparePlaceholder')"
          @input="$emit('update:testCompareTitle', ($event.target as HTMLInputElement).value)"
          @keydown.enter="$emit('run')"
        />
      </div>
      <div class="space-y-1.5">
        <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.testerGroupLabel') }}</label>
        <input
          :value="testGroupName"
          type="text"
          data-testid="auto-wash-test-group"
          class="v2-input font-mono text-xs"
          :placeholder="t('settings.washTab.testerGroupPlaceholder')"
          @input="$emit('update:testGroupName', ($event.target as HTMLInputElement).value)"
          @keydown.enter="$emit('run')"
        />
      </div>
    </div>

    <div class="flex items-center gap-2.5">
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="testLoading" @click="$emit('run')">
        <RefreshCw v-if="testLoading" :size="13" class="animate-spin" />
        <Play v-else :size="13" />
        <span>{{ testLoading ? t('settings.washTab.testing') : t('settings.washTab.testBtn') }}</span>
      </button>
    </div>

    <div v-if="testError" class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex items-center gap-2">
      <AlertCircle :size="14" class="shrink-0" />
      <span class="min-w-0 break-words">{{ testError }}</span>
    </div>

    <div v-if="testResult" class="v2-panel-muted p-4 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <span class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.totalScoreLabel') }}</span>
          <span class="text-lg font-extrabold font-mono text-[var(--v2-accent)]">{{ testResult.breakdown.total_score }}</span>
        </div>
        <div v-if="testResult.comparison" class="flex items-center gap-2 flex-wrap">
          <span
            class="px-2.5 py-1 rounded-full text-xs font-bold border"
            :class="testResult.comparison.should_upgrade
              ? 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30'
              : 'bg-amber-500/15 text-amber-400 border-amber-500/30'"
          >
            {{ testResult.comparison.should_upgrade ? t('settings.washTab.wouldUpgrade') : t('settings.washTab.wouldSkip') }}
            ({{ testResult.comparison.score_delta >= 0 ? '+' : '' }}{{ testResult.comparison.score_delta }})
          </span>
          <span class="text-xs text-[var(--v2-ink-muted)]">{{ testResult.comparison.reason }}</span>
        </div>
      </div>

      <div class="grid grid-cols-2 sm:grid-cols-5 gap-2.5">
        <div
          v-for="dim in [testResult.breakdown.subgroup, testResult.breakdown.source, testResult.breakdown.resolution, testResult.breakdown.codec, testResult.breakdown.subtitle]"
          :key="dim.dimension"
          class="p-2.5 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]"
        >
          <div class="text-[10px] uppercase tracking-wider text-[var(--v2-ink-subtle)]">{{ dim.dimension }}</div>
          <div class="text-xs font-bold text-[var(--v2-ink)] truncate mt-0.5">{{ dim.rule_name || '-' }}</div>
          <div class="text-xs font-mono font-semibold text-emerald-400 mt-0.5">+{{ dim.score }}</div>
        </div>
      </div>
    </div>
  </div>
</template>
