<script setup lang="ts">
import { ref, computed, onBeforeUnmount, onMounted, onUnmounted, watch } from 'vue'
import request from '../utils/request'
import { bindDialogSession } from '../utils/dialogSession'
import { useI18n } from 'vue-i18n'
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  HardDrive,
  RefreshCw,
  Search,
  Shield,
  ShieldAlert,
  Trash2,
  Wifi,
  WifiOff,
  X,
} from 'lucide-vue-next'

const { t } = useI18n()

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

interface AbnormalTaskItem {
  task: QueueTaskSummary
  severity: 'critical' | 'warning'
  rawStatus: string
}

const MAX_ORPHAN_DELETE_BATCH = 50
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

const props = withDefaults(defineProps<{
  tasks?: QueueTaskSummary[]
}>(), {
  tasks: () => [],
})

const emit = defineEmits<{
  (e: 'refresh-queue'): void
  (e: 'locate-task', hash: string): void
}>()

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
const cleanupDialog = ref<HTMLDialogElement | null>(null)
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

function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes >= 1e9) return (bytes / 1e9).toFixed(2) + ' GB'
  if (bytes >= 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  if (bytes >= 1e3) return (bytes / 1e3).toFixed(0) + ' KB'
  return `${bytes} B`
}

function formatProgress(progress?: number): string {
  if (!Number.isFinite(progress)) return '0%'
  const pct = Math.min(100, Math.max(0, Math.round((progress || 0) * 100)))
  return `${pct}%`
}

function formatTime(iso?: string): string {
  if (!iso) return ''
  const dt = new Date(iso)
  if (Number.isNaN(dt.getTime())) return iso
  return dt.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}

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

function isAlertStateKey(stateKey: string): 'critical' | 'warning' | 'normal' {
  const lower = stateKey.toLowerCase()
  if (CRITICAL_STATES.has(lower)) return 'critical'
  if (STALLED_STATES.has(lower)) return 'warning'
  return 'normal'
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
  for (const task of props.tasks || []) {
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
    emit('refresh-queue')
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

onMounted(() => {
  void fetchHealth()
  window.addEventListener?.('keydown', handleCleanupEscape)
})

onBeforeUnmount(() => {
  window.removeEventListener?.('keydown', handleCleanupEscape)
})

onUnmounted(() => {
  cleanupSession?.abort()
  cleanupSession = null
})

defineExpose({
  fetchHealth,
  scanOrphans,
})
</script>

<template>
  <section
    class="v2-panel overflow-hidden transition-colors"
    :class="hasCriticalAlert ? 'border-red-500/35' : (hasWarningAlert ? 'border-amber-500/30' : '')"
  >
    <!-- 顶部健康状态与操作条 -->
    <div class="p-4 sm:px-5 flex flex-col lg:flex-row lg:items-center justify-between gap-3">
      <div class="flex items-start sm:items-center gap-3 min-w-0">
        <div
          class="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 border"
          :class="hasCriticalAlert
            ? 'bg-red-500/15 text-red-400 border-red-500/35'
            : (hasWarningAlert
              ? 'bg-amber-500/15 text-amber-400 border-amber-500/35'
              : 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25')"
        >
          <ShieldAlert v-if="hasCriticalAlert" :size="17" />
          <AlertTriangle v-else-if="hasWarningAlert" :size="17" />
          <Activity v-else :size="17" />
        </div>

        <div class="min-w-0 space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-bold text-[var(--v2-ink)]">
              {{ $t('downloads.health.title') }}
            </h2>
            <span
              v-if="health"
              class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border text-[11px] font-mono font-semibold"
              :class="connectionBadge.cls"
            >
              <Wifi v-if="connectionBadge.online" :size="11" />
              <WifiOff v-else :size="11" />
              <span>{{ connectionBadge.label }}</span>
            </span>
            <span v-if="health?.downloader" class="v2-pill font-mono text-[11px]">
              {{ health.downloader }}<template v-if="health.version"> {{ health.version }}</template>
            </span>
            <span
              v-if="health && health.connection_status !== 'unsupported' && health.connected"
              class="v2-pill font-mono text-[11px]"
              :class="health.dht_nodes < 10 ? 'border-amber-500/40 text-amber-400' : ''"
            >
              DHT {{ health.dht_nodes }}
            </span>
            <span v-if="health?.checked_at" class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">
              {{ formatTime(health.checked_at) }}
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)]">
            {{ $t('downloads.health.subtitle') }}
          </p>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="healthLoading"
          @click="fetchHealth"
        >
          <RefreshCw :size="12" :class="{ 'animate-spin': healthLoading }" />
          <span>{{ $t('downloads.health.inspect') }}</span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="orphanLoading"
          @click="scanOrphans"
        >
          <Search :size="12" :class="{ 'animate-pulse': orphanLoading }" />
          <span>{{ $t('downloads.orphans.scanBtn') }}</span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-sm border-red-500/35 text-red-400 hover:bg-red-500/12 hover:border-red-500/50"
          :disabled="previewLoading || cleanupExecuting"
          @click="openCleanupPreview"
        >
          <Trash2 :size="12" />
          <span>{{ $t('downloads.orphans.cleanupBtn') }}</span>
          <span v-if="selectedOrphanHashes.length > 0" class="font-mono text-[10px] opacity-85">
            ({{ selectedOrphanHashes.length }})
          </span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-ghost v2-btn-sm w-7 h-7 px-0"
          :aria-expanded="detailsExpanded"
          :title="detailsExpanded ? $t('downloads.health.collapse') : $t('downloads.health.expand')"
          @click="detailsExpanded = !detailsExpanded"
        >
          <ChevronUp v-if="detailsExpanded" :size="14" />
          <ChevronDown v-else :size="14" />
        </button>
      </div>
    </div>

    <!-- 健康巡检请求失败提示 -->
    <div v-if="healthError" role="alert" class="mx-4 sm:mx-5 mb-4 p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs flex items-center justify-between gap-2">
      <div class="flex items-center gap-2 min-w-0">
        <AlertTriangle :size="14" class="shrink-0" />
        <span class="truncate">{{ healthError }}</span>
      </div>
      <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="healthError = ''">
        <X :size="13" />
      </button>
    </div>

    <!-- 核心健康指标摘要条 -->
    <div v-if="health" class="px-4 sm:px-5 pb-4 space-y-3">
      <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2.5">
        <!-- 活跃 -->
        <div class="v2-panel-muted px-3 py-2.5">
          <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.health.stats.active') }}</div>
          <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
            <span class="text-base font-bold" :class="healthStats.active > 0 ? 'text-emerald-400' : 'text-[var(--v2-ink)]'">
              {{ healthStats.active }}
            </span>
            <span class="text-[10px] text-[var(--v2-ink-subtle)]">/ {{ healthStats.total }}</span>
          </div>
        </div>

        <!-- 死种 / stalledDL -->
        <div
          class="rounded-xl border px-3 py-2.5 transition-colors"
          :class="healthStats.stalled > 0
            ? 'border-red-500/40 bg-red-500/12 text-red-400'
            : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
        >
          <div class="text-[11px] truncate" :class="healthStats.stalled > 0 ? 'text-red-400 font-semibold' : 'text-[var(--v2-ink-muted)]'">
            {{ $t('downloads.health.stats.stalled') }}
          </div>
          <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
            <span class="text-base font-bold" :class="healthStats.stalled > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'">
              {{ healthStats.stalled }}
            </span>
            <span v-if="stalledDLCount > 0" class="text-[10px] font-semibold text-red-400">
              stalledDL {{ stalledDLCount }}
            </span>
          </div>
        </div>

        <!-- 文件缺失 / missingFiles -->
        <div
          class="rounded-xl border px-3 py-2.5 transition-colors"
          :class="healthStats.missing_files > 0
            ? 'border-red-500/50 bg-red-500/15 text-red-400'
            : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
        >
          <div class="text-[11px] truncate" :class="healthStats.missing_files > 0 ? 'text-red-400 font-semibold' : 'text-[var(--v2-ink-muted)]'">
            {{ $t('downloads.health.stats.missingFiles') }}
          </div>
          <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
            <span class="text-base font-bold" :class="healthStats.missing_files > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'">
              {{ healthStats.missing_files }}
            </span>
            <span v-if="healthStats.missing_files > 0" class="text-[10px] font-semibold text-red-400">
              missingFiles
            </span>
          </div>
        </div>

        <!-- 错误任务 -->
        <div
          class="rounded-xl border px-3 py-2.5 transition-colors"
          :class="clientErrorCount > 0
            ? 'border-red-500/45 bg-red-500/12 text-red-400'
            : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
        >
          <div class="text-[11px] truncate" :class="clientErrorCount > 0 ? 'text-red-400 font-semibold' : 'text-[var(--v2-ink-muted)]'">
            {{ $t('downloads.health.stats.clientError') }}
          </div>
          <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
            <span class="text-base font-bold" :class="clientErrorCount > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'">
              {{ clientErrorCount }}
            </span>
            <span v-if="healthStats.checking > 0" class="text-[10px] text-sky-400">
              {{ $t('downloads.status.checking') }} {{ healthStats.checking }}
            </span>
          </div>
        </div>

        <!-- 暂停 / 做种停滞 -->
        <div class="v2-panel-muted px-3 py-2.5">
          <div class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.health.stats.paused') }}</div>
          <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
            <span class="text-base font-bold text-[var(--v2-ink)]">{{ healthStats.paused }}</span>
            <span v-if="healthStats.stalled_upload > 0" class="text-[10px] text-[var(--v2-ink-subtle)]">
              stalledUP {{ healthStats.stalled_upload }}
            </span>
          </div>
        </div>

        <!-- 磁盘剩余空间 -->
        <div
          class="rounded-xl border px-3 py-2.5"
          :class="diskBadgeClass"
          :title="health.disk?.message || health.disk?.path || ''"
        >
          <div class="flex items-center gap-1 text-[11px]">
            <HardDrive :size="11" class="shrink-0" />
            <span class="truncate">{{ $t('downloads.health.stats.diskFree') }}</span>
          </div>
          <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
            <span class="text-base font-bold">
              {{ health.disk?.source && health.disk.source !== 'none' ? `${health.disk.free_gb.toFixed(1)} GB` : '--' }}
            </span>
            <span v-if="health.disk?.used_percent" class="text-[10px] opacity-80">
              {{ Math.round(health.disk.used_percent) }}%
            </span>
          </div>
        </div>
      </div>

      <!-- 原始状态分布标签 -->
      <div v-if="stateBreakdown.length > 0" class="flex flex-wrap items-center gap-1.5">
        <span class="text-[11px] text-[var(--v2-ink-subtle)] mr-1">{{ $t('downloads.health.byState') }}</span>
        <span
          v-for="[stateKey, count] in stateBreakdown"
          :key="stateKey"
          class="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border font-mono text-[11px]"
          :class="isAlertStateKey(stateKey) === 'critical'
            ? 'bg-red-500/15 text-red-400 border-red-500/35 font-semibold'
            : (isAlertStateKey(stateKey) === 'warning'
              ? 'bg-red-500/10 text-red-400 border-red-500/30 font-semibold'
              : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]')"
        >
          <span>{{ stateKey }}</span>
          <span class="opacity-80">{{ count }}</span>
        </span>
      </div>

      <!-- 告警横幅 -->
      <div
        v-if="healthWarnings.length > 0"
        role="alert"
        class="rounded-xl border p-3 space-y-1.5"
        :class="hasCriticalAlert
          ? 'border-red-500/40 bg-red-500/10 text-red-400'
          : 'border-amber-500/35 bg-amber-500/10 text-amber-400'"
      >
        <div class="flex items-center gap-1.5 text-xs font-semibold">
          <AlertTriangle :size="13" class="shrink-0" />
          <span>{{ $t('downloads.health.warningsTitle', { count: healthWarnings.length }) }}</span>
        </div>
        <ul class="space-y-1 pl-5 list-disc text-xs opacity-90">
          <li v-for="(warn, idx) in healthWarnings" :key="idx">{{ warn }}</li>
        </ul>
      </div>
    </div>

    <!-- 展开详情区域：异常任务列表 + 清理结果 + 孤儿种子面板 -->
    <div v-if="detailsExpanded" class="border-t border-[var(--v2-border)] divide-y divide-[var(--v2-border)]">
      <!-- 异常任务列表（stalledDL / metaDL / missingFiles / error） -->
      <div class="p-4 sm:px-5 space-y-2.5">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <h3 class="text-xs font-bold text-[var(--v2-ink)]">
              {{ $t('downloads.health.abnormalTitle') }}
            </h3>
            <span
              class="inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-mono font-semibold border"
              :class="abnormalTasks.length > 0
                ? 'bg-red-500/15 text-red-400 border-red-500/35'
                : 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25'"
            >
              {{ abnormalTasks.length }}
            </span>
          </div>
          <span class="text-[11px] text-[var(--v2-ink-subtle)]">
            {{ $t('downloads.health.abnormalHint') }}
          </span>
        </div>

        <div v-if="abnormalTasks.length === 0" class="flex items-center gap-2 text-xs text-emerald-400/90 py-1">
          <CheckCircle2 :size="14" class="shrink-0" />
          <span>{{ $t('downloads.health.abnormalEmpty') }}</span>
        </div>

        <div v-else class="space-y-2 max-h-60 overflow-y-auto pr-0.5">
          <div
            v-for="item in abnormalTasks"
            :key="item.task.hash"
            class="v2-panel-muted px-3 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2"
            :class="item.severity === 'critical' ? 'border-red-500/35' : 'border-amber-500/30'"
          >
            <div class="min-w-0 flex-1 space-y-0.5">
              <div class="flex items-center gap-2 min-w-0">
                <span
                  class="shrink-0 px-2 py-0.5 rounded-md border font-mono text-[11px] font-semibold"
                  :class="item.severity === 'critical'
                    ? 'bg-red-500/15 text-red-400 border-red-500/40'
                    : 'bg-amber-500/15 text-amber-400 border-amber-500/35'"
                >
                  {{ item.rawStatus }}
                </span>
                <span class="text-xs font-semibold text-[var(--v2-ink)] truncate" :title="item.task.name">
                  {{ item.task.name }}
                </span>
              </div>
              <div class="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--v2-ink-subtle)]">
                <span>#{{ item.task.hash.slice(0, 8) }}</span>
                <span>•</span>
                <span>{{ formatSize(item.task.done) }} / {{ formatSize(item.task.size) }} ({{ formatProgress(item.task.progress) }})</span>
                <template v-if="item.task.save_path">
                  <span>•</span>
                  <span class="truncate max-w-xs">{{ item.task.save_path }}</span>
                </template>
              </div>
            </div>

            <button
              type="button"
              class="v2-btn v2-btn-sm shrink-0 self-end sm:self-center"
              @click="emit('locate-task', item.task.hash)"
            >
              <span>{{ $t('downloads.health.locateTask') }}</span>
              <ArrowRight :size="12" />
            </button>
          </div>
        </div>
      </div>

      <!-- 最近一次清理执行结果反馈 -->
      <div v-if="lastCleanupResult" class="px-4 sm:px-5 py-3 bg-[var(--v2-surface-2)]/60">
        <div class="flex items-start justify-between gap-3">
          <div class="space-y-1 text-xs min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span
                class="font-semibold"
                :class="lastCleanupResult.failed.length > 0 ? 'text-amber-400' : 'text-emerald-400'"
              >
                {{ $t('downloads.orphans.lastResultTitle') }}
              </span>
              <span class="font-mono text-[11px] text-[var(--v2-ink-muted)]">
                {{ $t('downloads.orphans.lastResultCounts', {
                  deleted: lastCleanupResult.deleted.length,
                  skipped: lastCleanupResult.skipped.length,
                  failed: lastCleanupResult.failed.length,
                }) }}
              </span>
            </div>
            <p class="text-[var(--v2-ink-muted)]">{{ lastCleanupResult.message }}</p>
            <ul v-if="lastCleanupResult.failed.length > 0" class="space-y-0.5 text-red-400 font-mono text-[11px]">
              <li v-for="fail in lastCleanupResult.failed" :key="fail.hash">
                #{{ fail.hash.slice(0, 8) }} {{ fail.name || '' }} — {{ fail.error }}
              </li>
            </ul>
          </div>
          <button type="button" class="p-1 rounded hover:bg-[var(--v2-surface-3)]" @click="lastCleanupResult = null">
            <X :size="13" />
          </button>
        </div>
      </div>

      <!-- 孤儿种子扫描与清单区域 -->
      <div v-if="showOrphanSection || orphanReport || orphanError" class="p-4 sm:px-5 space-y-3">
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="text-xs font-bold text-[var(--v2-ink)]">
              {{ $t('downloads.orphans.title') }}
            </h3>
            <template v-if="orphanReport">
              <span class="v2-pill font-mono text-[11px]">
                {{ $t('downloads.orphans.summary.detected', { count: orphanReport.orphan_count }) }}
              </span>
              <span
                class="inline-flex items-center px-2 py-0.5 rounded-full border font-mono text-[11px] font-semibold"
                :class="orphanReport.removable_count > 0
                  ? 'bg-red-500/12 text-red-400 border-red-500/35'
                  : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]'"
              >
                {{ $t('downloads.orphans.summary.removable', { count: orphanReport.removable_count }) }}
              </span>
              <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border border-[var(--v2-border)] bg-[var(--v2-surface-2)] font-mono text-[11px] text-[var(--v2-ink-muted)]">
                <Shield :size="10" />
                <span>{{ $t('downloads.orphans.summary.protected', { count: orphanReport.protected_count }) }}</span>
              </span>
              <span class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">
                {{ formatSize(orphanReport.total_bytes) }}
              </span>
            </template>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <label class="inline-flex items-center gap-1.5 text-[11px] text-[var(--v2-ink-muted)] cursor-pointer select-none">
              <input
                v-model="checkLocalFiles"
                type="checkbox"
                class="checkbox checkbox-xs checkbox-primary"
                :disabled="orphanLoading"
              />
              <span>{{ $t('downloads.orphans.checkLocalFiles') }}</span>
            </label>

            <button
              v-if="removableOrphans.length > 0"
              type="button"
              class="v2-btn v2-btn-ghost v2-btn-sm"
              @click="selectAllRemovableOrphans"
            >
              {{ $t('downloads.orphans.selectRemovable') }}
            </button>

            <button
              v-if="selectedOrphanHashes.length > 0"
              type="button"
              class="v2-btn v2-btn-ghost v2-btn-sm"
              @click="clearOrphanSelection"
            >
              {{ $t('downloads.orphans.clearSelection') }}
            </button>
          </div>
        </div>

        <div v-if="orphanError" role="alert" class="p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs flex items-center justify-between gap-2">
          <span>{{ orphanError }}</span>
          <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="orphanError = ''">
            <X :size="13" />
          </button>
        </div>

        <div v-else-if="orphanLoading && !orphanReport" class="h-16 v2-panel-muted animate-pulse"></div>

        <div v-else-if="orphanReport && orphanReport.orphans.length === 0" class="flex items-center gap-2 text-xs text-emerald-400/90 py-1">
          <CheckCircle2 :size="14" class="shrink-0" />
          <span>{{ $t('downloads.orphans.empty') }}</span>
        </div>

        <template v-else-if="orphanReport">
          <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-[var(--v2-ink-muted)]">
            <span class="font-mono">
              {{ $t('downloads.orphans.selectedInfo', {
                count: selectedOrphanHashes.length,
                max: MAX_ORPHAN_DELETE_BATCH,
                size: formatSize(selectedOrphanBytes),
              }) }}
            </span>
            <span v-if="orphanReport.scanned_at" class="font-mono text-[var(--v2-ink-subtle)]">
              {{ $t('downloads.orphans.scannedAt', { time: formatTime(orphanReport.scanned_at) }) }}
            </span>
          </div>

          <div class="space-y-2 max-h-72 overflow-y-auto pr-0.5">
            <label
              v-for="orphan in orphanReport.orphans"
              :key="orphan.hash"
              class="v2-panel-muted px-3 py-2.5 flex items-start gap-3 transition-colors"
              :class="orphan.protected
                ? 'opacity-75 cursor-not-allowed'
                : 'cursor-pointer hover:border-[var(--v2-border-strong)]'"
            >
              <input
                type="checkbox"
                class="checkbox checkbox-xs checkbox-error mt-1 shrink-0"
                :checked="selectedOrphanSet.has(orphan.hash)"
                :disabled="orphan.protected || (!selectedOrphanSet.has(orphan.hash) && selectedOrphanHashes.length >= MAX_ORPHAN_DELETE_BATCH)"
                @change="toggleOrphanSelection(orphan.hash)"
              />

              <div class="min-w-0 flex-1 space-y-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="text-xs font-semibold text-[var(--v2-ink)] break-all">{{ orphan.name }}</span>
                  <span class="px-1.5 py-0.5 rounded border border-[var(--v2-border)] bg-[var(--v2-surface)] font-mono text-[10px] text-[var(--v2-ink-muted)]">
                    {{ orphan.status }}
                  </span>
                  <span
                    v-for="reason in orphan.reasons"
                    :key="reason"
                    class="px-1.5 py-0.5 rounded border text-[10px] font-semibold"
                    :class="reason === 'missing_files'
                      ? 'bg-red-500/15 text-red-400 border-red-500/35'
                      : 'bg-amber-500/15 text-amber-400 border-amber-500/35'"
                  >
                    {{ translateReason(reason) }}
                  </span>
                  <span
                    v-if="orphan.protected"
                    class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-sky-500/35 bg-sky-500/12 text-sky-400 text-[10px] font-semibold"
                  >
                    <Shield :size="10" />
                    <span>{{ $t('downloads.orphans.protectedBadge') }}</span>
                  </span>
                </div>

                <div class="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--v2-ink-subtle)]">
                  <span>#{{ orphan.hash.slice(0, 8) }}</span>
                  <span>•</span>
                  <span>{{ formatSize(orphan.size) }}</span>
                  <span>•</span>
                  <span>{{ formatProgress(orphan.progress) }}</span>
                  <template v-if="orphan.category">
                    <span>•</span>
                    <span>{{ orphan.category }}</span>
                  </template>
                </div>

                <div
                  v-if="orphan.protected && orphan.protected_reasons?.length"
                  class="text-[11px] text-sky-400/90"
                >
                  {{ $t('downloads.orphans.protectedReasonPrefix') }}
                  {{ orphan.protected_reasons.map(translateReason).join(' · ') }}
                </div>
              </div>
            </label>
          </div>
        </template>
      </div>
    </div>

    <!-- 两步防误删清理确认弹窗（Step 1 dry_run=true 预览 -> Step 2 用户确认后 dry_run=false 执行） -->
    <dialog
      ref="cleanupDialog"
      role="dialog"
      aria-modal="true"
      class="modal"
      aria-labelledby="qb-orphan-cleanup-title"
      @cancel="onDialogCancel"
      @close="onDialogClose"
    >
      <div class="modal-box max-w-2xl max-h-[90vh] overflow-y-auto space-y-4">
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <h3 id="qb-orphan-cleanup-title" class="text-base font-bold text-[var(--v2-ink)] truncate">
              {{ $t('downloads.orphans.modal.title') }}
            </h3>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">
              {{ $t('downloads.orphans.modal.subtitle') }}
            </p>
          </div>
          <button
            type="button"
            class="p-1 rounded hover:bg-[var(--v2-surface-2)]"
            :disabled="cleanupExecuting"
            @click="closeCleanupModal"
          >
            <X :size="14" />
          </button>
        </div>

        <!-- Dry-Run 预览加载中 -->
        <div v-if="previewLoading" class="py-8 text-center space-y-2">
          <span class="loading loading-spinner loading-md text-[var(--v2-accent)]"></span>
          <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.previewing') }}</p>
        </div>

        <!-- 错误提示 -->
        <div v-if="cleanupError" role="alert" class="p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs">
          {{ cleanupError }}
        </div>

        <!-- Dry-Run 预览结果与二次确认区 -->
        <template v-if="previewResult && !previewLoading">
          <div class="rounded-xl border border-sky-500/30 bg-sky-500/10 text-sky-300 px-3 py-2 text-xs">
            {{ previewResult.message }}
          </div>

          <div
            v-if="isPreviewDisconnected"
            role="alert"
            class="rounded-xl border border-red-500/45 bg-red-500/12 text-red-400 px-3 py-2.5 text-xs font-semibold flex items-center gap-2"
          >
            <WifiOff :size="14" class="shrink-0" />
            <span>{{ $t('downloads.orphans.modal.disconnectedGuard') }}</span>
          </div>

          <!-- 影响摘要 3 卡 -->
          <div class="grid grid-cols-3 gap-2.5">
            <div class="v2-panel-muted p-3">
              <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.willDelete') }}</div>
              <div
                class="text-lg font-bold font-mono tabular-nums mt-0.5"
                :class="executableBatchCandidates.length > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'"
              >
                {{ executableBatchCandidates.length }}
              </div>
            </div>
            <div class="v2-panel-muted p-3">
              <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.impactSpace') }}</div>
              <div class="text-lg font-bold font-mono tabular-nums text-[var(--v2-ink)] mt-0.5">
                {{ formatSize(executableBytes) }}
              </div>
            </div>
            <div class="v2-panel-muted p-3">
              <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.willSkip') }}</div>
              <div class="text-lg font-bold font-mono tabular-nums text-sky-400 mt-0.5">
                {{ previewResult.skipped.length }}
              </div>
            </div>
          </div>

          <p v-if="executableBatchOverflow > 0" class="text-[11px] text-amber-400">
            {{ $t('downloads.orphans.modal.batchLimitHint', {
              max: MAX_ORPHAN_DELETE_BATCH,
              overflow: executableBatchOverflow,
            }) }}
          </p>

          <!-- 待清理影响清单 -->
          <div class="space-y-1.5">
            <div class="text-xs font-semibold text-[var(--v2-ink)]">
              {{ $t('downloads.orphans.modal.impactListTitle', { count: executableBatchCandidates.length }) }}
            </div>
            <div v-if="executableBatchCandidates.length === 0" class="v2-panel-muted p-3 text-xs text-[var(--v2-ink-muted)]">
              {{ $t('downloads.orphans.modal.noExecutable') }}
            </div>
            <div v-else class="max-h-52 overflow-y-auto space-y-1.5 pr-0.5">
              <div
                v-for="item in executableBatchCandidates"
                :key="item.hash"
                class="v2-panel-muted px-3 py-2 flex items-center justify-between gap-2 text-xs"
              >
                <div class="min-w-0 flex-1">
                  <div class="font-semibold text-[var(--v2-ink)] truncate" :title="item.name">{{ item.name }}</div>
                  <div class="text-[11px] font-mono text-[var(--v2-ink-subtle)] flex flex-wrap items-center gap-1.5">
                    <span>#{{ item.hash.slice(0, 8) }}</span>
                    <span>•</span>
                    <span>{{ item.status }}</span>
                    <span>•</span>
                    <span>{{ item.reasons.map(translateReason).join(' / ') }}</span>
                  </div>
                </div>
                <span class="font-mono text-[11px] text-[var(--v2-ink-muted)] shrink-0">
                  {{ formatSize(item.size) }}
                </span>
              </div>
            </div>
          </div>

          <!-- 后端拦截跳过清单 -->
          <div v-if="previewResult.skipped.length > 0" class="space-y-1.5">
            <div class="text-xs font-semibold text-[var(--v2-ink-muted)]">
              {{ $t('downloads.orphans.modal.skippedListTitle', { count: previewResult.skipped.length }) }}
            </div>
            <div class="max-h-32 overflow-y-auto space-y-1 pr-0.5">
              <div
                v-for="item in previewResult.skipped"
                :key="`${item.hash}-${item.reason}`"
                class="px-2.5 py-1.5 rounded-lg bg-[var(--v2-surface-2)]/70 border border-[var(--v2-border)] text-[11px] flex items-center justify-between gap-2"
              >
                <span class="truncate text-[var(--v2-ink-muted)]">
                  #{{ item.hash.slice(0, 8) }} {{ item.name || '' }}
                </span>
                <span class="text-sky-400 shrink-0">{{ formatBlockReason(item.reason) }}</span>
              </div>
            </div>
          </div>

          <!-- 可选删除物理文件二次确认防线（默认关闭） -->
          <div class="space-y-2 pt-1">
            <label class="flex items-center gap-2.5 p-2.5 v2-panel-muted cursor-pointer">
              <input
                v-model="deleteFiles"
                type="checkbox"
                class="checkbox checkbox-error checkbox-xs"
                :disabled="cleanupExecuting || previewLoading"
                @change="onDeleteFilesToggle"
              />
              <span class="text-xs font-semibold text-[var(--v2-ink)]">
                {{ $t('downloads.orphans.modal.deleteFilesLabel') }}
              </span>
            </label>

            <label
              v-if="deleteFiles"
              class="flex items-start gap-2.5 p-2.5 rounded-xl border border-red-500/45 bg-red-500/10 cursor-pointer"
            >
              <input
                v-model="confirmDeleteFiles"
                type="checkbox"
                class="checkbox checkbox-error checkbox-xs mt-0.5"
                :disabled="cleanupExecuting || previewLoading"
              />
              <span class="text-xs font-semibold text-red-400 leading-relaxed">
                {{ $t('downloads.orphans.modal.confirmDeleteFilesLabel') }}
              </span>
            </label>
          </div>
        </template>

        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            class="v2-btn v2-btn-ghost v2-btn-sm"
            :disabled="cleanupExecuting"
            @click="closeCleanupModal"
          >
            {{ $t('downloads.action.cancel') }}
          </button>
          <button
            type="button"
            class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white hover:bg-red-600 hover:border-red-600"
            :disabled="!canConfirmCleanup"
            @click="confirmCleanup"
          >
            <span v-if="cleanupExecuting" class="loading loading-spinner loading-xs"></span>
            <span v-else>
              {{ $t('downloads.orphans.modal.confirmBtn', { count: executableHashes.length }) }}
            </span>
          </button>
        </div>
      </div>
      <div class="modal-backdrop" @click="!cleanupExecuting && closeCleanupModal()"></div>
    </dialog>
  </section>
</template>
