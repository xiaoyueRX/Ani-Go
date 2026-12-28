<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  Check,
  RefreshCw,
  RotateCcw,
  SlidersHorizontal,
} from 'lucide-vue-next'
import AutoWashPolicyCard from './AutoWashPolicyCard.vue'
import AutoWashWeightsCard from './AutoWashWeightsCard.vue'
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

      <AutoWashPolicyCard
        v-else
        :config="config"
        @update="Object.assign(config, $event)"
      />
    </div>

    <AutoWashWeightsCard
      v-if="!(loadingConfig && !hasLoadedConfig)"
      :subgroup-weights="config.subgroup_weights"
      :weight-tabs="weightTabs"
      :active-weight-tab="activeWeightTab"
      :active-weight-rules="activeWeightRules"
      :format-aliases="formatAliases"
      @add-subgroup="addSubgroup"
      @move-subgroup="moveSubgroup"
      @remove-subgroup="removeSubgroup"
      @update:active-weight-tab="activeWeightTab = $event"
      @add-dimension-rule="addActiveDimensionRule"
      @remove-dimension-rule="removeActiveDimensionRule"
      @update-aliases="(target, idx, raw) => updateRuleAliases(target === 'subgroup' ? config.subgroup_weights : activeWeightRules, idx, raw)"
    >
      <template #rules-empty>{{ t('settings.washTab.rulesEmpty') }}</template>
    </AutoWashWeightsCard>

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
