<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import RemoteRelayHeader from './RemoteRelayHeader.vue'
import RemoteRelayTransferForm from './RemoteRelayTransferForm.vue'
import RemoteRelayTaskTable from './RemoteRelayTaskTable.vue'
import RemoteRelayTestResultCard from './RemoteRelayTestResultCard.vue'
import { useRemoteRelay } from '../composables/useRemoteRelay'
import { isActiveTask, canRetryTask, stateBadgeClass, formatBytes, formatSpeed, formatTime, transferPercent } from '../utils/remoteRelayFormat'
import { X } from 'lucide-vue-next'

export type { RelayTransferMode, RelayConfigView, RelayTimelineEntry, RelayTaskView, RelayTaskListResponse, RelayComponentTestResult, RelayTestResult, RelaySlowCandidate, RelaySkippedCandidate, RelayScanReport } from '../composables/useRemoteRelay'

const { t } = useI18n()

const {
  loading,
  loaded,
  saving,
  testing,
  scanning,
  tasksLoading,
  actionTaskId,
  error,
  successMsg,
  showRemoteQBPass,
  showTransferPass,
  form,
  testResult,
  scanReport,
  taskList,
  statusFilter,
  expandedTaskIds,
  isSSHMode,
  visibleTasks,
  fetchTasks,
  loadAll,
  saveConfig,
  testConnection,
  triggerScan,
  cancelTask,
  retryTask,
  toggleExpandTask,
  stateLabel,
} = useRemoteRelay({ t })

onMounted(() => loadAll())
</script>

<template>
  <div class="space-y-5">
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <RemoteRelayHeader
        :enabled="form.enabled"
        :dry-run="form.dry_run"
        :active-count="taskList.active_count"
        :max-concurrent="form.max_concurrent"
        :loading="loading"
        :testing="testing"
        :scanning="scanning"
        :saving="saving"
        @test="testConnection"
        @scan-dry="triggerScan(true)"
        @scan-now="triggerScan(false)"
        @save="saveConfig"
      />

      <div v-if="successMsg" class="rounded-lg border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-3.5 py-2.5 flex items-center justify-between text-xs">
        <span>{{ successMsg }}</span>
        <button type="button" :aria-label="$t('common.close')" @click="successMsg = ''"><X :size="13" /></button>
      </div>
      <div v-if="error" class="rounded-lg border border-red-500/35 bg-red-500/10 text-red-400 px-3.5 py-2.5 flex items-center justify-between text-xs">
        <span>{{ error }}</span>
        <button type="button" :aria-label="$t('common.close')" @click="error = ''"><X :size="13" /></button>
      </div>

      <RemoteRelayTestResultCard
        :test-result="testResult"
        :scan-report="scanReport"
        @clear-test="testResult = null"
        @clear-scan="scanReport = null"
      />
    </div>

    <div v-if="loading && !loaded" data-testid="remote-relay-skeleton" class="space-y-4">
      <div class="v2-panel p-5 sm:p-6 space-y-3 animate-pulse">
        <div class="h-4 w-40 rounded bg-[var(--v2-surface-muted)]"></div>
        <div class="grid md:grid-cols-3 gap-3">
          <div class="h-14 rounded-lg bg-[var(--v2-surface-muted)]"></div>
          <div class="h-14 rounded-lg bg-[var(--v2-surface-muted)]"></div>
          <div class="h-14 rounded-lg bg-[var(--v2-surface-muted)]"></div>
        </div>
        <div class="grid sm:grid-cols-2 lg:grid-cols-4 gap-3">
          <div class="h-10 rounded-lg bg-[var(--v2-surface-muted)]"></div>
          <div class="h-10 rounded-lg bg-[var(--v2-surface-muted)]"></div>
          <div class="h-10 rounded-lg bg-[var(--v2-surface-muted)]"></div>
          <div class="h-10 rounded-lg bg-[var(--v2-surface-muted)]"></div>
        </div>
      </div>
      <div class="v2-panel p-5 sm:p-6 space-y-3 animate-pulse">
        <div class="h-4 w-32 rounded bg-[var(--v2-surface-muted)]"></div>
        <div class="h-16 rounded-lg bg-[var(--v2-surface-muted)]"></div>
        <div class="h-16 rounded-lg bg-[var(--v2-surface-muted)]"></div>
      </div>
    </div>

    <template v-else>
      <RemoteRelayTransferForm
        :form="form"
        :is-s-s-h-mode="isSSHMode"
        :show-remote-q-b-pass="showRemoteQBPass"
        :show-transfer-pass="showTransferPass"
        @toggle-remote-qb-pass="showRemoteQBPass = !showRemoteQBPass"
        @toggle-transfer-pass="showTransferPass = !showTransferPass"
      />
      <RemoteRelayTaskTable
        :visible-tasks="visibleTasks"
        :status-filter="statusFilter"
        :tasks-loading="tasksLoading"
        :action-task-id="actionTaskId"
        :expanded-task-ids="expandedTaskIds"
        :is-active-task="isActiveTask"
        :can-retry-task="canRetryTask"
        :state-badge-class="stateBadgeClass"
        :state-label="stateLabel"
        :format-speed="formatSpeed"
        :format-bytes="formatBytes"
        :transfer-percent="transferPercent"
        :format-time="formatTime"
        @filter-change="tab => { statusFilter = tab; fetchTasks() }"
        @refresh="fetchTasks"
        @cancel="cancelTask"
        @retry="retryTask"
        @toggle-expand="toggleExpandTask"
      />
    </template>
  </div>
</template>
