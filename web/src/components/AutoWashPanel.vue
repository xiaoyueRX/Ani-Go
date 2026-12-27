<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Check,
  Clock,
  Plus,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
  Trash2,
  Zap,
} from 'lucide-vue-next'
import AutoWashScoreTester from './AutoWashScoreTester.vue'
import AutoWashAuditPanel from './AutoWashAuditPanel.vue'
import { useAutoWash } from '../composables/useAutoWash'

export type {
  WeightedRule,
  WashConfig,
  DimensionMatch,
  ScoreBreakdown,
  WashDecision,
  WashScoreResult,
  WashAuditItem,
  WeightDimensionKey,
} from '../composables/useAutoWash'

const { t } = useI18n()

const {
  config,
  defaults,
  loadingConfig,
  hasLoadedConfig,
  savingConfig,
  configSaved,
  configError,
  activeWeightTab,
  weightTabs,
  activeWeightRules,
  testTitle,
  testCompareTitle,
  testGroupName,
  testLoading,
  testError,
  testResult,
  audits,
  auditTotal,
  pendingCleanupCount,
  auditStats,
  auditStatusFilter,
  auditsLoading,
  hasLoadedAudits,
  auditsError,
  actionBusyId,
  confirmingCleanupId,
  formatAliases,
  updateRuleAliases,
  statusBadgeClass,
  formatDateTime,
  moveSubgroup,
  addSubgroup,
  removeSubgroup,
  addActiveDimensionRule,
  removeActiveDimensionRule,
  fetchConfig,
  saveConfig,
  resetToDefaults,
  runScoreTest,
  fetchAudits,
  executeImmediateCleanup,
  requestImmediateCleanup,
  cancelPendingCleanup,
} = useAutoWash()

defineExpose({
  config,
  defaults,
  loadingConfig,
  hasLoadedConfig,
  savingConfig,
  configSaved,
  configError,
  activeWeightTab,
  weightTabs,
  activeWeightRules,
  testTitle,
  testCompareTitle,
  testGroupName,
  testLoading,
  testError,
  testResult,
  audits,
  auditTotal,
  pendingCleanupCount,
  auditStats,
  auditStatusFilter,
  auditsLoading,
  hasLoadedAudits,
  auditsError,
  actionBusyId,
  confirmingCleanupId,
  fetchConfig,
  saveConfig,
  resetToDefaults,
  moveSubgroup,
  addSubgroup,
  removeSubgroup,
  addActiveDimensionRule,
  removeActiveDimensionRule,
  runScoreTest,
  fetchAudits,
  executeImmediateCleanup,
  requestImmediateCleanup,
  cancelPendingCleanup,
})
</script>

<template>
  <div class="space-y-5">
    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2 flex-wrap">
            <SlidersHorizontal :size="16" class="text-[var(--v2-accent)]" />
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.title') }}</h3>
            <span
              class="v2-pill text-[10px] font-semibold"
              :class="config.enabled ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'"
            >
              {{ config.enabled ? t('settings.washTab.statusEnabled') : t('settings.washTab.statusDisabled') }}
            </span>
            <span v-if="config.dry_run" class="v2-pill text-[10px] font-semibold text-purple-300">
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
            @click="resetToDefaults"
          >
            <RotateCcw :size="13" />
            <span>{{ t('settings.washTab.resetDefaults') }}</span>
          </button>
          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm"
            :disabled="savingConfig || loadingConfig"
            @click="saveConfig"
          >
            <RefreshCw v-if="savingConfig" :size="13" class="animate-spin" />
            <Check v-else :size="13" />
            <span>{{ configSaved ? t('settings.washTab.savedSuccess') : t('settings.washTab.saveHot') }}</span>
          </button>
        </div>
      </div>

      <div v-if="configError" class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <AlertCircle :size="14" class="shrink-0" />
          <span class="break-words">{{ configError }}</span>
        </div>
        <button
          type="button"
          data-testid="auto-wash-config-retry"
          class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
          :disabled="loadingConfig"
          @click="fetchConfig"
        >
          <RefreshCw :size="12" :class="{ 'animate-spin': loadingConfig }" />
          <span>{{ t('settings.washTab.retry') }}</span>
        </button>
      </div>

      <div
        v-if="loadingConfig && !hasLoadedConfig"
        data-testid="auto-wash-skeleton"
        class="grid grid-cols-1 md:grid-cols-2 gap-3.5"
      >
        <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-2.5 animate-pulse">
          <div class="h-4 w-32 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3 w-52 max-w-full rounded bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-3.5">
        <div class="v2-panel-muted p-4 flex items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="text-xs font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.enableLabel') }}</div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.enableDesc') }}</p>
          </div>
          <input v-model="config.enabled" type="checkbox" class="toggle toggle-primary shrink-0" />
        </div>

        <div class="v2-panel-muted p-4 flex items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="text-xs font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.dryRunLabel') }}</div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.dryRunDesc') }}</p>
          </div>
          <input v-model="config.dry_run" type="checkbox" class="toggle toggle-secondary shrink-0" />
        </div>
      </div>

      <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <div class="v2-panel-muted p-4 space-y-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink)]">{{ t('settings.washTab.minScoreDeltaLabel') }}</label>
          <input
            v-model.number="config.min_score_delta"
            type="number"
            min="0"
            max="10000"
            class="v2-input font-mono text-xs"
          />
          <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ t('settings.washTab.minScoreDeltaHint') }}</p>
        </div>

        <div class="v2-panel-muted p-4 space-y-2 lg:col-span-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink)]">{{ t('settings.washTab.cleanupPolicyLabel') }}</label>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <button
              type="button"
              class="text-left p-3 rounded-lg border transition-colors"
              :class="config.cleanup_policy === 'delayed'
                ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/10'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface)] hover:border-[var(--v2-ink-subtle)]'"
              @click="config.cleanup_policy = 'delayed'"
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
              @click="config.cleanup_policy = 'immediate'"
            >
              <div class="flex items-center gap-2 text-xs font-bold text-[var(--v2-ink)]">
                <Zap :size="14" class="text-emerald-400" />
                <span>{{ t('settings.washTab.policyImmediate') }}</span>
              </div>
              <p class="text-[11px] text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.policyImmediateDesc') }}</p>
            </button>
          </div>

          <div v-if="config.cleanup_policy === 'delayed'" class="pt-2 flex flex-wrap items-center gap-3">
            <label class="text-xs font-medium text-[var(--v2-ink-muted)]">{{ t('settings.washTab.delayHoursLabel') }}</label>
            <input
              v-model.number="config.cleanup_delay_hours"
              type="number"
              min="1"
              max="720"
              class="v2-input font-mono text-xs w-28"
            />
            <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ t('settings.washTab.delayHoursHint') }}</span>
          </div>
        </div>
      </div>
    </div>

    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
        <div>
          <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.subgroupTitle') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.subgroupDesc') }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="addSubgroup">
          <Plus :size="13" />
          <span>{{ t('settings.washTab.addRule') }}</span>
        </button>
      </div>

      <div v-if="config.subgroup_weights.length === 0" class="v2-panel-muted p-4 text-center text-xs text-[var(--v2-ink-muted)]">
        {{ t('settings.washTab.rulesEmpty') }}
      </div>
      <div v-else class="space-y-2">
        <div
          v-for="(rule, idx) in config.subgroup_weights"
          :key="`sg-${idx}`"
          class="v2-panel-muted p-3 grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center"
        >
          <div class="md:col-span-1 flex items-center gap-1">
            <span class="font-mono text-xs font-bold text-[var(--v2-accent)] w-5">#{{ idx + 1 }}</span>
            <button type="button" class="v2-btn v2-btn-ghost p-1" :disabled="idx === 0" @click="moveSubgroup(idx, -1)">
              <ArrowUp :size="13" />
            </button>
            <button type="button" class="v2-btn v2-btn-ghost p-1" :disabled="idx === config.subgroup_weights.length - 1" @click="moveSubgroup(idx, 1)">
              <ArrowDown :size="13" />
            </button>
          </div>
          <div class="md:col-span-3 space-y-1">
            <label class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.ruleNameLabel') }}</label>
            <input
              v-model="rule.name"
              type="text"
              class="v2-input text-xs"
              :placeholder="t('settings.washTab.ruleNamePlaceholder')"
            />
          </div>
          <div class="md:col-span-5 space-y-1">
            <label class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.aliasesLabel') }}</label>
            <input
              :value="formatAliases(rule.aliases)"
              type="text"
              class="v2-input text-xs font-mono"
              :placeholder="t('settings.washTab.aliasesPlaceholder')"
              @input="updateRuleAliases(config.subgroup_weights, idx, ($event.target as HTMLInputElement).value)"
            />
          </div>
          <div class="md:col-span-2 space-y-1">
            <label class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.scoreLabel') }}</label>
            <input
              v-model.number="rule.score"
              type="number"
              class="v2-input text-xs font-mono"
              :placeholder="t('settings.washTab.scorePlaceholder')"
            />
          </div>
          <div class="md:col-span-1 flex justify-end">
            <button type="button" class="v2-btn v2-btn-ghost p-1.5 text-red-400" @click="removeSubgroup(idx)">
              <Trash2 :size="14" />
            </button>
          </div>
        </div>
      </div>

      <div class="pt-3 border-t border-[var(--v2-border)] space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="tab in weightTabs"
              :key="tab.key"
              type="button"
              class="v2-btn v2-btn-sm"
              :class="activeWeightTab === tab.key ? 'v2-btn-primary' : 'v2-btn-ghost'"
              @click="activeWeightTab = tab.key"
            >
              {{ tab.label }}
            </button>
          </div>
          <button type="button" class="v2-btn v2-btn-sm" @click="addActiveDimensionRule">
            <Plus :size="13" />
            <span>{{ t('settings.washTab.addRule') }}</span>
          </button>
        </div>

        <div v-if="activeWeightRules.length === 0" class="v2-panel-muted p-4 text-center text-xs text-[var(--v2-ink-muted)]">
          {{ t('settings.washTab.rulesEmpty') }}
        </div>
        <div v-else class="space-y-2">
          <div
            v-for="(rule, idx) in activeWeightRules"
            :key="`${activeWeightTab}-${idx}`"
            class="v2-panel-muted p-3 grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center"
          >
            <div class="md:col-span-3 space-y-1">
              <label class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.ruleNameLabel') }}</label>
              <input v-model="rule.name" type="text" class="v2-input text-xs" :placeholder="t('settings.washTab.ruleNamePlaceholder')" />
            </div>
            <div class="md:col-span-6 space-y-1">
              <label class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.aliasesLabel') }}</label>
              <input
                :value="formatAliases(rule.aliases)"
                type="text"
                class="v2-input text-xs font-mono"
                :placeholder="t('settings.washTab.aliasesPlaceholder')"
                @input="updateRuleAliases(activeWeightRules, idx, ($event.target as HTMLInputElement).value)"
              />
            </div>
            <div class="md:col-span-2 space-y-1">
              <label class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.scoreLabel') }}</label>
              <input v-model.number="rule.score" type="number" class="v2-input text-xs font-mono" />
            </div>
            <div class="md:col-span-1 flex justify-end">
              <button type="button" class="v2-btn v2-btn-ghost p-1.5 text-red-400" @click="removeActiveDimensionRule(idx)">
                <Trash2 :size="14" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <AutoWashScoreTester
      v-model:test-title="testTitle"
      v-model:test-compare-title="testCompareTitle"
      v-model:test-group-name="testGroupName"
      :test-loading="testLoading"
      :test-error="testError"
      :test-result="testResult"
      @run="runScoreTest"
    />

    <AutoWashAuditPanel
      :audits="audits"
      :pending-cleanup-count="pendingCleanupCount"
      :audit-stats="auditStats"
      :audit-status-filter="auditStatusFilter"
      :audits-loading="auditsLoading"
      :has-loaded-audits="hasLoadedAudits"
      :audits-error="auditsError"
      :action-busy-id="actionBusyId"
      :confirming-cleanup-id="confirmingCleanupId"
      :status-badge-class="statusBadgeClass"
      :format-date-time="formatDateTime"
      @refresh="fetchAudits"
      @request-cleanup="requestImmediateCleanup"
      @cancel-confirm="confirmingCleanupId = null"
      @cancel-cleanup="cancelPendingCleanup"
    >
      <template #error>
        <div class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 min-w-0">
            <AlertCircle :size="14" class="shrink-0" />
            <span class="break-words">{{ auditsError }}</span>
          </div>
          <button
            type="button"
            data-testid="auto-wash-audits-retry"
            class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
            :disabled="auditsLoading"
            @click="fetchAudits(auditStatusFilter)"
          >
            <RefreshCw :size="12" :class="{ 'animate-spin': auditsLoading }" />
            <span>{{ t('settings.washTab.retry') }}</span>
          </button>
        </div>
      </template>
      <template #empty>
        <div class="v2-panel-muted p-6 text-center text-xs text-[var(--v2-ink-muted)]">
          {{ t('settings.washTab.auditEmpty') }}
        </div>
      </template>
    </AutoWashAuditPanel>
  </div>
</template>
