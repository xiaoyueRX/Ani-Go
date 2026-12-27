<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import {
  Activity,
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  CloudDownload,
  Eye,
  EyeOff,
  Play,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  ShieldCheck,
  Wifi,
  WifiOff,
  X,
  XCircle,
} from 'lucide-vue-next'

const { t } = useI18n()

export type RelayTransferMode = 'http_pull' | 'webdav' | 'sftp_rsync'

export interface RelayConfigView {
  enabled: boolean
  dry_run: boolean
  remote_qb_url: string
  remote_qb_user: string
  remote_qb_pass: string
  remote_qb_pass_configured: boolean
  remote_qb_category: string
  min_speed_kbps: number
  stall_minutes: number
  max_concurrent: number
  transfer_mode: RelayTransferMode
  transfer_base_url: string
  transfer_user: string
  transfer_pass: string
  transfer_pass_configured: boolean
  ssh_host: string
  ssh_port: number
  ssh_key_path: string
  remote_dir: string
  bandwidth_limit_kbps: number
  cleanup_remote_after_verify: boolean
}

export interface RelayTimelineEntry {
  at: string
  state: string
  message: string
  detail?: string
}

export interface RelayTaskView {
  id: number
  episode_id: number
  subscription_id: number
  torrent_name: string
  local_hash: string
  remote_hash: string
  local_save_path: string
  remote_save_path: string
  transfer_mode: string
  state: string
  dry_run: boolean
  local_speed_bps: number
  remote_speed_bps: number
  transfer_speed_bps: number
  remote_progress: number
  total_bytes: number
  transferred_bytes: number
  verified_files: number
  remote_cleaned: boolean
  local_cleaned: boolean
  last_error: string
  retry_count: number
  timeline: RelayTimelineEntry[]
  created_at: string
  updated_at: string
}

export interface RelayTaskListResponse {
  active: RelayTaskView[]
  history: RelayTaskView[]
  tasks: RelayTaskView[]
  total: number
  active_count: number
  max_concurrent: number
  enabled: boolean
  dry_run: boolean
  transfer_mode: string
}

export interface RelayComponentTestResult {
  ok: boolean
  mode?: string
  version?: string
  latency_ms: number
  error?: string
}

export interface RelayTestResult {
  success: boolean
  remote_qb: RelayComponentTestResult
  transfer: RelayComponentTestResult
  message: string
}

export interface RelaySlowCandidate {
  hash: string
  name: string
  status: string
  speed_down_bps: number
  progress: number
  size: number
  save_path: string
  stalled_minutes: number
  reason: string
}

export interface RelaySkippedCandidate {
  hash: string
  name: string
  reason: string
}

export interface RelayScanReport {
  scanned_at: string
  dry_run: boolean
  enabled: boolean
  total_local: number
  active_count: number
  max_concurrent: number
  eligible: RelaySlowCandidate[]
  dispatched: RelayTaskView[]
  skipped: RelaySkippedCandidate[]
  errors?: string[]
  message: string
}

const ACTIVE_STATES = new Set([
  'detected_slow',
  'dispatched_remote',
  'remote_downloading',
  'transferring',
  'verifying',
])

const loading = ref(true)
const saving = ref(false)
const testing = ref(false)
const scanning = ref(false)
const tasksLoading = ref(false)
const actionTaskId = ref<number | null>(null)
const error = ref('')
const successMsg = ref('')

const showRemoteQBPass = ref(false)
const showTransferPass = ref(false)

const form = ref<RelayConfigView>({
  enabled: false,
  dry_run: false,
  remote_qb_url: '',
  remote_qb_user: '',
  remote_qb_pass: '',
  remote_qb_pass_configured: false,
  remote_qb_category: 'ani-go-relay',
  min_speed_kbps: 50,
  stall_minutes: 25,
  max_concurrent: 2,
  transfer_mode: 'http_pull',
  transfer_base_url: '',
  transfer_user: '',
  transfer_pass: '',
  transfer_pass_configured: false,
  ssh_host: '',
  ssh_port: 22,
  ssh_key_path: '',
  remote_dir: '',
  bandwidth_limit_kbps: 0,
  cleanup_remote_after_verify: true,
})

const testResult = ref<RelayTestResult | null>(null)
const scanReport = ref<RelayScanReport | null>(null)
const taskList = ref<RelayTaskListResponse>({
  active: [],
  history: [],
  tasks: [],
  total: 0,
  active_count: 0,
  max_concurrent: 2,
  enabled: false,
  dry_run: false,
  transfer_mode: 'http_pull',
})
const statusFilter = ref<'all' | 'active' | 'history'>('all')
const expandedTaskIds = ref<Set<number>>(new Set())

const isSSHMode = computed(() => form.value.transfer_mode === 'sftp_rsync')

const visibleTasks = computed(() => {
  if (statusFilter.value === 'active') return taskList.value.active || []
  if (statusFilter.value === 'history') return taskList.value.history || []
  return taskList.value.tasks || []
})

function applyConfigResponse(data: Partial<RelayConfigView>) {
  form.value = {
    enabled: Boolean(data.enabled),
    dry_run: Boolean(data.dry_run),
    remote_qb_url: data.remote_qb_url ?? '',
    remote_qb_user: data.remote_qb_user ?? '',
    remote_qb_pass: '',
    remote_qb_pass_configured: Boolean(data.remote_qb_pass_configured),
    remote_qb_category: data.remote_qb_category || 'ani-go-relay',
    min_speed_kbps: typeof data.min_speed_kbps === 'number' ? data.min_speed_kbps : 50,
    stall_minutes: typeof data.stall_minutes === 'number' ? data.stall_minutes : 25,
    max_concurrent: typeof data.max_concurrent === 'number' ? data.max_concurrent : 2,
    transfer_mode: (data.transfer_mode as RelayTransferMode) || 'http_pull',
    transfer_base_url: data.transfer_base_url ?? '',
    transfer_user: data.transfer_user ?? '',
    transfer_pass: '',
    transfer_pass_configured: Boolean(data.transfer_pass_configured),
    ssh_host: data.ssh_host ?? '',
    ssh_port: typeof data.ssh_port === 'number' && data.ssh_port > 0 ? data.ssh_port : 22,
    ssh_key_path: data.ssh_key_path ?? '',
    remote_dir: data.remote_dir ?? '',
    bandwidth_limit_kbps: typeof data.bandwidth_limit_kbps === 'number' ? data.bandwidth_limit_kbps : 0,
    cleanup_remote_after_verify: data.cleanup_remote_after_verify !== undefined ? Boolean(data.cleanup_remote_after_verify) : true,
  }
}

function buildConfigPayload() {
  const payload: Record<string, unknown> = {
    enabled: Boolean(form.value.enabled),
    dry_run: Boolean(form.value.dry_run),
    remote_qb_url: form.value.remote_qb_url.trim(),
    remote_qb_user: form.value.remote_qb_user.trim(),
    remote_qb_category: form.value.remote_qb_category.trim() || 'ani-go-relay',
    min_speed_kbps: Math.max(0, Number(form.value.min_speed_kbps) || 0),
    stall_minutes: Math.max(1, Number(form.value.stall_minutes) || 25),
    max_concurrent: Math.min(20, Math.max(1, Number(form.value.max_concurrent) || 2)),
    transfer_mode: form.value.transfer_mode,
    transfer_base_url: form.value.transfer_base_url.trim(),
    transfer_user: form.value.transfer_user.trim(),
    ssh_host: form.value.ssh_host.trim(),
    ssh_port: Math.min(65535, Math.max(1, Number(form.value.ssh_port) || 22)),
    ssh_key_path: form.value.ssh_key_path.trim(),
    remote_dir: form.value.remote_dir.trim(),
    bandwidth_limit_kbps: Math.max(0, Number(form.value.bandwidth_limit_kbps) || 0),
    cleanup_remote_after_verify: Boolean(form.value.cleanup_remote_after_verify),
  }
  if (form.value.remote_qb_pass !== '') {
    payload.remote_qb_pass = form.value.remote_qb_pass
  }
  if (form.value.transfer_pass !== '') {
    payload.transfer_pass = form.value.transfer_pass
  }
  return payload
}

async function fetchConfig() {
  try {
    const { data } = await request.get('/relay/config')
    applyConfigResponse(data || {})
  } catch (e: any) {
    error.value = e?.response?.data?.error || t('settings.relay.loadFailed')
  }
}

async function fetchTasks() {
  tasksLoading.value = true
  try {
    const { data } = await request.get('/relay/tasks', {
      params: { status: statusFilter.value, limit: 50 },
    })
    taskList.value = {
      active: data?.active || [],
      history: data?.history || [],
      tasks: data?.tasks || [],
      total: Number(data?.total || 0),
      active_count: Number(data?.active_count || 0),
      max_concurrent: Number(data?.max_concurrent || form.value.max_concurrent || 2),
      enabled: Boolean(data?.enabled),
      dry_run: Boolean(data?.dry_run),
      transfer_mode: data?.transfer_mode || form.value.transfer_mode,
    }
  } catch (e: any) {
    error.value = e?.response?.data?.error || t('settings.relay.tasksLoadFailed')
  } finally {
    tasksLoading.value = false
  }
}

async function loadAll() {
  loading.value = true
  error.value = ''
  try {
    await Promise.all([fetchConfig(), fetchTasks()])
  } finally {
    loading.value = false
  }
}

async function saveConfig() {
  if (saving.value) return
  saving.value = true
  error.value = ''
  successMsg.value = ''
  try {
    const { data } = await request.put('/relay/config', buildConfigPayload())
    applyConfigResponse(data || {})
    successMsg.value = t('settings.relay.savedSuccess')
    window.showToast?.(t('settings.relay.savedSuccess'), 'success')
    await fetchTasks()
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.relay.saveFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    saving.value = false
  }
}

async function testConnection() {
  if (testing.value) return
  testing.value = true
  error.value = ''
  testResult.value = null
  try {
    const { data } = await request.post('/relay/test', buildConfigPayload(), { timeout: 25000 })
    testResult.value = data
    if (data?.success) {
      window.showToast?.(data.message || t('settings.relay.testSuccess'), 'success')
    } else {
      window.showToast?.(data?.message || t('settings.relay.testFailed'), 'error')
    }
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.relay.testFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    testing.value = false
  }
}

async function triggerScan(dryRun: boolean) {
  if (scanning.value) return
  scanning.value = true
  error.value = ''
  scanReport.value = null
  try {
    const { data } = await request.post('/relay/scan', { dry_run: dryRun, advance: !dryRun }, { timeout: 45000 })
    scanReport.value = data
    window.showToast?.(data?.message || t('settings.relay.scanCompleted'), 'success')
    await fetchTasks()
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.relay.scanFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    scanning.value = false
  }
}

async function cancelTask(task: RelayTaskView) {
  if (actionTaskId.value !== null) return
  actionTaskId.value = task.id
  error.value = ''
  try {
    await request.post(`/relay/tasks/${task.id}/cancel`)
    window.showToast?.(t('settings.relay.cancelSuccess'), 'success')
    await fetchTasks()
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.relay.cancelFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    actionTaskId.value = null
  }
}

async function retryTask(task: RelayTaskView) {
  if (actionTaskId.value !== null) return
  actionTaskId.value = task.id
  error.value = ''
  try {
    await request.post(`/relay/tasks/${task.id}/retry`)
    window.showToast?.(t('settings.relay.retrySuccess'), 'success')
    await fetchTasks()
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.relay.retryFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    actionTaskId.value = null
  }
}

function toggleExpandTask(id: number) {
  const next = new Set(expandedTaskIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  expandedTaskIds.value = next
}

function isActiveTask(state: string): boolean {
  return ACTIVE_STATES.has(state)
}

function canRetryTask(state: string): boolean {
  return state === 'failed' || state === 'cancelled'
}

function stateLabel(state: string): string {
  const key = `settings.relay.states.${state}`
  const translated = t(key)
  return translated === key ? state : translated
}

function stateBadgeClass(state: string): string {
  switch (state) {
    case 'completed':
      return 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30'
    case 'failed':
      return 'bg-red-500/15 text-red-400 border-red-500/30'
    case 'cancelled':
      return 'bg-slate-500/15 text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
    case 'transferring':
    case 'verifying':
      return 'bg-sky-500/15 text-sky-400 border-sky-500/30'
    default:
      return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
  }
}

function formatBytes(bytes: number): string {
  const n = Number(bytes || 0)
  if (n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let idx = 0
  let v = n
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

function formatSpeed(bps: number): string {
  const n = Number(bps || 0)
  if (n <= 0) return '0 B/s'
  return `${formatBytes(n)}/s`
}

function formatTime(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString()
}

function transferPercent(task: RelayTaskView): number {
  if (task.state === 'completed') return 100
  if (task.total_bytes > 0 && task.transferred_bytes > 0) {
    return Math.min(100, Math.round((task.transferred_bytes / task.total_bytes) * 100))
  }
  if (task.remote_progress > 0) {
    return Math.min(100, Math.round(task.remote_progress * 100))
  }
  return 0
}

onMounted(() => loadAll())
</script>

<template>
  <div class="space-y-5">
    <!-- 顶部概览与快捷操作 -->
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

        <div class="flex items-center gap-2 flex-wrap shrink-0">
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

      <!-- 提示条 -->
      <div v-if="successMsg" class="rounded-lg border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-3.5 py-2.5 flex items-center justify-between text-xs">
        <span>{{ successMsg }}</span>
        <button type="button" @click="successMsg = ''"><X :size="13" /></button>
      </div>
      <div v-if="error" class="rounded-lg border border-red-500/35 bg-red-500/10 text-red-400 px-3.5 py-2.5 flex items-center justify-between text-xs">
        <span>{{ error }}</span>
        <button type="button" @click="error = ''"><X :size="13" /></button>
      </div>

      <!-- 连通性测试结果 -->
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

      <!-- 手动扫描结果预览 -->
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

    <!-- 运行开关与触发阈值 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.policyTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.policyDesc') }}</p>
      </div>

      <div class="grid md:grid-cols-3 gap-3">
        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div>
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.enabled') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.enabledHint') }}</div>
          </div>
          <input v-model="form.enabled" type="checkbox" class="toggle toggle-primary toggle-sm" />
        </label>

        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div>
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.dryRun') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.dryRunHint') }}</div>
          </div>
          <input v-model="form.dry_run" type="checkbox" class="toggle toggle-warning toggle-sm" />
        </label>

        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div>
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.cleanupRemote') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.cleanupRemoteHint') }}</div>
          </div>
          <input v-model="form.cleanup_remote_after_verify" type="checkbox" class="toggle toggle-primary toggle-sm" />
        </label>
      </div>

      <div class="grid sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.minSpeedKbps') }}</label>
          <input v-model.number="form.min_speed_kbps" type="number" min="0" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.stallMinutes') }}</label>
          <input v-model.number="form.stall_minutes" type="number" min="1" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.maxConcurrent') }}</label>
          <input v-model.number="form.max_concurrent" type="number" min="1" max="20" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.bandwidthLimitKbps') }}</label>
          <input v-model.number="form.bandwidth_limit_kbps" type="number" min="0" class="v2-input font-mono text-xs" />
        </div>
      </div>
    </div>

    <!-- 远程 qBittorrent 节点配置 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.remoteQbTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.remoteQbDesc') }}</p>
      </div>

      <div class="grid sm:grid-cols-2 gap-3.5">
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbUrl') }}</label>
          <input
            v-model="form.remote_qb_url"
            type="text"
            autocomplete="off"
            placeholder="https://remote-qb.example.com:8080"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbCategory') }}</label>
          <input
            v-model="form.remote_qb_category"
            type="text"
            autocomplete="off"
            placeholder="ani-go-relay"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbUser') }}</label>
          <input
            v-model="form.remote_qb_user"
            type="text"
            autocomplete="off"
            placeholder="admin"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.remoteQbPass') }}</label>
            <span v-if="form.remote_qb_pass_configured" class="text-[10px] text-emerald-400 font-medium">
              {{ $t('settings.relay.secretSavedHint') }}
            </span>
          </div>
          <div class="relative">
            <input
              v-model="form.remote_qb_pass"
              :type="showRemoteQBPass ? 'text' : 'password'"
              autocomplete="new-password"
              :placeholder="form.remote_qb_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
              class="v2-input font-mono text-xs pr-9"
            />
            <button
              type="button"
              @click="showRemoteQBPass = !showRemoteQBPass"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
            >
              <EyeOff v-if="showRemoteQBPass" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 可插拔回传方式配置 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.transferTitle') }}</h4>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.transferDesc') }}</p>
        </div>
        <div class="w-full sm:w-56">
          <select v-model="form.transfer_mode" class="v2-input text-xs font-semibold">
            <option value="http_pull">{{ $t('settings.relay.modes.http_pull') }}</option>
            <option value="webdav">{{ $t('settings.relay.modes.webdav') }}</option>
            <option value="sftp_rsync">{{ $t('settings.relay.modes.sftp_rsync') }}</option>
          </select>
        </div>
      </div>

      <!-- HTTP Pull / WebDAV 字段 -->
      <div v-if="!isSSHMode" class="grid sm:grid-cols-2 gap-3.5">
        <div class="sm:col-span-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferBaseUrl') }}</label>
          <input
            v-model="form.transfer_base_url"
            type="text"
            autocomplete="off"
            :placeholder="form.transfer_mode === 'webdav' ? 'https://dav.example.com/downloads' : 'https://files.example.com/downloads'"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferUser') }}</label>
          <input
            v-model="form.transfer_user"
            type="text"
            autocomplete="off"
            placeholder="relay-user"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.transferPass') }}</label>
            <span v-if="form.transfer_pass_configured" class="text-[10px] text-emerald-400 font-medium">
              {{ $t('settings.relay.secretSavedHint') }}
            </span>
          </div>
          <div class="relative">
            <input
              v-model="form.transfer_pass"
              :type="showTransferPass ? 'text' : 'password'"
              autocomplete="new-password"
              :placeholder="form.transfer_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
              class="v2-input font-mono text-xs pr-9"
            />
            <button
              type="button"
              @click="showTransferPass = !showTransferPass"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
            >
              <EyeOff v-if="showTransferPass" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
        </div>
        <div class="sm:col-span-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteDir') }}</label>
          <input
            v-model="form.remote_dir"
            type="text"
            autocomplete="off"
            placeholder="/downloads/relay"
            class="v2-input font-mono text-xs"
          />
        </div>
      </div>

      <!-- SFTP / Rsync over SSH 字段 -->
      <div v-else class="grid sm:grid-cols-2 gap-3.5">
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshHost') }}</label>
          <input
            v-model="form.ssh_host"
            type="text"
            autocomplete="off"
            placeholder="relay.example.com"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshPort') }}</label>
          <input v-model.number="form.ssh_port" type="number" min="1" max="65535" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferUser') }}</label>
          <input
            v-model="form.transfer_user"
            type="text"
            autocomplete="off"
            placeholder="relay"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshKeyPath') }}</label>
          <input
            v-model="form.ssh_key_path"
            type="text"
            autocomplete="off"
            placeholder="/root/.ssh/id_ed25519"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.transferPass') }}</label>
            <span v-if="form.transfer_pass_configured" class="text-[10px] text-emerald-400 font-medium">
              {{ $t('settings.relay.secretSavedHint') }}
            </span>
          </div>
          <div class="relative">
            <input
              v-model="form.transfer_pass"
              :type="showTransferPass ? 'text' : 'password'"
              autocomplete="new-password"
              :placeholder="form.transfer_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
              class="v2-input font-mono text-xs pr-9"
            />
            <button
              type="button"
              @click="showTransferPass = !showTransferPass"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
            >
              <EyeOff v-if="showTransferPass" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteDir') }}</label>
          <input
            v-model="form.remote_dir"
            type="text"
            autocomplete="off"
            placeholder="/downloads/relay"
            class="v2-input font-mono text-xs"
          />
        </div>
      </div>
    </div>

    <!-- 中转队列与历史记录表 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.tasksTitle') }}</h4>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.tasksDesc') }}</p>
        </div>
        <div class="flex items-center gap-2 flex-wrap">
          <div class="inline-flex rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface-muted)] p-0.5 text-xs">
            <button
              v-for="tab in (['all', 'active', 'history'] as const)"
              :key="tab"
              type="button"
              @click="statusFilter = tab; fetchTasks()"
              class="px-2.5 py-1 rounded-md font-medium transition-colors cursor-pointer"
              :class="statusFilter === tab ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
            >
              {{ $t(`settings.relay.filters.${tab}`) }}
            </button>
          </div>
          <button type="button" class="v2-btn v2-btn-sm" :disabled="tasksLoading" @click="fetchTasks">
            <RefreshCw :size="13" :class="{ 'animate-spin': tasksLoading }" />
            <span>{{ $t('settings.relay.refreshTasks') }}</span>
          </button>
        </div>
      </div>

      <div v-if="visibleTasks.length === 0" class="v2-panel-muted p-8 text-center text-xs text-[var(--v2-ink-muted)]">
        {{ $t('settings.relay.emptyTasks') }}
      </div>

      <div v-else class="space-y-2.5">
        <div
          v-for="task in visibleTasks"
          :key="task.id"
          class="v2-panel-muted p-3.5 space-y-2.5"
        >
          <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-2.5">
            <div class="min-w-0 space-y-1">
              <div class="flex items-center gap-2 flex-wrap">
                <span class="font-mono text-[11px] text-[var(--v2-ink-muted)]">#{{ task.id }}</span>
                <span class="text-xs font-semibold text-[var(--v2-ink)] truncate max-w-md">{{ task.torrent_name || task.local_hash }}</span>
                <span class="px-2 py-0.5 rounded-full text-[10px] font-semibold border" :class="stateBadgeClass(task.state)">
                  {{ stateLabel(task.state) }}
                </span>
                <span class="v2-pill text-[10px] font-mono">{{ task.transfer_mode }}</span>
                <span v-if="task.remote_cleaned" class="v2-pill text-[10px] text-emerald-400 border-emerald-500/30">
                  <ShieldCheck :size="10" class="inline mr-0.5" />{{ $t('settings.relay.remoteCleanedBadge') }}
                </span>
              </div>
              <div class="flex items-center gap-3 flex-wrap text-[11px] font-mono text-[var(--v2-ink-muted)]">
                <span>Hash: {{ task.local_hash.slice(0, 12) }}</span>
                <span>{{ $t('settings.relay.localSpeed') }}: {{ formatSpeed(task.local_speed_bps) }}</span>
                <span>{{ $t('settings.relay.remoteSpeed') }}: {{ formatSpeed(task.remote_speed_bps) }}</span>
                <span>{{ $t('settings.relay.transferSpeed') }}: {{ formatSpeed(task.transfer_speed_bps) }}</span>
                <span>{{ formatBytes(task.transferred_bytes) }} / {{ formatBytes(task.total_bytes) }} ({{ transferPercent(task) }}%)</span>
              </div>
            </div>

            <div class="flex items-center gap-1.5 shrink-0">
              <button
                v-if="isActiveTask(task.state)"
                type="button"
                class="v2-btn v2-btn-sm text-red-400"
                :disabled="actionTaskId === task.id"
                @click="cancelTask(task)"
              >
                <XCircle :size="13" />
                <span>{{ $t('settings.relay.cancelBtn') }}</span>
              </button>
              <button
                v-if="canRetryTask(task.state)"
                type="button"
                class="v2-btn v2-btn-sm"
                :disabled="actionTaskId === task.id"
                @click="retryTask(task)"
              >
                <RotateCcw :size="13" />
                <span>{{ $t('settings.relay.retryBtn') }}</span>
              </button>
              <button
                type="button"
                class="v2-btn v2-btn-sm"
                @click="toggleExpandTask(task.id)"
              >
                <ChevronUp v-if="expandedTaskIds.has(task.id)" :size="13" />
                <ChevronDown v-else :size="13" />
                <span>{{ $t('settings.relay.timelineBtn') }}</span>
              </button>
            </div>
          </div>

          <p v-if="task.last_error" class="text-[11px] text-red-400 bg-red-500/8 border border-red-500/20 rounded-lg px-2.5 py-1.5 break-all">
            {{ task.last_error }}
          </p>

          <div v-if="expandedTaskIds.has(task.id)" class="border-t border-[var(--v2-border)] pt-2.5 space-y-1.5">
            <div
              v-for="(entry, idx) in task.timeline"
              :key="idx"
              class="flex flex-col sm:flex-row sm:items-baseline gap-1 sm:gap-2.5 text-[11px]"
            >
              <span class="font-mono text-[var(--v2-ink-subtle)] shrink-0">{{ formatTime(entry.at) }}</span>
              <span class="font-mono font-semibold text-[var(--v2-accent)] shrink-0">[{{ stateLabel(entry.state) }}]</span>
              <span class="text-[var(--v2-ink)]">{{ entry.message }}</span>
              <span v-if="entry.detail" class="text-[var(--v2-ink-muted)] break-all">— {{ entry.detail }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
