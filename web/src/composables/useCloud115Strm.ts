import { ref, type ComputedRef, type Ref } from 'vue'
import { isAxiosError } from 'axios'
import request from '../utils/request'

export interface StrmAutoStatus {
  last_run_at?: string
  last_success_at?: string
  last_error?: string
  last_scanned: number
  last_exported: number
  last_refreshed: boolean
  last_refresh_at?: string
  last_refresh_error?: string
  total_exported: number
  exported_tasks: number
  failed_tasks: number
  retry_exhausted: number
}

export interface StrmConfig {
  enabled: boolean
  preset: 'local_mount' | 'openlist' | 'custom'
  base_prefix: string
  url_template: string
  strip_prefix: string
  output_dir: string
  url_encode: boolean
  overwrite: boolean
  auto_export: boolean
  auto_export_interval_minutes: number
  refresh_media_library: boolean
  auto_status?: StrmAutoStatus
}

export interface StrmItemResult {
  source_name: string
  cloud_path: string
  strm_path?: string
  target_url?: string
  status: string
  error?: string
}

export interface StrmExportResult {
  dry_run: boolean
  task_name?: string
  total: number
  generated: number
  skipped: number
  failed: number
  media_library_refreshed?: boolean
  media_library_error?: string
  items: StrmItemResult[]
}

export interface UseCloud115StrmOptions {
  isCloud115: ComputedRef<boolean>
  busy: Ref<boolean>
  t: (key: string, params?: Record<string, unknown>) => string
}

export function createDefaultStrmConfig(): StrmConfig {
  return {
    enabled: false,
    preset: 'openlist',
    base_prefix: '',
    url_template: '',
    strip_prefix: '',
    output_dir: '',
    url_encode: true,
    overwrite: true,
    auto_export: false,
    auto_export_interval_minutes: 15,
    refresh_media_library: false,
  }
}

function extractHttpError(cause: unknown): { status?: number; message?: string } {
  const resp = isAxiosError(cause)
    ? cause.response
    : (cause && typeof cause === 'object' && 'response' in cause
      ? (cause as { response?: { status?: number; data?: { error?: unknown } } }).response
      : undefined)
  if (!resp) return {}
  const status = typeof resp.status === 'number' ? resp.status : undefined
  const raw = (resp.data as { error?: unknown } | undefined)?.error
  const message = typeof raw === 'string' && raw.trim() ? raw.trim() : undefined
  return { status, message }
}

export function useCloud115Strm(options: UseCloud115StrmOptions) {
  const { isCloud115, busy, t } = options

  const strmOpen = ref(false)
  const strmLoaded = ref(false)
  const strmBusy = ref(false)
  const strmNotice = ref('')
  const strmError = ref('')
  const strmConflictHint = ref('')
  const strmConfig = ref<StrmConfig>(createDefaultStrmConfig())
  const strmAutoStatus = ref<StrmAutoStatus | null>(null)
  const strmExportResult = ref<StrmExportResult | null>(null)

  function applyStrmFailure(cause: unknown, fallbackKey: string) {
    const { status, message } = extractHttpError(cause)
    if (status === 409) {
      strmConflictHint.value = message || t('settings.cloud115.strmPluginDisabledHint')
      strmError.value = ''
      return
    }
    strmConflictHint.value = ''
    strmError.value = message || t(fallbackKey)
  }

  async function loadStrmConfig() {
    if (!isCloud115.value || strmBusy.value) return
    strmBusy.value = true
    strmNotice.value = ''
    strmError.value = ''
    strmConflictHint.value = ''
    try {
      const { data } = await request.get<Partial<StrmConfig>>('/plugins/cloud-115/strm/config')
      strmConfig.value = {
        enabled: Boolean(data.enabled),
        preset: (data.preset === 'local_mount' || data.preset === 'custom' ? data.preset : 'openlist'),
        base_prefix: data.base_prefix ?? '',
        url_template: data.url_template ?? '',
        strip_prefix: data.strip_prefix ?? '',
        output_dir: data.output_dir ?? '',
        url_encode: data.url_encode !== undefined ? Boolean(data.url_encode) : true,
        overwrite: data.overwrite !== undefined ? Boolean(data.overwrite) : true,
        auto_export: Boolean(data.auto_export),
        auto_export_interval_minutes: data.auto_export_interval_minutes && data.auto_export_interval_minutes >= 5 ? data.auto_export_interval_minutes : 15,
        refresh_media_library: Boolean(data.refresh_media_library),
      }
      strmAutoStatus.value = data.auto_status ?? null
      strmLoaded.value = true
    } catch (cause) {
      applyStrmFailure(cause, 'settings.cloud115.strmLoadFailed')
    } finally {
      strmBusy.value = false
    }
  }

  async function toggleStrmPanel() {
    if (!isCloud115.value) return
    strmOpen.value = !strmOpen.value
    if (strmOpen.value && !strmLoaded.value) {
      await loadStrmConfig()
    }
  }

  async function saveStrmConfig() {
    if (!isCloud115.value || strmBusy.value) return
    strmBusy.value = true
    strmNotice.value = ''
    strmError.value = ''
    strmConflictHint.value = ''
    try {
      const { data } = await request.put<StrmConfig>('/plugins/cloud-115/strm/config', strmConfig.value)
      const { auto_status, ...rest } = data
      strmConfig.value = { ...strmConfig.value, ...rest }
      if (auto_status) strmAutoStatus.value = auto_status
      strmLoaded.value = true
      strmNotice.value = t('settings.cloud115.strmSaved')
    } catch (cause) {
      applyStrmFailure(cause, 'settings.cloud115.strmSaveFailed')
    } finally {
      strmBusy.value = false
    }
  }

  async function exportTaskStrm(task: { info_hash: string; file_id?: string; name: string }, dryRun: boolean) {
    if (!isCloud115.value || strmBusy.value || busy.value) return
    strmBusy.value = true
    strmNotice.value = ''
    strmError.value = ''
    strmConflictHint.value = ''
    strmExportResult.value = null
    try {
      const payload: Record<string, unknown> = {
        info_hash: task.info_hash,
        task_name: task.name,
        dry_run: dryRun,
      }
      if (task.file_id && task.file_id.trim()) {
        payload.file_id = task.file_id.trim()
      }
      const { data } = await request.post<StrmExportResult>('/plugins/cloud-115/strm/export', payload)
      strmExportResult.value = data
      if (data.total === 0) {
        strmNotice.value = t('settings.cloud115.strmEmptyVideos')
      } else if (dryRun) {
        strmNotice.value = t('settings.cloud115.strmPreviewDone', { count: data.generated })
      } else if (data.generated === 0 && data.failed > 0) {
        strmError.value = t('settings.cloud115.strmExportDone', {
          generated: data.generated,
          skipped: data.skipped,
          failed: data.failed,
        })
      } else {
        strmNotice.value = t('settings.cloud115.strmExportDone', {
          generated: data.generated,
          skipped: data.skipped,
          failed: data.failed,
        }) + (data.media_library_refreshed ? t('settings.cloud115.strmExportRefreshed') : '')
        if (data.media_library_error) {
          strmError.value = t('settings.cloud115.strmAutoRefreshError', { error: data.media_library_error })
        }
        try {
          const { data: latest } = await request.get<Partial<StrmConfig>>('/plugins/cloud-115/strm/config')
          strmAutoStatus.value = latest.auto_status ?? null
        } catch {
          // 导出已成功，状态摘要刷新失败不覆盖本次导出反馈
        }
      }
    } catch (cause) {
      applyStrmFailure(cause, 'settings.cloud115.strmExportFailed')
    } finally {
      strmBusy.value = false
    }
  }

  return {
    strmOpen,
    strmLoaded,
    strmBusy,
    strmNotice,
    strmError,
    strmConflictHint,
    strmConfig,
    strmAutoStatus,
    strmExportResult,
    toggleStrmPanel,
    loadStrmConfig,
    saveStrmConfig,
    exportTaskStrm,
  }
}
