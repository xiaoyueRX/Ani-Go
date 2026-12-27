<script setup lang="ts">
import { ref, reactive, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Database,
  Play,
  RefreshCw,
  Save,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Trash2,
  Tv,
  Wifi,
} from 'lucide-vue-next'

const props = defineProps<{
  bgmRefreshTick?: number
}>()

const { t } = useI18n()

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

const loading = ref(false)
const hasLoaded = ref(false)
const panelError = ref('')

// 1. BGM Token 守护状态
const bgmStatus = ref<BGMTokenStatus>({
  status: 'unconfigured',
  configured: false,
})
const checkingBgm = ref(false)

// 2. 媒体服务器适配器与双向同步配置
const syncForm = reactive({
  adapter: 'disabled' as MediaServerAdapterType,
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
  sync_direction: 'bidirectional' as 'bidirectional' | 'push',
  sync_interval: '30m',
  bgm_token_check_interval: '6h',
  history_count: 0,
})
const savingSync = ref(false)
const testingMedia = ref(false)
const runningSync = ref(false)
const connectionTestResult = ref<ConnectionTestResult | null>(null)
const lastSyncReport = ref<MediaSyncReport | null>(null)

// 3. 看完/入库超期自动清旧种配置
const cleanupForm = reactive({
  enabled: false,
  dry_run: true,
  mode: 'watched_and_seeded' as SeedCleanupMode,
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

function parseRootsText(raw: string): string[] {
  return raw
    .split(/[\n,;]+/)
    .map(s => s.trim())
    .filter(Boolean)
}

function formatBytes(bytes: number): string {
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

function applySyncConfigView(data: Partial<MediaSyncConfigView>) {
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
  if (data.last_report !== undefined) lastSyncReport.value = data.last_report || null
}

function applyCleanupConfig(data: Partial<SeedCleanupConfig>) {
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
  if (data.last_report !== undefined) lastCleanupReport.value = data.last_report || null
}

function buildSyncPayload() {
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

function buildCleanupPayload() {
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

function emitBgmStatusUpdated(status: string | undefined) {
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined' && status) {
    window.dispatchEvent?.(new CustomEvent('anigo-bgm-token-status-updated', { detail: { status } }))
  }
}

async function fetchBgmStatus() {
  try {
    const { data } = await request.get('/bgm/token/status')
    if (data && typeof data === 'object') {
      bgmStatus.value = data
      emitBgmStatusUpdated(data.status)
    }
  } catch (err: any) {
    panelError.value = err?.response?.data?.error || t('settings.syncCleanup.loadFailed')
  }
}

async function loadAll() {
  loading.value = true
  panelError.value = ''
  try {
    const [bgmRes, syncRes, cleanupRes] = await Promise.all([
      request.get('/bgm/token/status'),
      request.get('/mediasync/config'),
      request.get('/seedcleanup/config'),
    ])
    if (bgmRes?.data) {
      bgmStatus.value = bgmRes.data
      emitBgmStatusUpdated(bgmRes.data.status)
    }
    if (syncRes?.data) applySyncConfigView(syncRes.data)
    if (cleanupRes?.data) applyCleanupConfig(cleanupRes.data)
  } catch (err: any) {
    panelError.value = err?.response?.data?.error || t('settings.syncCleanup.loadFailed')
  } finally {
    loading.value = false
    hasLoaded.value = true
  }
}

async function checkBgmToken() {
  if (checkingBgm.value) return
  checkingBgm.value = true
  panelError.value = ''
  try {
    const { data } = await request.post('/bgm/token/check', {})
    bgmStatus.value = data
    emitBgmStatusUpdated(data?.status)
    if (data.status === 'valid') {
      window.showToast?.(t('settings.syncCleanup.bgmCheckValidToast'), 'success')
    } else if (data.status === 'expired') {
      window.showToast?.(t('settings.syncCleanup.bgmCheckExpiredToast'), 'error')
    } else {
      window.showToast?.(t('settings.syncCleanup.bgmCheckUnconfiguredToast'), 'info')
    }
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.syncCleanup.bgmCheckFailed')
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
  try {
    const { data } = await request.put('/mediasync/config', buildSyncPayload())
    applySyncConfigView(data)
    window.showToast?.(t('settings.syncCleanup.syncConfigSaved'), 'success')
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.syncCleanup.saveFailed')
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
  connectionTestResult.value = null
  try {
    const { data } = await request.post('/mediasync/test', buildSyncPayload())
    connectionTestResult.value = data
    window.showToast?.(data.message || (data.ok ? t('settings.testSuccess') : t('settings.testFailed')), data.ok ? 'success' : 'error')
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.testFailed')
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
  try {
    const { data } = await request.post('/mediasync/run', {})
    lastSyncReport.value = data
    if (data?.bgm_token_status) {
      bgmStatus.value = { ...bgmStatus.value, status: data.bgm_token_status }
    }
    window.showToast?.(data.message || t('settings.syncCleanup.syncDone'), data.failed_count > 0 ? 'error' : 'success')
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.syncCleanup.syncFailed')
    if (err?.response?.data?.report) {
      lastSyncReport.value = err.response.data.report
    }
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
  try {
    const { data } = await request.put('/seedcleanup/config', buildCleanupPayload())
    applyCleanupConfig(data)
    window.showToast?.(t('settings.syncCleanup.cleanupConfigSaved'), 'success')
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.syncCleanup.saveFailed')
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
  showExecuteConfirm.value = false
  try {
    const { data } = await request.post('/seedcleanup/preview', buildCleanupPayload())
    lastCleanupReport.value = data
    showCandidateList.value = true
    window.showToast?.(data.message || t('settings.syncCleanup.previewDone'), 'success')
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.syncCleanup.previewFailed')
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
  try {
    const payload = { ...buildCleanupPayload(), dry_run: false }
    const { data } = await request.post('/seedcleanup/run', payload)
    lastCleanupReport.value = data
    showExecuteConfirm.value = false
    showCandidateList.value = true
    window.showToast?.(data.message || t('settings.syncCleanup.executeDone'), data.failed_count > 0 ? 'error' : 'success')
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('settings.syncCleanup.executeFailed')
    panelError.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    executingCleanup.value = false
  }
}

watch(() => props.bgmRefreshTick, (val, prev) => {
  if (val !== undefined && val !== prev) {
    void fetchBgmStatus()
  }
})

onMounted(() => {
  void loadAll()
})

defineExpose({
  loading,
  panelError,
  bgmStatus,
  bgmBadgeLabel,
  syncForm,
  cleanupForm,
  connectionTestResult,
  lastSyncReport,
  lastCleanupReport,
  showExecuteConfirm,
  showCandidateList,
  loadAll,
  fetchBgmStatus,
  checkBgmToken,
  saveSyncConfig,
  testMediaConnection,
  runMediaSync,
  saveCleanupConfig,
  previewSeedCleanup,
  executeSeedCleanup,
})
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-6">
    <!-- 顶部标题 + BGM Token 守护徽章 -->
    <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-4 border-b border-[var(--v2-border)] pb-4">
      <div class="flex items-start gap-3 min-w-0">
        <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
          <Sparkles :size="20" />
        </div>
        <div class="min-w-0 space-y-1">
          <div class="flex items-center gap-2 flex-wrap">
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.syncCleanup.title') }}</h3>
            <span
              class="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-semibold border"
              :class="bgmBadgeTone"
            >
              <CheckCircle2 v-if="bgmStatus.status === 'valid'" :size="12" />
              <AlertTriangle v-else-if="bgmStatus.status === 'expired'" :size="12" />
              <ShieldAlert v-else :size="12" />
              <span>{{ bgmBadgeLabel }}</span>
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.syncCleanup.desc') }}</p>
          <p v-if="bgmStatus.message" class="text-[11px] text-[var(--v2-ink-subtle)]">
            {{ bgmStatus.message }}
            <span v-if="bgmStatus.last_checked_at" class="font-mono ml-1.5">({{ bgmStatus.last_checked_at }})</span>
          </p>
        </div>
      </div>

      <button
        type="button"
        class="v2-btn v2-btn-sm shrink-0"
        :disabled="checkingBgm"
        @click="checkBgmToken"
      >
        <RefreshCw :size="13" :class="{ 'animate-spin': checkingBgm }" />
        <span>{{ checkingBgm ? $t('settings.syncCleanup.checkingBgm') : $t('settings.syncCleanup.checkBgmNow') }}</span>
      </button>
    </div>


    <div v-if="bgmStatus.status === 'expired'" class="rounded-xl border border-amber-500/35 bg-amber-500/10 px-4 py-3 space-y-1.5 text-xs text-amber-300">
      <div class="font-bold flex items-center gap-2">
        <AlertTriangle :size="14" class="shrink-0" />
        <span>{{ $t('settings.syncCleanup.bgmGuideTitle') }}</span>
      </div>
      <ol class="list-decimal list-inside space-y-1 text-[11px] opacity-90 pl-1">
        <li>{{ $t('settings.syncCleanup.bgmGuideStep1') }}</li>
        <li>{{ $t('settings.syncCleanup.bgmGuideStep2') }}</li>
        <li>{{ $t('settings.syncCleanup.bgmGuideStep3') }}</li>
      </ol>
    </div>

    <div v-if="panelError" class="rounded-xl border border-red-500/35 bg-red-500/10 px-3.5 py-2.5 text-xs text-red-400 flex flex-wrap items-center justify-between gap-2">
      <span class="min-w-0">{{ panelError }}</span>
      <button
        type="button"
        data-testid="media-sync-retry"
        class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
        :disabled="loading"
        @click="loadAll"
      >
        <RefreshCw :size="12" :class="{ 'animate-spin': loading }" />
        <span>{{ $t('settings.syncCleanup.retry') }}</span>
      </button>
    </div>

    <div
      v-if="loading && !hasLoaded"
      data-testid="media-sync-skeleton"
      class="grid grid-cols-1 md:grid-cols-2 gap-3"
    >
      <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-2.5 animate-pulse">
        <div class="h-4 w-32 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-3 w-full rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-8 w-full rounded bg-[var(--v2-surface-2)]"></div>
      </div>
    </div>

    <!-- 区块一：媒体服务器双向同步适配器（热切换） -->
    <div class="space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <Tv :size="16" class="text-[var(--v2-accent)]" />
          <h4 class="text-xs font-bold uppercase tracking-wider text-[var(--v2-ink)]">
            {{ $t('settings.syncCleanup.mediaSectionTitle') }}
          </h4>
        </div>
        <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input v-model="syncForm.sync_enabled" type="checkbox" class="toggle toggle-xs toggle-primary" />
          <span>{{ $t('settings.syncCleanup.syncEnabled') }}</span>
        </label>
      </div>

      <div class="grid sm:grid-cols-2 gap-3.5">
        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.adapterLabel') }}</label>
          <select v-model="syncForm.adapter" class="v2-input cursor-pointer text-xs">
            <option value="disabled">{{ $t('settings.syncCleanup.adapterDisabled') }}</option>
            <option value="fnmedia">{{ $t('settings.syncCleanup.adapterFnmedia') }}</option>
            <option value="emby">{{ $t('settings.syncCleanup.adapterEmby') }}</option>
            <option value="jellyfin">{{ $t('settings.syncCleanup.adapterJellyfin') }}</option>
          </select>
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.syncDirection') }}</label>
          <select v-model="syncForm.sync_direction" class="v2-input cursor-pointer text-xs">
            <option value="bidirectional">{{ $t('settings.syncCleanup.directionBidirectional') }}</option>
            <option value="push">{{ $t('settings.syncCleanup.directionPush') }}</option>
          </select>
        </div>

        <template v-if="syncForm.adapter !== 'disabled'">
          <div class="space-y-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.serverUrl') }}</label>
            <input
              v-model="syncForm.url"
              type="text"
              :placeholder="mediaUrlPlaceholder"
              class="v2-input font-mono text-xs"
            />
          </div>

          <div class="space-y-1">
            <div class="flex items-center justify-between">
              <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.apiToken') }}</label>
              <span v-if="syncForm.token_configured" class="text-[10px] text-emerald-400 font-semibold">
                {{ $t('settings.syncCleanup.secretConfigured') }}
              </span>
            </div>
            <input
              v-model="syncForm.token"
              type="password"
              autocomplete="off"
              :placeholder="syncForm.token_configured ? '••••••••' : $t('settings.syncCleanup.apiTokenPlaceholder')"
              class="v2-input font-mono text-xs"
            />
          </div>

          <div class="space-y-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.username') }}</label>
            <input
              v-model="syncForm.username"
              type="text"
              :placeholder="$t('settings.syncCleanup.usernamePlaceholder')"
              class="v2-input text-xs"
            />
          </div>

          <div v-if="syncForm.adapter === 'fnmedia'" class="space-y-1">
            <div class="flex items-center justify-between">
              <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.password') }}</label>
              <span v-if="syncForm.password_configured" class="text-[10px] text-emerald-400 font-semibold">
                {{ $t('settings.syncCleanup.secretConfigured') }}
              </span>
            </div>
            <input
              v-model="syncForm.password"
              type="password"
              autocomplete="off"
              placeholder="••••••••"
              class="v2-input font-mono text-xs"
            />
          </div>

          <div v-else class="space-y-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.userId') }}</label>
            <input
              v-model="syncForm.user_id"
              type="text"
              :placeholder="$t('settings.syncCleanup.userIdPlaceholder')"
              class="v2-input font-mono text-xs"
            />
          </div>

          <div v-if="syncForm.adapter === 'fnmedia'" class="space-y-1 sm:col-span-2">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1.5">
              <Database :size="12" />
              <span>{{ $t('settings.syncCleanup.sqlitePath') }}</span>
            </label>
            <input
              v-model="syncForm.sqlite_path"
              type="text"
              placeholder="./data/fnmedia.db"
              class="v2-input font-mono text-xs"
            />
            <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.syncCleanup.sqlitePathHint') }}</p>
          </div>
        </template>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.syncInterval') }}</label>
          <input v-model="syncForm.sync_interval" type="text" placeholder="30m" class="v2-input font-mono text-xs" />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.watchedThreshold') }}</label>
          <input
            v-model.number="syncForm.watched_threshold"
            type="number"
            min="1"
            max="100"
            class="v2-input font-mono text-xs"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="savingSync" @click="saveSyncConfig">
          <Save :size="13" />
          <span>{{ savingSync ? $t('settings.syncCleanup.saving') : $t('settings.syncCleanup.saveSyncConfig') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" :disabled="testingMedia" @click="testMediaConnection">
          <Wifi :size="13" />
          <span>{{ testingMedia ? $t('settings.testing') : $t('settings.syncCleanup.testConnection') }}</span>
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="runningSync || syncForm.adapter === 'disabled'"
          @click="runMediaSync"
        >
          <Play :size="13" />
          <span>{{ runningSync ? $t('settings.syncCleanup.syncing') : $t('settings.syncCleanup.runSyncNow') }}</span>
        </button>
      </div>

      <div
        v-if="connectionTestResult"
        class="v2-panel-muted p-3 text-xs flex items-center justify-between gap-3"
        :class="connectionTestResult.ok ? 'border-emerald-500/35' : 'border-red-500/35'"
      >
        <span :class="connectionTestResult.ok ? 'text-emerald-400' : 'text-red-400'">
          {{ connectionTestResult.message }}
          <template v-if="connectionTestResult.server_name">
            ({{ connectionTestResult.server_name }}<template v-if="connectionTestResult.version"> {{ connectionTestResult.version }}</template>)
          </template>
          <template v-if="connectionTestResult.error"> — {{ connectionTestResult.error }}</template>
        </span>
        <span class="font-mono text-[11px] text-[var(--v2-ink-subtle)] shrink-0">{{ connectionTestResult.latency_ms }}ms</span>
      </div>

      <div v-if="lastSyncReport" class="v2-panel-muted p-3 text-xs space-y-1.5">
        <div class="flex items-center justify-between gap-2 flex-wrap">
          <span class="font-semibold text-[var(--v2-ink)]">{{ $t('settings.syncCleanup.lastSyncTitle') }}</span>
          <span class="font-mono text-[11px] text-[var(--v2-ink-subtle)]">{{ lastSyncReport.finished_at }}</span>
        </div>
        <p class="text-[var(--v2-ink-muted)]">{{ lastSyncReport.message }}</p>
      </div>
    </div>

    <!-- 分割线 -->
    <div class="border-t border-[var(--v2-border)]"></div>

    <!-- 区块二：看完/入库超期自动清旧种（含安全路径防线与 Dry-Run 预演） -->
    <div class="space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <ShieldCheck :size="16" class="text-[var(--v2-accent)]" />
          <h4 class="text-xs font-bold uppercase tracking-wider text-[var(--v2-ink)]">
            {{ $t('settings.syncCleanup.cleanupSectionTitle') }}
          </h4>
        </div>
        <div class="flex items-center gap-4 flex-wrap">
          <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
            <input v-model="cleanupForm.enabled" type="checkbox" class="toggle toggle-xs toggle-primary" />
            <span>{{ $t('settings.syncCleanup.cleanupEnabled') }}</span>
          </label>
          <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
            <input v-model="cleanupForm.dry_run" type="checkbox" class="toggle toggle-xs toggle-warning" />
            <span>{{ $t('settings.syncCleanup.dryRunMode') }}</span>
          </label>
        </div>
      </div>

      <div class="rounded-xl border border-amber-500/30 bg-amber-500/8 p-3 text-xs text-amber-300/95 flex items-start gap-2.5">
        <Shield :size="15" class="shrink-0 mt-0.5 text-amber-400" />
        <span>{{ $t('settings.syncCleanup.pathGuardNotice') }}</span>
      </div>

      <div class="grid sm:grid-cols-2 gap-3.5">
        <div class="space-y-1 sm:col-span-2">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.cleanupMode') }}</label>
          <select v-model="cleanupForm.mode" class="v2-input cursor-pointer text-xs">
            <option value="watched_and_seeded">{{ $t('settings.syncCleanup.modeWatchedAndSeeded') }}</option>
            <option value="imported_age">{{ $t('settings.syncCleanup.modeImportedAge') }}</option>
            <option value="either">{{ $t('settings.syncCleanup.modeEither') }}</option>
          </select>
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.minSeedDays') }}</label>
          <input v-model.number="cleanupForm.min_seed_days" type="number" min="0" step="0.5" class="v2-input font-mono text-xs" />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.importedAgeDays') }}</label>
          <input v-model.number="cleanupForm.imported_age_days" type="number" min="0" step="0.5" class="v2-input font-mono text-xs" />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.minRatio') }}</label>
          <input v-model.number="cleanupForm.min_ratio" type="number" min="0" step="0.1" class="v2-input font-mono text-xs" />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.cleanupInterval') }}</label>
          <input v-model="cleanupForm.interval" type="text" placeholder="6h" class="v2-input font-mono text-xs" />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.downloadRoots') }}</label>
          <input
            v-model="cleanupForm.download_roots_text"
            type="text"
            placeholder="/downloads"
            class="v2-input font-mono text-xs"
          />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.mediaRoots') }}</label>
          <input
            v-model="cleanupForm.media_roots_text"
            type="text"
            placeholder="/TV"
            class="v2-input font-mono text-xs"
          />
        </div>

        <div class="sm:col-span-2">
          <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
            <input v-model="cleanupForm.delete_files" type="checkbox" class="checkbox checkbox-xs checkbox-primary" />
            <span>{{ $t('settings.syncCleanup.deleteFilesLabel') }}</span>
          </label>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="savingCleanup" @click="saveCleanupConfig">
          <Save :size="13" />
          <span>{{ savingCleanup ? $t('settings.syncCleanup.saving') : $t('settings.syncCleanup.saveCleanupConfig') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" :disabled="previewingCleanup" @click="previewSeedCleanup">
          <Play :size="13" />
          <span>{{ previewingCleanup ? $t('settings.syncCleanup.previewing') : $t('settings.syncCleanup.previewDryRun') }}</span>
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm border-red-500/40 text-red-400 hover:bg-red-500/10"
          :disabled="executingCleanup"
          @click="showExecuteConfirm = !showExecuteConfirm"
        >
          <Trash2 :size="13" />
          <span>{{ $t('settings.syncCleanup.executeCleanup') }}</span>
        </button>
      </div>

      <!-- 二次确认条（防止误触实删） -->
      <div v-if="showExecuteConfirm" class="rounded-xl border border-red-500/40 bg-red-500/10 p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <p class="text-xs text-red-300">{{ $t('settings.syncCleanup.executeConfirmHint') }}</p>
        <div class="flex items-center gap-2 shrink-0">
          <button type="button" class="v2-btn v2-btn-sm" @click="showExecuteConfirm = false">
            {{ $t('common.cancel') }}
          </button>
          <button
            type="button"
            class="v2-btn v2-btn-sm bg-red-600 text-white border-red-600 hover:bg-red-500"
            :disabled="executingCleanup"
            @click="executeSeedCleanup"
          >
            {{ executingCleanup ? $t('settings.syncCleanup.executing') : $t('settings.syncCleanup.confirmExecute') }}
          </button>
        </div>
      </div>

      <!-- 清旧种预演 / 执行摘要 -->
      <div v-if="lastCleanupReport" class="v2-panel-muted p-3.5 text-xs space-y-2.5">
        <div class="flex items-center justify-between gap-2 flex-wrap">
          <div class="flex items-center gap-2">
            <span class="font-semibold text-[var(--v2-ink)]">
              {{ lastCleanupReport.dry_run ? $t('settings.syncCleanup.dryRunResultTitle') : $t('settings.syncCleanup.execResultTitle') }}
            </span>
            <span class="v2-pill text-[10px]">
              {{ $t('settings.syncCleanup.eligibleBadge', { count: lastCleanupReport.eligible_count }) }}
            </span>
            <span v-if="lastCleanupReport.rejected_path_count > 0" class="badge badge-warning badge-xs">
              {{ $t('settings.syncCleanup.rejectedBadge', { count: lastCleanupReport.rejected_path_count }) }}
            </span>
            <span class="font-mono text-[11px] text-emerald-400">
              {{ formatBytes(lastCleanupReport.reclaimed_bytes) }}
            </span>
          </div>
          <button
            v-if="lastCleanupReport.items && lastCleanupReport.items.length > 0"
            type="button"
            class="text-[11px] text-[var(--v2-accent)] inline-flex items-center gap-1 cursor-pointer bg-transparent border-0"
            @click="showCandidateList = !showCandidateList"
          >
            <span>{{ showCandidateList ? $t('settings.syncCleanup.hideDetails') : $t('settings.syncCleanup.showDetails') }}</span>
            <ChevronUp v-if="showCandidateList" :size="12" />
            <ChevronDown v-else :size="12" />
          </button>
        </div>
        <p class="text-[var(--v2-ink-muted)]">{{ lastCleanupReport.message }}</p>

        <div v-if="!lastCleanupReport.items?.length" class="rounded-lg border border-dashed border-[var(--v2-border)] px-3 py-2.5 text-center text-[11px] text-[var(--v2-ink-muted)]">
          {{ $t('settings.syncCleanup.cleanupEmpty') }}
        </div>
        <div v-else-if="showCandidateList && lastCleanupReport.items?.length" class="space-y-1.5 max-h-56 overflow-y-auto pt-1">
          <div
            v-for="item in lastCleanupReport.items"
            :key="item.hash + item.name"
            class="flex items-center justify-between gap-2 rounded-lg border border-[var(--v2-border)] px-2.5 py-1.5 text-[11px]"
          >
            <div class="min-w-0">
              <div class="font-medium text-[var(--v2-ink)] truncate">{{ item.name }}</div>
              <div class="text-[var(--v2-ink-subtle)] font-mono truncate">
                {{ item.save_path || '-' }} · {{ item.seeding_days }}d / R {{ item.ratio }}
              </div>
            </div>
            <div class="shrink-0 text-right">
              <span
                class="px-2 py-0.5 rounded-full text-[10px] font-semibold"
                :class="{
                  'bg-emerald-500/15 text-emerald-400': item.action === 'would_delete' || item.action === 'deleted',
                  'bg-amber-500/15 text-amber-400': item.action === 'rejected',
                  'bg-red-500/15 text-red-400': item.action === 'failed',
                  'bg-slate-500/15 text-[var(--v2-ink-muted)]': item.action === 'skipped',
                }"
              >
                {{ item.action }}
              </span>
              <div v-if="item.skip_reason" class="text-[10px] text-[var(--v2-ink-subtle)] mt-0.5">
                {{ item.skip_reason }}
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
