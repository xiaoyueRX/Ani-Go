import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'

export type MediaServerAdapterType = 'disabled' | 'fnmedia' | 'emby' | 'jellyfin'
export type SeedCleanupMode = 'watched_and_seeded' | 'imported_age' | 'either'

export interface BGMTokenStatus {
  status: 'valid' | 'expired' | 'unconfigured' | string
  configured: boolean
  username?: string
  nickname?: string
  user_id?: number
  http_status?: number
  last_checked_at?: string
  last_valid_at?: string
  message?: string
  error?: string
  trigger?: string
  auth_cooldown_active?: boolean
  auth_cooldown_remaining_sec?: number
  auth_cooldown_step?: number
}

export interface MediaSyncReport {
  started_at: string
  finished_at: string
  adapter: MediaServerAdapterType
  direction: string
  bgm_token_status: string
  fetched_watched: number
  matched_local: number
  pushed_to_bgm: number
  pulled_from_bgm: number
  aligned_to_media: number
  skipped_duplicate: number
  skipped_unmapped: number
  failed_count: number
  warnings?: string[]
  errors?: string[]
  message: string
}

export interface MediaSyncConfigView {
  adapter: MediaServerAdapterType
  url: string
  token_configured: boolean
  username: string
  password_configured: boolean
  user_id: string
  sqlite_path: string
  watched_threshold: number
  sync_enabled: boolean
  sync_direction: 'bidirectional' | 'push'
  sync_interval: string
  bgm_token_check_interval: string
  last_report?: MediaSyncReport | null
  history_count: number
  env_overridden?: string[]
}

export interface ConnectionTestResult {
  adapter: MediaServerAdapterType
  ok: boolean
  mode?: string
  server_name?: string
  version?: string
  latency_ms: number
  message: string
  error?: string
}

export interface CleanupCandidate {
  hash: string
  name: string
  save_path?: string
  content_path?: string
  size: number
  ratio: number
  seeding_days: number
  imported_days: number
  all_watched: boolean
  matched_rule?: string
  action: 'would_delete' | 'deleted' | 'skipped' | 'rejected' | 'failed' | string
  skip_reason?: string
  error?: string
  episodes_count: number
}

export interface SeedCleanupReport {
  started_at: string
  finished_at: string
  dry_run: boolean
  mode: SeedCleanupMode
  delete_files: boolean
  total_torrents: number
  eligible_count: number
  deleted_count: number
  skipped_count: number
  rejected_path_count: number
  failed_count: number
  reclaimed_bytes: number
  skip_reasons: Record<string, number>
  items: CleanupCandidate[]
  message: string
  watched_sync_warning?: string
}

export interface SeedCleanupConfig {
  enabled: boolean
  dry_run: boolean
  mode: SeedCleanupMode
  min_seed_days: number
  imported_age_days: number
  min_ratio: number
  delete_files: boolean
  download_roots: string[]
  media_roots: string[]
  interval: string
  max_batch: number
  last_report?: SeedCleanupReport | null
}

export interface SyncFormState {
  adapter: MediaServerAdapterType
  url: string
  token: string
  token_configured: boolean
  username: string
  password: string
  password_configured: boolean
  user_id: string
  sqlite_path: string
  watched_threshold: number
  sync_enabled: boolean
  sync_direction: 'bidirectional' | 'push'
  sync_interval: string
  bgm_token_check_interval: string
  history_count: number
  env_overridden?: string[]
}

export interface CleanupFormState {
  enabled: boolean
  dry_run: boolean
  mode: SeedCleanupMode
  min_seed_days: number
  imported_age_days: number
  min_ratio: number
  delete_files: boolean
  download_roots_text: string
  media_roots_text: string
  interval: string
  max_batch: number
}

export function parseRootsText(raw: string): string[] {
  return raw
    .split(/[\n,;]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let idx = 0
  let value = bytes
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024
    idx++
  }
  return `${value.toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`
}

export function applySyncConfigView(
  syncForm: SyncFormState,
  data: Partial<MediaSyncConfigView>,
  onLastReport?: (report: MediaSyncReport | null) => void,
) {
  if (data.adapter) syncForm.adapter = data.adapter
  if (typeof data.url === 'string') syncForm.url = data.url
  syncForm.token_configured = !!data.token_configured
  syncForm.token = ''
  if (typeof data.username === 'string') syncForm.username = data.username
  syncForm.password_configured = !!data.password_configured
  syncForm.password = ''
  if (typeof data.user_id === 'string') syncForm.user_id = data.user_id
  if (typeof data.sqlite_path === 'string') syncForm.sqlite_path = data.sqlite_path
  if (typeof data.watched_threshold === 'number') syncForm.watched_threshold = data.watched_threshold
  if (typeof data.sync_enabled === 'boolean') syncForm.sync_enabled = data.sync_enabled
  if (data.sync_direction === 'push' || data.sync_direction === 'bidirectional') {
    syncForm.sync_direction = data.sync_direction
  }
  if (typeof data.sync_interval === 'string' && data.sync_interval) syncForm.sync_interval = data.sync_interval
  if (typeof data.bgm_token_check_interval === 'string' && data.bgm_token_check_interval) {
    syncForm.bgm_token_check_interval = data.bgm_token_check_interval
  }
  if (typeof data.history_count === 'number') syncForm.history_count = data.history_count
  syncForm.env_overridden = Array.isArray(data.env_overridden)
    ? data.env_overridden.filter((k): k is string => typeof k === 'string' && k.trim().length > 0)
    : []
  if (data.last_report !== undefined && onLastReport) onLastReport(data.last_report || null)
}

export function applyCleanupConfig(
  cleanupForm: CleanupFormState,
  data: Partial<SeedCleanupConfig>,
  onLastReport?: (report: SeedCleanupReport | null) => void,
) {
  if (typeof data.enabled === 'boolean') cleanupForm.enabled = data.enabled
  if (typeof data.dry_run === 'boolean') cleanupForm.dry_run = data.dry_run
  if (data.mode) cleanupForm.mode = data.mode
  if (typeof data.min_seed_days === 'number') cleanupForm.min_seed_days = data.min_seed_days
  if (typeof data.imported_age_days === 'number') cleanupForm.imported_age_days = data.imported_age_days
  if (typeof data.min_ratio === 'number') cleanupForm.min_ratio = data.min_ratio
  if (typeof data.delete_files === 'boolean') cleanupForm.delete_files = data.delete_files
  if (Array.isArray(data.download_roots)) cleanupForm.download_roots_text = data.download_roots.join(', ')
  if (Array.isArray(data.media_roots)) cleanupForm.media_roots_text = data.media_roots.join(', ')
  if (typeof data.interval === 'string' && data.interval) cleanupForm.interval = data.interval
  if (typeof data.max_batch === 'number' && data.max_batch > 0) cleanupForm.max_batch = data.max_batch
  if (data.last_report !== undefined && onLastReport) onLastReport(data.last_report || null)
}

export function buildSyncPayload(syncForm: SyncFormState) {
  const payload: Record<string, unknown> = {
    adapter: syncForm.adapter,
    url: syncForm.url.trim(),
    username: syncForm.username.trim(),
    user_id: syncForm.user_id.trim(),
    sqlite_path: syncForm.sqlite_path.trim(),
    watched_threshold: Number(syncForm.watched_threshold) || 85,
    sync_enabled: syncForm.sync_enabled,
    sync_direction: syncForm.sync_direction,
    sync_interval: syncForm.sync_interval.trim() || '30m',
    bgm_token_check_interval: syncForm.bgm_token_check_interval.trim() || '6h',
  }
  if (syncForm.token.trim()) payload.token = syncForm.token.trim()
  if (syncForm.password.trim()) payload.password = syncForm.password.trim()
  return payload
}

export function buildCleanupPayload(cleanupForm: CleanupFormState) {
  return {
    enabled: cleanupForm.enabled,
    dry_run: cleanupForm.dry_run,
    mode: cleanupForm.mode,
    min_seed_days: Number(cleanupForm.min_seed_days),
    imported_age_days: Number(cleanupForm.imported_age_days),
    min_ratio: Number(cleanupForm.min_ratio),
    delete_files: cleanupForm.delete_files,
    download_roots: parseRootsText(cleanupForm.download_roots_text),
    media_roots: parseRootsText(cleanupForm.media_roots_text),
    interval: cleanupForm.interval.trim() || '6h',
    max_batch: Number(cleanupForm.max_batch) || 20,
  }
}

export function emitBgmStatusUpdated(
  status: string | undefined,
  meta?: { auth_cooldown_remaining_sec?: number; auth_cooldown_step?: number },
) {
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined' && status) {
    window.dispatchEvent?.(new CustomEvent('anigo-bgm-token-status-updated', {
      detail: {
        status,
        cooldownRemainingSec: meta?.auth_cooldown_remaining_sec ?? 0,
        authCooldownStep: meta?.auth_cooldown_step ?? 0,
      },
    }))
  }
}

export function useMediaSyncCleanup(bgmRefreshTick?: () => number | undefined) {
  const { t } = useI18n()

  const loading = ref(false)
  const hasLoaded = ref(false)
  const panelError = ref('')
  const bgmError = ref('')
  const syncError = ref('')
  const cleanupError = ref('')

  // 1. BGM Token 守护状态
  const bgmStatus = ref<BGMTokenStatus>({
    status: 'unconfigured',
    configured: false,
  })
  const checkingBgm = ref(false)

  // 2. 媒体服务器适配器与双向同步配置
  const syncForm = reactive<SyncFormState>({
    adapter: 'disabled',
    url: '',
    token: '',
    token_configured: false,
    username: '',
    password: '',
    password_configured: false,
    user_id: '',
    sqlite_path: '',
    watched_threshold: 85,
    sync_enabled: false,
    sync_direction: 'bidirectional',
    sync_interval: '30m',
    bgm_token_check_interval: '6h',
    history_count: 0,
    env_overridden: [],
  })
  const savingSync = ref(false)
  const testingMedia = ref(false)
  const runningSync = ref(false)
  const connectionTestResult = ref<ConnectionTestResult | null>(null)
  const lastSyncReport = ref<MediaSyncReport | null>(null)

  // 3. 看完/入库超期自动清旧种配置
  const cleanupForm = reactive<CleanupFormState>({
    enabled: false,
    dry_run: true,
    mode: 'watched_and_seeded',
    min_seed_days: 7,
    imported_age_days: 14,
    min_ratio: 1.0,
    delete_files: true,
    download_roots_text: '',
    media_roots_text: '',
    interval: '6h',
    max_batch: 20,
  })
  const savingCleanup = ref(false)
  const previewingCleanup = ref(false)
  const executingCleanup = ref(false)
  const showExecuteConfirm = ref(false)
  const showCandidateList = ref(false)
  const lastCleanupReport = ref<SeedCleanupReport | null>(null)

  const bgmBadgeTone = computed(() => {
    switch (bgmStatus.value.status) {
      case 'valid':
        return 'bg-emerald-500/15 text-emerald-400 border-emerald-500/35'
      case 'expired':
        return 'bg-red-500/15 text-red-400 border-red-500/35'
      default:
        return 'bg-slate-500/15 text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
    }
  })

  const bgmBadgeLabel = computed(() => {
    switch (bgmStatus.value.status) {
      case 'valid':
        return bgmStatus.value.username
          ? t('settings.syncCleanup.bgmStatusValidUser', { user: bgmStatus.value.username })
          : t('settings.syncCleanup.bgmStatusValid')
      case 'expired':
        return t('settings.syncCleanup.bgmStatusExpired')
      default:
        return t('settings.syncCleanup.bgmStatusUnconfigured')
    }
  })

  const mediaUrlPlaceholder = computed(() => {
    if (syncForm.adapter === 'fnmedia') return 'http://localhost:5666'
    return 'http://localhost:8096'
  })

  function extractErrMsg(err: any, fallbackKey: string): string {
    return err?.response?.data?.error || t(fallbackKey)
  }

  function refreshPanelError() {
    panelError.value = bgmError.value || syncError.value || cleanupError.value || ''
  }

  async function fetchBgmStatus() {
    bgmError.value = ''
    try {
      const { data } = await request.get('/bgm/token/status')
      if (data && typeof data === 'object') {
        bgmStatus.value = data
        emitBgmStatusUpdated(data.status, data)
      }
      refreshPanelError()
    } catch (err: any) {
      bgmError.value = extractErrMsg(err, 'settings.syncCleanup.loadFailed')
      panelError.value = bgmError.value
    }
  }

  async function fetchSyncConfig() {
    syncError.value = ''
    try {
      const { data } = await request.get('/mediasync/config')
      if (data && typeof data === 'object') {
        applySyncConfigView(syncForm, data, (r) => { lastSyncReport.value = r })
      }
      refreshPanelError()
    } catch (err: any) {
      syncError.value = extractErrMsg(err, 'settings.syncCleanup.loadFailed')
      panelError.value = syncError.value
    }
  }

  async function fetchCleanupConfig() {
    cleanupError.value = ''
    try {
      const { data } = await request.get('/seedcleanup/config')
      if (data && typeof data === 'object') {
        applyCleanupConfig(cleanupForm, data, (r) => { lastCleanupReport.value = r })
      }
      refreshPanelError()
    } catch (err: any) {
      cleanupError.value = extractErrMsg(err, 'settings.syncCleanup.loadFailed')
      panelError.value = cleanupError.value
    }
  }

  async function loadAll() {
    loading.value = true
    panelError.value = ''
    bgmError.value = ''
    syncError.value = ''
    cleanupError.value = ''
    try {
      const [bgmRes, syncRes, cleanupRes] = await Promise.allSettled([
        request.get('/bgm/token/status'),
        request.get('/mediasync/config'),
        request.get('/seedcleanup/config'),
      ])
      const errors: string[] = []
      if (bgmRes.status === 'fulfilled' && bgmRes.value?.data) {
        bgmStatus.value = bgmRes.value.data
        emitBgmStatusUpdated(bgmRes.value.data.status, bgmRes.value.data)
      } else if (bgmRes.status === 'rejected') {
        bgmError.value = extractErrMsg(bgmRes.reason, 'settings.syncCleanup.loadFailed')
        errors.push(bgmError.value)
      }
      if (syncRes.status === 'fulfilled' && syncRes.value?.data) {
        applySyncConfigView(syncForm, syncRes.value.data, (r) => { lastSyncReport.value = r })
      } else if (syncRes.status === 'rejected') {
        syncError.value = extractErrMsg(syncRes.reason, 'settings.syncCleanup.loadFailed')
        errors.push(syncError.value)
      }
      if (cleanupRes.status === 'fulfilled' && cleanupRes.value?.data) {
        applyCleanupConfig(cleanupForm, cleanupRes.value.data, (r) => { lastCleanupReport.value = r })
      } else if (cleanupRes.status === 'rejected') {
        cleanupError.value = extractErrMsg(cleanupRes.reason, 'settings.syncCleanup.loadFailed')
        errors.push(cleanupError.value)
      }
      if (errors.length > 0) {
        panelError.value = errors[0]
      }
    } finally {
      loading.value = false
      hasLoaded.value = true
    }
  }

  async function checkBgmToken() {
    if (checkingBgm.value) return
    checkingBgm.value = true
    panelError.value = ''
    bgmError.value = ''
    try {
      const { data } = await request.post('/bgm/token/check', {})
      bgmStatus.value = data
      emitBgmStatusUpdated(data?.status, data)
      if (data?.status === 'valid') {
        window.showToast?.(t('settings.syncCleanup.bgmCheckValidToast'), 'success')
      } else if (data?.status === 'expired') {
        window.showToast?.(t('settings.syncCleanup.bgmCheckExpiredToast'), 'error')
      } else if (data?.status === 'unconfigured') {
        window.showToast?.(t('settings.syncCleanup.bgmCheckUnconfiguredToast'), 'info')
      } else {
        const msg = data?.message || data?.error || t('settings.syncCleanup.bgmCheckUnknownToast', { status: data?.status || 'unknown' })
        window.showToast?.(msg, 'error')
      }
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.syncCleanup.bgmCheckFailed')
      bgmError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      checkingBgm.value = false
    }
  }

  async function saveSyncConfig() {
    if (savingSync.value) return
    savingSync.value = true
    panelError.value = ''
    syncError.value = ''
    try {
      const { data } = await request.put('/mediasync/config', buildSyncPayload(syncForm))
      applySyncConfigView(syncForm, data, (r) => { lastSyncReport.value = r })
      window.showToast?.(t('settings.syncCleanup.syncConfigSaved'), 'success')
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.syncCleanup.saveFailed')
      syncError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      savingSync.value = false
    }
  }

  async function testMediaConnection() {
    if (testingMedia.value) return
    testingMedia.value = true
    panelError.value = ''
    syncError.value = ''
    connectionTestResult.value = null
    try {
      const { data } = await request.post('/mediasync/test', buildSyncPayload(syncForm))
      connectionTestResult.value = data
      window.showToast?.(data.message || (data.ok ? t('settings.testSuccess') : t('settings.testFailed')), data.ok ? 'success' : 'error')
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.testFailed')
      syncError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      testingMedia.value = false
    }
  }

  async function runMediaSync() {
    if (runningSync.value) return
    runningSync.value = true
    panelError.value = ''
    syncError.value = ''
    try {
      const { data } = await request.post('/mediasync/run', {})
      lastSyncReport.value = data
      if (data?.bgm_token_status) {
        bgmStatus.value = { ...bgmStatus.value, status: data.bgm_token_status }
        emitBgmStatusUpdated(data.bgm_token_status, bgmStatus.value)
      }
      window.showToast?.(data.message || t('settings.syncCleanup.syncDone'), data.failed_count > 0 ? 'error' : 'success')
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.syncCleanup.syncFailed')
      if (err?.response?.data?.report) {
        lastSyncReport.value = err.response.data.report
      }
      const errBgmStatus = err?.response?.data?.report?.bgm_token_status || err?.response?.data?.bgm_token_status
      if (errBgmStatus) {
        bgmStatus.value = { ...bgmStatus.value, status: errBgmStatus }
        emitBgmStatusUpdated(errBgmStatus, bgmStatus.value)
      }
      syncError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      runningSync.value = false
    }
  }

  async function saveCleanupConfig() {
    if (savingCleanup.value) return
    savingCleanup.value = true
    panelError.value = ''
    cleanupError.value = ''
    try {
      const { data } = await request.put('/seedcleanup/config', buildCleanupPayload(cleanupForm))
      applyCleanupConfig(cleanupForm, data, (r) => { lastCleanupReport.value = r })
      window.showToast?.(t('settings.syncCleanup.cleanupConfigSaved'), 'success')
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.syncCleanup.saveFailed')
      cleanupError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      savingCleanup.value = false
    }
  }

  async function previewSeedCleanup() {
    if (previewingCleanup.value) return
    previewingCleanup.value = true
    panelError.value = ''
    cleanupError.value = ''
    showExecuteConfirm.value = false
    try {
      const { data } = await request.post('/seedcleanup/preview', buildCleanupPayload(cleanupForm))
      lastCleanupReport.value = data
      showCandidateList.value = true
      window.showToast?.(data.message || t('settings.syncCleanup.previewDone'), 'success')
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.syncCleanup.previewFailed')
      cleanupError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      previewingCleanup.value = false
    }
  }

  async function executeSeedCleanup() {
    if (executingCleanup.value) return
    executingCleanup.value = true
    panelError.value = ''
    cleanupError.value = ''
    try {
      const payload = { ...buildCleanupPayload(cleanupForm), dry_run: false }
      const { data } = await request.post('/seedcleanup/run', payload)
      lastCleanupReport.value = data
      showExecuteConfirm.value = false
      showCandidateList.value = true
      window.showToast?.(data.message || t('settings.syncCleanup.executeDone'), data.failed_count > 0 ? 'error' : 'success')
    } catch (err: any) {
      const msg = extractErrMsg(err, 'settings.syncCleanup.executeFailed')
      cleanupError.value = msg
      panelError.value = msg
      window.showToast?.(msg, 'error')
    } finally {
      executingCleanup.value = false
    }
  }

  function handleExecuteConfirmKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && showExecuteConfirm.value && !executingCleanup.value) {
      showExecuteConfirm.value = false
    }
  }

  if (bgmRefreshTick) {
    watch(bgmRefreshTick, (val, prev) => {
      if (val !== undefined && val !== prev) {
        void fetchBgmStatus()
      }
    })
  }

  onMounted(() => {
    if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
      window.addEventListener('keydown', handleExecuteConfirmKeydown)
    }
    return loadAll()
  })

  onUnmounted(() => {
    if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
      window.removeEventListener('keydown', handleExecuteConfirmKeydown)
    }
  })

  return {
    loading,
    hasLoaded,
    panelError,
    bgmError,
    syncError,
    cleanupError,
    bgmStatus,
    checkingBgm,
    bgmBadgeTone,
    bgmBadgeLabel,
    syncForm,
    savingSync,
    testingMedia,
    runningSync,
    connectionTestResult,
    lastSyncReport,
    mediaUrlPlaceholder,
    cleanupForm,
    savingCleanup,
    previewingCleanup,
    executingCleanup,
    showExecuteConfirm,
    showCandidateList,
    lastCleanupReport,
    formatBytes,
    loadAll,
    fetchBgmStatus,
    fetchSyncConfig,
    fetchCleanupConfig,
    checkBgmToken,
    saveSyncConfig,
    testMediaConnection,
    runMediaSync,
    saveCleanupConfig,
    previewSeedCleanup,
    executeSeedCleanup,
    handleExecuteConfirmKeydown,
  }
}
