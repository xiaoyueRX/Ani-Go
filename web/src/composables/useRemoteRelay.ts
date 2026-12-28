import { computed, ref } from 'vue'
import request from '../utils/request'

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

export interface UseRemoteRelayOptions {
  t: (key: string, params?: Record<string, unknown>) => string
}

export function useRemoteRelay({ t }: UseRemoteRelayOptions) {
  const loading = ref(true)
  const loaded = ref(false)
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
      loaded.value = true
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

  function stateLabel(state: string): string {
    const key = `settings.relay.states.${state}`
    const translated = t(key)
    return translated === key ? state : translated
  }

  return {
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
    applyConfigResponse,
    buildConfigPayload,
    fetchConfig,
    fetchTasks,
    loadAll,
    saveConfig,
    testConnection,
    triggerScan,
    cancelTask,
    retryTask,
    toggleExpandTask,
    stateLabel,
  }
}
