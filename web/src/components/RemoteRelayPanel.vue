<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import RemoteRelayTransferForm from './RemoteRelayTransferForm.vue'
import RemoteRelayTaskTable from './RemoteRelayTaskTable.vue'
import { useRemoteRelay } from '../composables/useRemoteRelay'
import {
  isActiveTask,
  canRetryTask,
  stateBadgeClass,
  formatBytes,
  formatSpeed,
  formatTime,
  transferPercent,
} from '../utils/remoteRelayFormat'
import {
  Activity,
  AlertTriangle,
  Check,
  CheckCircle2,
  CloudDownload,
  Play,
  Search,
  Server,
  Wifi,
  WifiOff,
  X,
} from 'lucide-vue-next'

export type {
  RelayTransferMode,
  RelayConfigView,
  RelayTimelineEntry,
  RelayTaskView,
  RelayTaskListResponse,
  RelayComponentTestResult,
  RelayTestResult,
  RelaySlowCandidate,
  RelaySkippedCandidate,
  RelayScanReport,
} from '../composables/useRemoteRelay'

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
      <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
        <div class="flex items-start gap-3 min-w-0">
          <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
            <CloudDownload :size="20" />
          </div>
          <div class="min-w-0">
            <div class="flex items-center gap-2 flex-wrap">
              <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.title') }}</h3>
              <span
                class="v2-pill text-[11px] font-semibold"
                :class="form.enabled ? 'text-emerald-400 border-emerald-500/35 bg-emerald-500/10' : 'text-[var(--v2-ink-muted)]'"
              >
                {{ form.enabled ? $t('settings.relay.statusEnabled') : $t('settings.relay.statusDisabled') }}
              </span>
              <span
                v-if="form.dry_run"
                class="v2-pill text-[11px] font-semibold text-amber-400 border-amber-500/35 bg-amber-500/10"
              >
                Dry-Run
              </span>
              <span class="v2-pill text-[11px] font-mono">
                {{ $t('settings.relay.activeSlots') }}: {{ taskList.active_count }}/{{ form.max_concurrent }}
              </span>
            </div>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-1 leading-relaxed">
              {{ $t('settings.relay.subtitle') }}
            </p>
          </div>
        </div>

        <div class="flex items-center gap-2 flex-wrap w-full sm:w-auto shrink-0">
          <button type="button" class="v2-btn v2-btn-sm" :disabled="testing || loading" @click="testConnection">
            <Wifi :size="13" :class="{ 'animate-pulse': testing }" />
            <span>{{ testing ? $t('settings.relay.testing') : $t('settings.relay.testBtn') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-sm" :disabled="scanning || loading" @click="triggerScan(true)">
            <Search :size="13" :class="{ 'animate-spin': scanning }" />
            <span>{{ $t('settings.relay.scanDryRunBtn') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-sm" :disabled="scanning || loading" @click="triggerScan(false)">
            <Play :size="13" />
            <span>{{ $t('settings.relay.scanNowBtn') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="saving || loading" @click="saveConfig">
            <Check :size="13" />
            <span>{{ saving ? $t('settings.relay.saving') : $t('settings.relay.saveBtn') }}</span>
          </button>
        </div>
      </div>

      <div v-if="successMsg" class="rounded-lg border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-3.5 py-2.5 flex items-center justify-between text-xs">
        <span>{{ successMsg }}</span>
        <button type="button" @click="successMsg = ''"><X :size="13" /></button>
      </div>
      <div v-if="error" class="rounded-lg border border-red-500/35 bg-red-500/10 text-red-400 px-3.5 py-2.5 flex items-center justify-between text-xs">
        <span>{{ error }}</span>
        <button type="button" @click="error = ''"><X :size="13" /></button>
      </div>

      <div v-if="testResult" class="v2-panel-muted p-4 space-y-2.5">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-xs font-semibold" :class="testResult.success ? 'text-emerald-400' : 'text-amber-400'">
            <CheckCircle2 v-if="testResult.success" :size="15" />
            <AlertTriangle v-else :size="15" />
            <span>{{ testResult.message }}</span>
          </div>
          <button type="button" class="text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]" @click="testResult = null">
            <X :size="13" />
          </button>
        </div>
        <div class="grid sm:grid-cols-2 gap-2.5 text-xs">
          <div class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3 space-y-1">
            <div class="flex items-center justify-between">
              <span class="font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
                <Server :size="13" />
                {{ $t('settings.relay.remoteQbCheck') }}
              </span>
              <span class="font-mono text-[11px]" :class="testResult.remote_qb.ok ? 'text-emerald-400' : 'text-red-400'">
                {{ testResult.remote_qb.ok ? `${testResult.remote_qb.version || 'OK'} (${testResult.remote_qb.latency_ms}ms)` : $t('settings.relay.failedTag') }}
              </span>
            </div>
            <p v-if="testResult.remote_qb.error" class="text-[11px] text-red-400 break-all">{{ testResult.remote_qb.error }}</p>
          </div>
          <div class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3 space-y-1">
            <div class="flex items-center justify-between">
              <span class="font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
                <Wifi v-if="testResult.transfer.ok" :size="13" class="text-emerald-400" />
                <WifiOff v-else :size="13" class="text-red-400" />
                {{ $t('settings.relay.transferCheck') }} ({{ testResult.transfer.mode }})
              </span>
              <span class="font-mono text-[11px]" :class="testResult.transfer.ok ? 'text-emerald-400' : 'text-red-400'">
                {{ testResult.transfer.ok ? `OK (${testResult.transfer.latency_ms}ms)` : $t('settings.relay.failedTag') }}
              </span>
            </div>
            <p v-if="testResult.transfer.error" class="text-[11px] text-red-400 break-all">{{ testResult.transfer.error }}</p>
          </div>
        </div>
      </div>

      <div v-if="scanReport" class="v2-panel-muted p-4 space-y-2.5 text-xs">
        <div class="flex items-center justify-between gap-2">
          <div class="font-semibold text-[var(--v2-ink)] flex items-center gap-2">
            <Activity :size="14" class="text-[var(--v2-accent)]" />
            <span>{{ scanReport.message }}</span>
            <span v-if="scanReport.dry_run" class="v2-pill text-[10px] text-amber-400 border-amber-500/35">Dry-Run</span>
          </div>
          <button type="button" class="text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]" @click="scanReport = null">
            <X :size="13" />
          </button>
        </div>
        <div v-if="scanReport.eligible.length > 0" class="space-y-1.5">
          <div
            v-for="cand in scanReport.eligible"
            :key="cand.hash"
            class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] px-3 py-2 flex flex-col sm:flex-row sm:items-center justify-between gap-1.5"
          >
            <div class="min-w-0">
              <div class="font-medium text-[var(--v2-ink)] truncate">{{ cand.name }}</div>
              <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ cand.reason }}</div>
            </div>
            <div class="font-mono text-[11px] text-[var(--v2-ink-muted)] shrink-0">
              {{ formatSpeed(cand.speed_down_bps) }} · {{ Math.round(cand.progress * 100) }}%
            </div>
          </div>
        </div>
        <div v-if="scanReport.errors && scanReport.errors.length > 0" class="text-red-400 space-y-0.5">
          <div v-for="(errMsg, idx) in scanReport.errors" :key="idx">• {{ errMsg }}</div>
        </div>
      </div>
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
