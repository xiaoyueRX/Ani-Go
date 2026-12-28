<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import AutoWashHeader from './AutoWashHeader.vue'
import AutoWashStates from './AutoWashStates.vue'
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
const wash = useAutoWash()

const {
  config, defaults, loadingConfig, hasLoadedConfig, savingConfig, configSaved, configError,
  activeWeightTab, weightTabs, activeWeightRules, testTitle, testCompareTitle, testGroupName,
  testLoading, testError, testResult, audits, auditTotal, pendingCleanupCount, auditStats,
  auditStatusFilter, auditsLoading, hasLoadedAudits, auditsError, actionBusyId,
  confirmingCleanupId, formatAliases, updateRuleAliases, statusBadgeClass, formatDateTime,
  moveSubgroup, addSubgroup, removeSubgroup, addActiveDimensionRule, removeActiveDimensionRule,
  fetchConfig, saveConfig, resetToDefaults, runScoreTest, fetchAudits,
  requestImmediateCleanup, executeImmediateCleanup, cancelPendingCleanup,
} = wash

defineExpose({ ...wash, defaults, auditTotal, executeImmediateCleanup })
</script>

<template>
  <div class="space-y-5">
    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <AutoWashHeader
        :enabled="config.enabled"
        :dry-run="config.dry_run"
        :saving-config="savingConfig"
        :loading-config="loadingConfig"
        :config-saved="configSaved"
        @reset="resetToDefaults"
        @save="saveConfig"
      />

      <AutoWashStates
        v-if="configError"
        variant="error"
        test-id="auto-wash-config-retry"
        :message="configError"
        :loading="loadingConfig"
        @retry="fetchConfig"
      />

      <AutoWashStates
        v-if="loadingConfig && !hasLoadedConfig"
        variant="skeleton"
      />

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
        <AutoWashStates
          variant="error"
          test-id="auto-wash-audits-retry"
          :message="auditsError"
          :loading="auditsLoading"
          @retry="fetchAudits(auditStatusFilter)"
        />
      </template>
      <template #empty>
        <AutoWashStates variant="empty" :message="t('settings.washTab.auditEmpty')" />
      </template>
    </AutoWashAuditPanel>
  </div>
</template>
