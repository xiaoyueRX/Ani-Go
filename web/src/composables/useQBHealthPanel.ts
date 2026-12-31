import { ref, computed, watch, type Ref } from 'vue'
import request from '../utils/request'
import { bindDialogSession } from '../utils/dialogSession'

export interface QueueTaskSummary {
  hash: string
  name: string
  save_path?: string
  status: string
  display_status: string
  complete?: boolean
  progress: number
  speed_down?: number
  speed_up?: number
  size: number
  done: number
}

export interface TorrentStats {
  total: number
  active: number
  downloading: number
  seeding: number
  paused: number
  stalled: number
  stalled_upload: number
  error: number
  missing_files: number
  checking: number
  by_state: Record<string, number>
}

export interface DiskHealthStatus {
  path?: string
  source: string
  free_bytes: number
  free_gb: number
  total_bytes?: number
  used_percent?: number
  threshold_gb: number
  warning: boolean
  level: string
  message?: string
}

export interface QBHealthReport {
  downloader: string
  connected: boolean
  connection_status: string
  version?: string
  checked_at: string
  download_speed: number
  upload_speed: number
  dht_nodes: number
  stats: TorrentStats
  disk: DiskHealthStatus
  warnings: string[]
  error?: string
  list_degraded?: boolean
  cooldown_remaining_sec?: number
}

export interface OrphanTorrent {
  hash: string
  name: string
  status: string
  category?: string
  tags?: string[]
  save_path?: string
  content_path?: string
  size: number
  progress: number
  speed_down: number
  speed_up: number
  added_at?: string
  managed: boolean
  in_episodes: boolean
  in_download_records: boolean
  shared_episode_count: number
  local_file_missing: boolean
  reasons: string[]
  protected: boolean
  protected_reasons?: string[]
}

export interface OrphanScanReport {
  downloader: string
  connection_status: string
  scanned_at: string
  dry_run: boolean
  total_torrents: number
  orphan_count: number
  protected_count: number
  removable_count: number
  total_bytes: number
  orphans: OrphanTorrent[]
}

export interface OrphanCleanupRequest {
  dry_run?: boolean
  hashes?: string[]
  delete_files?: boolean
  confirm_delete_files?: boolean
  confirm_unmanaged?: boolean
  allow_seeding?: boolean
  check_local_files?: boolean
  grace_minutes?: number
  protect_progress?: number
}

export interface OrphanActionItem {
  hash: string
  name?: string
  status?: string
  reasons?: string[]
  reason?: string
  error?: string
}

export interface OrphanCleanupResult {
  dry_run: boolean
  delete_files: boolean
  connection_status: string
  scanned_at: string
  total_torrents: number
  orphan_count: number
  deleted: OrphanActionItem[]
  skipped: OrphanActionItem[]
  failed: OrphanActionItem[]
  candidates?: OrphanTorrent[]
  message: string
}

export interface AbnormalTaskItem {
  task: QueueTaskSummary
  severity: 'critical' | 'warning'
  rawStatus: string
}

export const MAX_ORPHAN_DELETE_BATCH = 50
const CRITICAL_STATES = new Set(['missingfiles', 'error'])
const STALLED_STATES = new Set(['stalleddl', 'stalled', 'metadl', 'forcedmetadl'])

const REASON_KEY_MAP: Record<string, string> = {
  missing_files: 'downloads.orphans.reasons.missing_files',
  untracked: 'downloads.orphans.reasons.untracked',
  unmanaged_torrent: 'downloads.orphans.reasons.unmanaged_torrent',
  has_organized_episode: 'downloads.orphans.reasons.has_organized_episode',
  shared_multi_episode_hash: 'downloads.orphans.reasons.shared_multi_episode_hash',
  manual_episode_status: 'downloads.orphans.reasons.manual_episode_status',
  active_downloading: 'downloads.orphans.reasons.active_downloading',
  active_seeding: 'downloads.orphans.reasons.active_seeding',
  high_progress: 'downloads.orphans.reasons.high_progress',
  recently_added: 'downloads.orphans.reasons.recently_added',
  refuse_delete_files_for_tracked_record: 'downloads.orphans.reasons.refuse_delete_files_for_tracked_record',
  not_an_orphan_or_missing: 'downloads.orphans.reasons.not_an_orphan_or_missing',
}

export function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes >= 1e9) return (bytes / 1e9).toFixed(2) + ' GB'
  if (bytes >= 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  if (bytes >= 1e3) return (bytes / 1e3).toFixed(0) + ' KB'
  return `${bytes} B`
}

export function formatProgress(progress?: number): string {
  if (!Number.isFinite(progress)) return '0%'
  const pct = Math.min(100, Math.max(0, Math.round((progress || 0) * 100)))
  return `${pct}%`
}

export function formatTime(iso?: string): string {
  if (!iso) return ''
  const dt = new Date(iso)
  if (Number.isNaN(dt.getTime())) return iso
  return dt.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

export function isAlertStateKey(stateKey: string): 'critical' | 'warning' | 'normal' {
  const lower = stateKey.toLowerCase()
  if (CRITICAL_STATES.has(lower)) return 'critical'
  if (STALLED_STATES.has(lower)) return 'warning'
  return 'normal'
}

export interface UseQBHealthPanelOptions {
  tasks: () => QueueTaskSummary[]
  t: (key: string, params?: Record<string, any>) => string
  onRefreshQueue: () => void
  cleanupDialog?: Ref<HTMLDialogElement | null>
}

export function useQBHealthPanel(options: UseQBHealthPanelOptions) {
  const { t, onRefreshQueue } = options

  const health = ref<QBHealthReport | null>(null)
  const healthLoading = ref(false)
  const healthError = ref('')
  const detailsExpanded = ref(true)

  const orphanReport = ref<OrphanScanReport | null>(null)
  const orphanLoading = ref(false)
  const orphanError = ref('')
  const checkLocalFiles = ref(false)
  const selectedOrphanHashes = ref<string[]>([])
  const showOrphanSection = ref(false)

  const showCleanupModal = ref(false)
  const cleanupDialog = options.cleanupDialog ?? ref<HTMLDialogElement | null>(null)
  const previewLoading = ref(false)
  const previewResult = ref<OrphanCleanupResult | null>(null)
  const previewRequestHashes = ref<string[]>([])
  const deleteFiles = ref(false)
  const confirmDeleteFiles = ref(false)
  const cleanupExecuting = ref(false)
  const cleanupError = ref('')
  const lastCleanupResult = ref<OrphanCleanupResult | null>(null)

  let healthReqSeq = 0
  let lastHealthApplied = 0
  let scanReqSeq = 0
  let lastScanApplied = 0
  let previewReqSeq = 0
  let cleanupSession: ReturnType<typeof bindDialogSession> | null = null

  function translateReason(code: string): string {
    const key = REASON_KEY_MAP[code.trim()]
    return key ? t(key) : code
  }

  function formatBlockReason(reason?: string): string {
    if (!reason) return ''
    return reason
      .split(',')
      .map(part => part.trim())
      .filter(Boolean)
      .map(translateReason)
      .join(' · ')
  }

  const healthStats = computed<TorrentStats>(() => ({
    total: health.value?.stats?.total ?? 0,
    active: health.value?.stats?.active ?? 0,
    downloading: health.value?.stats?.downloading ?? 0,
    seeding: health.value?.stats?.seeding ?? 0,
    paused: health.value?.stats?.paused ?? 0,
    stalled: health.value?.stats?.stalled ?? 0,
    stalled_upload: health.value?.stats?.stalled_upload ?? 0,
    error: health.value?.stats?.error ?? 0,
    missing_files: health.value?.stats?.missing_files ?? 0,
    checking: health.value?.stats?.checking ?? 0,
    by_state: health.value?.stats?.by_state ?? {},
  }))

  const stalledDLCount = computed(() => healthStats.value.by_state.stalleddl ?? 0)
  const clientErrorCount = computed(() => Math.max(0, healthStats.value.error - healthStats.value.missing_files))

  const stateBreakdown = computed(() => {
    const entries = Object.entries(healthStats.value.by_state || {})
      .filter(([, count]) => count > 0)
    return entries.sort(([a], [b]) => {
      const rank = (k: string) => {
        const level = isAlertStateKey(k)
        return level === 'critical' ? 0 : level === 'warning' ? 1 : 2
      }
      const diff = rank(a) - rank(b)
      return diff !== 0 ? diff : a.localeCompare(b)
    })
  })

  const abnormalTasks = computed<AbnormalTaskItem[]>(() => {
    const items: AbnormalTaskItem[] = []
    for (const task of options.tasks() || []) {
      const raw = (task.status || '').trim()
      const lower = raw.toLowerCase()
      if (CRITICAL_STATES.has(lower) || task.display_status === 'error') {
        items.push({ task, severity: 'critical', rawStatus: raw || 'error' })
      } else if (STALLED_STATES.has(lower)) {
        items.push({ task, severity: 'warning', rawStatus: raw })
      }
    }
    return items.sort((a, b) => {
      if (a.severity !== b.severity) return a.severity === 'critical' ? -1 : 1
      return a.task.name.localeCompare(b.task.name)
    })
  })

  const healthWarnings = computed(() => {
    const list = Array.isArray(health.value?.warnings) ? [...health.value!.warnings] : []
    if (health.value?.error && !list.includes(health.value.error)) {
      list.unshift(health.value.error)
    }
    return list
  })

  const hasCriticalAlert = computed(() => {
    const h = health.value
    if (abnormalTasks.value.some(item => item.severity === 'critical')) return true
    if (!h) return false
    return (
      !h.connected ||
      h.connection_status === 'disconnected' ||
      h.connection_status === 'unreachable' ||
      healthStats.value.missing_files > 0 ||
      healthStats.value.error > 0 ||
      h.disk?.level === 'critical'
    )
  })

  const hasWarningAlert = computed(() => {
    const h = health.value
    if (hasCriticalAlert.value || abnormalTasks.value.length > 0) return true
    if (!h) return false
    return (
      healthStats.value.stalled > 0 ||
      h.connection_status === 'firewalled' ||
      Boolean(h.disk?.warning) ||
      Boolean(h.list_degraded) ||
      (h.cooldown_remaining_sec ?? 0) > 0 ||
      healthWarnings.value.length > 0
    )
  })

  const connectionBadge = computed(() => {
    const status = health.value?.connection_status || 'unknown'
    switch (status) {
      case 'connected':
        return {
          label: t('downloads.health.conn.connected'),
          cls: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30',
          online: true,
        }
      case 'firewalled':
        return {
          label: t('downloads.health.conn.firewalled'),
          cls: 'bg-amber-500/15 text-amber-400 border-amber-500/35',
          online: true,
        }
      case 'disconnected':
        return {
          label: t('downloads.health.conn.disconnected'),
          cls: 'bg-red-500/15 text-red-400 border-red-500/40',
          online: false,
        }
      case 'unreachable':
        return {
          label: t('downloads.health.conn.unreachable'),
          cls: 'bg-red-500/15 text-red-400 border-red-500/40',
          online: false,
        }
      case 'unconfigured':
        return {
          label: t('downloads.health.conn.unconfigured'),
          cls: 'bg-red-500/15 text-red-400 border-red-500/40',
          online: false,
        }
      case 'unsupported':
        return {
          label: t('downloads.health.conn.unsupported'),
          cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]',
          online: Boolean(health.value?.connected),
        }
      default:
        return {
          label: t('downloads.health.conn.unknown'),
          cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]',
          online: Boolean(health.value?.connected),
        }
    }
  })

  const diskBadgeClass = computed(() => {
    const level = health.value?.disk?.level
    if (level === 'critical') return 'border-red-500/45 bg-red-500/12 text-red-400'
    if (level === 'warning') return 'border-amber-500/40 bg-amber-500/12 text-amber-400'
    if (level === 'ok') return 'border-emerald-500/25 bg-emerald-500/10 text-emerald-400'
    return 'border-[var(--v2-border)] bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'
  })

  const removableOrphans = computed(() =>
    (orphanReport.value?.orphans || []).filter(item => !item.protected)
  )

  const selectedOrphanSet = computed(() => new Set(selectedOrphanHashes.value))

  const selectedOrphanBytes = computed(() => {
    const list = orphanReport.value?.orphans || []
    return list
      .filter(item => selectedOrphanSet.value.has(item.hash))
      .reduce((acc, item) => acc + (item.size || 0), 0)
  })

  const previewSkippedSet = computed(() =>
    new Set((previewResult.value?.skipped || []).map(item => item.hash.toLowerCase()))
  )

  const executableCandidates = computed<OrphanTorrent[]>(() => {
    const candidates = Array.isArray(previewResult.value?.candidates) ? previewResult.value!.candidates! : []
    return candidates.filter(item => !previewSkippedSet.value.has(item.hash.toLowerCase()))
  })

  const executableBatchCandidates = computed<OrphanTorrent[]>(() =>
    executableCandidates.value.slice(0, MAX_ORPHAN_DELETE_BATCH)
  )

  const executableBatchOverflow = computed(() =>
    Math.max(0, executableCandidates.value.length - MAX_ORPHAN_DELETE_BATCH)
  )

  const executableHashes = computed(() => executableBatchCandidates.value.map(item => item.hash))

  const executableBytes = computed(() =>
    executableBatchCandidates.value.reduce((acc, item) => acc + (item.size || 0), 0)
  )

  const isPreviewDisconnected = computed(() => previewResult.value?.connection_status === 'disconnected')

  const canConfirmCleanup = computed(() => (
    !previewLoading.value &&
    !cleanupExecuting.value &&
    Boolean(previewResult.value) &&
    previewResult.value?.dry_run === true &&
    executableHashes.value.length > 0 &&
    !isPreviewDisconnected.value &&
    (!deleteFiles.value || confirmDeleteFiles.value)
  ))

  async function fetchHealth() {
    const order = ++healthReqSeq
    healthLoading.value = true
    try {
      const { data } = await request.get('/downloads/qb/health')
      if (order < lastHealthApplied) return
      healthError.value = ''
      health.value = data || null
    } catch (e: any) {
      if (order < lastHealthApplied) return
      healthError.value = e?.response?.data?.error || t('downloads.health.loadFailed')
    } finally {
      lastHealthApplied = Math.max(lastHealthApplied, order)
      if (order === healthReqSeq) {
        healthLoading.value = false
      }
    }
  }

  async function scanOrphans() {
    const order = ++scanReqSeq
    orphanLoading.value = true
    orphanError.value = ''
    showOrphanSection.value = true
    detailsExpanded.value = true
    try {
      const { data } = await request.get('/downloads/orphans', {
        params: { check_local_files: checkLocalFiles.value ? 'true' : 'false' },
      })
      if (order < lastScanApplied) return
      const normalized: OrphanScanReport = {
        ...data,
        orphans: Array.isArray(data?.orphans) ? data.orphans : [],
      }
      orphanReport.value = normalized
      selectedOrphanHashes.value = normalized.orphans
        .filter(item => !item.protected)
        .slice(0, MAX_ORPHAN_DELETE_BATCH)
        .map(item => item.hash)
    } catch (e: any) {
      if (order < lastScanApplied) return
      orphanError.value = e?.response?.data?.error || t('downloads.orphans.scanFailed')
    } finally {
      lastScanApplied = Math.max(lastScanApplied, order)
      if (order === scanReqSeq) {
        orphanLoading.value = false
      }
    }
  }

  function toggleOrphanSelection(hash: string) {
    const target = (orphanReport.value?.orphans || []).find(item => item.hash === hash)
    if (!target || target.protected) return
    if (selectedOrphanSet.value.has(hash)) {
      selectedOrphanHashes.value = selectedOrphanHashes.value.filter(h => h !== hash)
      return
    }
    if (selectedOrphanHashes.value.length >= MAX_ORPHAN_DELETE_BATCH) return
    selectedOrphanHashes.value = [...selectedOrphanHashes.value, hash]
  }

  function selectAllRemovableOrphans() {
    selectedOrphanHashes.value = removableOrphans.value
      .slice(0, MAX_ORPHAN_DELETE_BATCH)
      .map(item => item.hash)
  }

  function clearOrphanSelection() {
    selectedOrphanHashes.value = []
  }

  function buildCleanupPayload(dryRun: boolean, hashes: string[]): OrphanCleanupRequest {
    const payload: OrphanCleanupRequest = {
      dry_run: dryRun,
      delete_files: deleteFiles.value,
      confirm_delete_files: deleteFiles.value ? (dryRun ? true : confirmDeleteFiles.value) : false,
      check_local_files: checkLocalFiles.value,
    }
    if (hashes.length > 0) {
      payload.hashes = hashes
    }
    return payload
  }

  async function runCleanupDryRun() {
    const order = ++previewReqSeq
    previewLoading.value = true
    cleanupError.value = ''
    try {
      const payload = buildCleanupPayload(true, previewRequestHashes.value)
      const { data } = await request.post('/downloads/orphans/cleanup', payload, cleanupSession?.options)
      if (order !== previewReqSeq) return
      previewResult.value = {
        ...data,
        deleted: Array.isArray(data?.deleted) ? data.deleted : [],
        skipped: Array.isArray(data?.skipped) ? data.skipped : [],
        failed: Array.isArray(data?.failed) ? data.failed : [],
        candidates: Array.isArray(data?.candidates) ? data.candidates : [],
      }
    } catch (e: any) {
      if (order !== previewReqSeq) return
      previewResult.value = null
      cleanupError.value = e?.response?.data?.error || t('downloads.orphans.previewFailed')
    } finally {
      if (order === previewReqSeq) {
        previewLoading.value = false
      }
    }
  }

  async function openCleanupPreview() {
    if (previewLoading.value || cleanupExecuting.value) return
    cleanupSession?.abort()
    cleanupSession = bindDialogSession(localStorage, () => closeCleanupModal())
    deleteFiles.value = false
    confirmDeleteFiles.value = false
    cleanupError.value = ''
    previewResult.value = null
    previewRequestHashes.value = selectedOrphanHashes.value.slice(0, MAX_ORPHAN_DELETE_BATCH)
    showCleanupModal.value = true
    await runCleanupDryRun()
  }

  async function onDeleteFilesToggle() {
    confirmDeleteFiles.value = false
    if (!showCleanupModal.value || cleanupExecuting.value) return
    await runCleanupDryRun()
  }

  function closeCleanupModal() {
    if (cleanupExecuting.value) return
    previewReqSeq++
    previewLoading.value = false
    cleanupSession?.abort()
    cleanupSession = null
    showCleanupModal.value = false
  }

  function onDialogCancel(event: Event) {
    if (cleanupExecuting.value) {
      event.preventDefault()
    }
  }

  function onDialogClose() {
    if (showCleanupModal.value && !cleanupExecuting.value) {
      closeCleanupModal()
    }
  }

  async function confirmCleanup() {
    if (!canConfirmCleanup.value) return
    if (cleanupSession && !cleanupSession.active()) return

    const targetHashes = executableHashes.value.slice(0, MAX_ORPHAN_DELETE_BATCH)
    if (targetHashes.length === 0) return

    cleanupExecuting.value = true
    cleanupError.value = ''
    try {
      const payload = buildCleanupPayload(false, targetHashes)
      const { data } = await request.post('/downloads/orphans/cleanup', payload, cleanupSession?.options)
      const normalized: OrphanCleanupResult = {
        ...data,
        deleted: Array.isArray(data?.deleted) ? data.deleted : [],
        skipped: Array.isArray(data?.skipped) ? data.skipped : [],
        failed: Array.isArray(data?.failed) ? data.failed : [],
        candidates: Array.isArray(data?.candidates) ? data.candidates : [],
      }
      lastCleanupResult.value = normalized
      const toastType = normalized.failed.length > 0 ? 'error' : 'success'
      window.showToast?.(normalized.message || t('downloads.orphans.cleanupSuccess'), toastType)
      cleanupSession?.abort()
      cleanupSession = null
      showCleanupModal.value = false
      selectedOrphanHashes.value = []
      onRefreshQueue()
      await Promise.all([fetchHealth(), scanOrphans()])
    } catch (e: any) {
      cleanupError.value = e?.response?.data?.error || t('downloads.orphans.cleanupFailed')
    } finally {
      cleanupExecuting.value = false
    }
  }

  watch(showCleanupModal, open => {
    if (open) {
      cleanupDialog.value?.showModal()
    } else {
      cleanupDialog.value?.close()
    }
  })

  function handleCleanupEscape(e: KeyboardEvent) {
    if (e.key === 'Escape' && showCleanupModal.value && !cleanupExecuting.value) {
      closeCleanupModal()
    }
  }

  function dispose() {
    cleanupSession?.abort()
    cleanupSession = null
  }

  return {
    health,
    healthLoading,
    healthError,
    detailsExpanded,
    orphanReport,
    orphanLoading,
    orphanError,
    checkLocalFiles,
    selectedOrphanHashes,
    showOrphanSection,
    showCleanupModal,
    cleanupDialog,
    previewLoading,
    previewResult,
    previewRequestHashes,
    deleteFiles,
    confirmDeleteFiles,
    cleanupExecuting,
    cleanupError,
    lastCleanupResult,
    healthStats,
    stalledDLCount,
    clientErrorCount,
    stateBreakdown,
    abnormalTasks,
    healthWarnings,
    hasCriticalAlert,
    hasWarningAlert,
    connectionBadge,
    diskBadgeClass,
    removableOrphans,
    selectedOrphanSet,
    selectedOrphanBytes,
    previewSkippedSet,
    executableCandidates,
    executableBatchCandidates,
    executableBatchOverflow,
    executableHashes,
    executableBytes,
    isPreviewDisconnected,
    canConfirmCleanup,
    translateReason,
    formatBlockReason,
    fetchHealth,
    scanOrphans,
    toggleOrphanSelection,
    selectAllRemovableOrphans,
    clearOrphanSelection,
    runCleanupDryRun,
    openCleanupPreview,
    onDeleteFilesToggle,
    closeCleanupModal,
    onDialogCancel,
    onDialogClose,
    confirmCleanup,
    handleCleanupEscape,
    dispose,
  }
}
