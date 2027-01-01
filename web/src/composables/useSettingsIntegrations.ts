import { ref, computed, watch, type Ref } from 'vue'
import request from '../utils/request'
import { copyToClipboard } from '../utils/clipboard'
import {
  Bell, Database, Calendar,
  Link2, FolderCheck, Film, CloudDownload, Puzzle
} from 'lucide-vue-next'

export interface UseSettingsIntegrationsOptions {
  t: (key: string, params?: Record<string, any>) => string
  locale?: Ref<string>
  settings: Ref<Record<string, string>>
  activeTab: Ref<string>
  error: Ref<string>
  saved: Ref<boolean>
  getVal: (key: string) => string
  setVal: (key: string, val: string) => void
  fetchSettings?: (force?: boolean) => Promise<void>
  fetchCustomRegex?: () => Promise<void>
}

export function useSettingsIntegrations(options: UseSettingsIntegrationsOptions) {
  const { t, locale, settings, activeTab, error, saved, getVal, setVal, fetchSettings, fetchCustomRegex } = options

// AI 模型列表
const modelLoading = ref(false)
const modelOptions = ref<{ label: string; value: string }[]>([])

// 备份管理
const backupLoading = ref(false)
const backupList = ref<{ name: string; size: number; mod_time: string }[]>([])
const creatingBackup = ref(false)
const downloadingBackup = ref<string | null>(null)
const restoringBackup = ref(false)
const deletingBackup = ref<string | null>(null)
const showBackupEpisodes = ref(false)

// 插件管理
const pluginLoading = ref(false)
const pluginList = ref<any[]>([])
const pluginListError = ref('')
const customPlugins = computed(() => pluginList.value.filter(p => !p.is_builtin))
let pluginListRequest = 0
const pendingPlugins = ref(new Set<string>())
const pluginSourceFilter = ref<'all' | 'official' | 'community'>('all')
const visiblePlugins = computed(() => pluginList.value.filter(plugin =>
  pluginSourceFilter.value === 'all' ||
  (plugin.origin === 'official' ? 'official' : 'community') === pluginSourceFilter.value
))
const showPluginModal = ref(false)
const pluginModalTab = ref<'webhook' | 'json'>('webhook')
const pluginForm = ref({
  id: '',
  name: '',
  description: '',
  version: '1.0.0',
  author: 'User',
  author_url: '',
  type: 'webhook',
  url: '',
  secret: '',
  events: ['download.completed', 'file.organized'] as string[]
})
const pluginJsonText = ref('')
const pluginJsonError = ref('')
const pluginSaving = ref(false)
const pluginFileReading = ref(false)
let pluginFileRequest = 0

const availablePluginEvents = [
  { id: 'subscription.added', label: 'subscriptionAdded' },
  { id: 'download.started', label: 'downloadStarted' },
  { id: 'download.completed', label: 'downloadCompleted' },
  { id: 'file.organized', label: 'fileOrganized' },
  { id: 'supplement.completed', label: 'supplementCompleted' },
  { id: 'download.failed', label: 'downloadFailed' },
]

// 日志管理
const logs = ref<string[]>([])
const logsTotal = ref(0)
const logsTruncated = ref(false)
const logLoading = ref(false)
const logsError = ref('')
const logFilter = ref('')
const autoRefreshLogs = ref(false)
const autoScrollBottom = ref(true)
const logContainerRef = ref<HTMLElement | null>(null)
let logTimer: any = null

const logLevels = computed(() => [
  { key: 'all', label: t('settings.p10.logLevelAll') },
  { key: 'error', label: t('settings.p10.logLevelError') },
  { key: 'warn', label: t('settings.p10.logLevelWarn') },
  { key: 'info', label: t('settings.p10.logLevelInfo') },
  { key: 'plugin', label: t('settings.p10.logLevelPlugin') }
])
const currentLogLevel = ref('all')



function pluginRunning(plugin: { enabled: boolean; status?: string }) {
  return plugin.enabled && (!plugin.status || plugin.status === 'active')
}

function isPluginActive(id: string): boolean {
  const p = pluginList.value.find(item => item.id === id)
  return p ? pluginRunning(p) : false
}

function pluginIconComponent(icon?: string) {
  switch (icon) {
    case 'Link':
      return Link2
    case 'FolderCheck':
      return FolderCheck
    case 'Calendar':
      return Calendar
    case 'Database':
      return Database
    case 'Bell':
      return Bell
    case 'Film':
      return Film
    case 'CloudDownload':
      return CloudDownload
    default:
      return Puzzle
  }
}



async function enableNotifyPlugin() {
  const p = pluginList.value.find(item => item.id === 'extended-notifiers')
  if (p && !p.enabled) await togglePlugin(p)
}



// MCP Server 状态与操作
const showMcpToken = ref(false)
const generatedMcpToken = ref('')
const mcpConfigured = computed(() => !!generatedMcpToken.value || settings.value.MCP_TOKEN_CONFIGURED === 'true')
const mcpGeneratingToken = ref(false)

const mcpEndpointUrl = computed(() => {
  const origin = typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'http://localhost:20001'
  return `${origin}/mcp/sse`
})

const mcpClaudeConfigJson = computed(() => {
  const token = generatedMcpToken.value || 'YOUR_MCP_TOKEN'
  const config = {
    mcpServers: {
      'ani-go': {
        url: mcpEndpointUrl.value,
        headers: {
          Authorization: `Bearer ${token}`
        }
      }
    }
  }
  return JSON.stringify(config, null, 2)
})

async function generateMCPToken() {
  mcpGeneratingToken.value = true
  try {
    const { data } = await request.post('/mcp/token/generate')
    if (data?.token) {
      generatedMcpToken.value = data.token
      showMcpToken.value = true
      saved.value = true
      setTimeout(() => { saved.value = false }, 2500)
      window.showToast?.(t('settings.mcp.tokenGenerated'), 'success')
    }
  } catch (e: any) {
    const errMsg = e.response?.data?.error || t('settings.mcp.generateFailed')
    if (window.showToast) window.showToast(errMsg, 'error')
    else error.value = errMsg
  } finally {
    mcpGeneratingToken.value = false
  }
}

async function copyText(text: string) {
  if (!text) return false
  const copied = await copyToClipboard(text)
  if (copied) {
    saved.value = true
    setTimeout(() => { saved.value = false }, 2000)
    window.showToast?.(t('settings.p10.copiedClipboard'), 'success')
  } else {
    window.showToast?.(t('settings.p10.copyFailed'), 'error')
  }
  return copied
}

function copyClaudeConfig() {
  return copyText(mcpClaudeConfigJson.value)
}

function copyCursorConfig() {
  return copyText(mcpClaudeConfigJson.value)
}



// 通知投递历史与健康度分析
const notifyLogs = ref<any[]>([])
const notifyLogsLoading = ref(false)
const notifyLogsError = ref('')
let notifyRead = 0
const notifyLogsTotal = ref(0)
const notifyLogsPage = ref(1)
const notifyLogsPageSize = ref(10)
const notifyFilterChannel = ref('all')
const notifyFilterStatus = ref('all')
const notifyStats = ref<{ total: number; success: number; failed: number; dlq: number; channel_stats: Record<string, { success: number; failed: number }> }>({
  total: 0, success: 0, failed: 0, dlq: 0, channel_stats: {}
})
const notifyStatsError = ref('')
const clearingLogs = ref(false)

async function fetchNotifyStats() {
  notifyStatsError.value = ''
  try {
    const { data } = await request.get('/notifications/stats')
    if (data) notifyStats.value = data
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.p10.fetchNotifyStatsFailed')
    notifyStatsError.value = msg
    console.error('获取通知统计失败', e)
    window.showToast?.(msg, 'error')
  }
}

async function fetchNotifyLogs() {
  const sequence = ++notifyRead
  notifyLogsLoading.value = true
  notifyLogsError.value = ''
  try {
    const { data } = await request.get('/notifications/logs', {
      params: {
        page: notifyLogsPage.value,
        pageSize: notifyLogsPageSize.value,
        channel: notifyFilterChannel.value === 'all' ? undefined : notifyFilterChannel.value,
        status: notifyFilterStatus.value === 'all' ? undefined : notifyFilterStatus.value,
      }
    })
    if (sequence !== notifyRead) return
    notifyLogs.value = data.logs || []
    notifyLogsTotal.value = data.total || 0
  } catch (e: any) {
    if (sequence === notifyRead) {
      const msg = e?.response?.data?.error || t('settings.p10.fetchNotifyLogsFailed')
      notifyLogsError.value = msg
      console.error('获取通知日志失败', e)
      window.showToast?.(msg, 'error')
    }
  } finally {
    if (sequence === notifyRead) notifyLogsLoading.value = false
  }
}

async function clearNotifyLogs() {
  if (!confirm(t('settings.p10.confirmClearNotify'))) return
  clearingLogs.value = true
  try {
    await request.delete('/notifications/logs')
    window.showToast?.(t('settings.p10.notifyHistoryCleared'), 'success')
    notifyLogsPage.value = 1
    await Promise.all([fetchNotifyLogs(), fetchNotifyStats()])
  } catch (e: any) {
    window.showToast?.(e.response?.data?.error || t('settings.p10.clearNotifyFailed'), 'error')
  } finally {
    clearingLogs.value = false
  }
}

async function sendTestNotify(channel: string) {
  try {
    const { data } = await request.post('/notify/test', {
      channel,
      title: t('settings.p10.testNotifyTitle'),
      message: t('settings.p10.testNotifyMessage', { channel })
    })
    if (data.success) {
      saved.value = true
      window.showToast?.(t('settings.p10.testNotifySent', { channel }), 'success')
      setTimeout(() => { saved.value = false }, 3000)
    } else {
      const msg = data.error || t('settings.p10.testSendFailed')
      error.value = msg
      window.showToast?.(msg, 'error')
    }
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.p10.testRequestFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  }
}

async function fetchAIModels() {
  const protocol = getVal('AI_PROTOCOL')
  const endpoint = getVal('AI_ENDPOINT')
  const apiKey = getVal('AI_API_KEY')
  if (!endpoint) {
    error.value = t('settings.p10.enterApiEndpoint')
    return
  }
  modelLoading.value = true
  modelOptions.value = []
  try {
    const { data } = await request.post('/ai/models', { protocol, endpoint, apiKey }, { timeout: 15000 })
    if (data.success && data.models && data.models.length > 0) {
      modelOptions.value = data.models.map((m: string) => ({ label: m, value: m }))
      if (!getVal('AI_MODEL')) setVal('AI_MODEL', data.models[0])
      saved.value = true
      setTimeout(() => { saved.value = false }, 2000)
    } else {
      error.value = data.error || t('settings.p10.noModelsFound')
    }
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.fetchModelsFailed')
  } finally {
    modelLoading.value = false
  }
}

async function connectBangumi() {
  if (!getVal('BANGUMI_CLIENT_ID').trim()) {
    const msg = t('settings.p10.bgmClientIdRequired')
    if (window.showToast) window.showToast(msg, 'error')
    error.value = msg
    return
  }
  const newTab = window.open('', '_blank')
  try {
    const { data } = await request.get('/bangumi/auth/link')
    if (data.url) {
      if (newTab) newTab.location.href = data.url
      else window.open(data.url, '_blank')
    } else {
      newTab?.close()
      error.value = t('settings.p10.authLinkEmpty')
    }
  } catch (e: any) {
    newTab?.close()
    error.value = e.response?.data?.error || t('settings.p10.fetchAuthLinkFailed')
  }
}



// 插件管理逻辑
async function fetchPlugins(afterChange = false) {
  const currentRequest = ++pluginListRequest
  pluginLoading.value = true
  try {
    const { data } = await request.get('/plugins')
    if (currentRequest !== pluginListRequest) return false
    if (!Array.isArray(data)) throw new Error()
    pluginList.value = data
    pluginListError.value = ''
    if (activeTab.value === 'notify' && pluginList.value.some(p => p.id === 'extended-notifiers' && p.enabled && !pluginRunning(p))) {
      activeTab.value = 'plugins'
    }
    return true
  } catch {
    if (currentRequest === pluginListRequest) {
      pluginListError.value = afterChange ? 'settings.plugins.refreshFailed' : 'settings.plugins.listFailed'
    }
    return false
  } finally {
    if (currentRequest === pluginListRequest) pluginLoading.value = false
  }
}

async function reloadPlugins() {
  pluginLoading.value = true
  try {
    await request.post('/plugins/reload')
    if (!await fetchPlugins(true)) return
    saved.value = true
    window.showToast?.(t('settings.p10.pluginsReloaded'), 'success')
    setTimeout(() => { saved.value = false }, 2500)
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.plugins.reloadFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    pluginLoading.value = false
  }
}

async function togglePlugin(p: { id: string; enabled: boolean; status?: string; error?: string }) {
  if (pendingPlugins.value.has(p.id)) return
  pendingPlugins.value.add(p.id)
  try {
    const { data } = await request.post('/plugins/toggle', { id: p.id, enabled: !p.enabled })
    p.enabled = data.enabled
    p.status = data.status
    p.error = data.error
    if (!await fetchPlugins(true)) return
    saved.value = true
    window.showToast?.(t('settings.plugins.toggleSuccess'), 'success')
    setTimeout(() => { saved.value = false }, 2000)
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.plugins.toggleFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    pendingPlugins.value.delete(p.id)
  }
}

async function deletePlugin(id: string) {
  if (pendingPlugins.value.has(id) || !confirm(t('settings.plugins.deleteConfirm'))) return
  pendingPlugins.value.add(id)
  try {
    await request.delete(`/plugins/${encodeURIComponent(id)}`)
    if (!await fetchPlugins(true)) return
    saved.value = true
    window.showToast?.(t('settings.plugins.deleteSuccess'), 'success')
    setTimeout(() => { saved.value = false }, 2000)
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.plugins.deleteFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    pendingPlugins.value.delete(id)
  }
}

function openAddPluginModal() {
  if (pluginSaving.value) return
  ++pluginFileRequest
  pluginFileReading.value = false
  pluginForm.value = {
    id: '',
    name: '',
    description: '',
    version: '1.0.0',
    author: 'User',
    author_url: '',
    type: 'webhook',
    url: '',
    secret: '',
    events: ['download.completed', 'file.organized']
  }
  pluginJsonText.value = JSON.stringify({
    name: t('settings.plugins.exampleName'),
    description: t('settings.plugins.exampleDescription'),
    version: '1.0.0',
    type: 'webhook',
    url: 'https://your-server.com/webhook',
    events: ['download.completed', 'file.organized']
  }, null, 2)
  pluginJsonError.value = ''
  showPluginModal.value = true
}

function newCustomPluginID() {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return 'custom-' + Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
}

async function submitPluginForm() {
  if (pluginSaving.value || pluginFileReading.value) return
  pluginSaving.value = true
  pluginJsonError.value = ''
  try {
    if (pluginModalTab.value === 'webhook') {
      if (!pluginForm.value.name.trim()) throw new Error(t('settings.plugins.nameRequired'))
      if (!pluginForm.value.url.trim()) throw new Error(t('settings.plugins.urlRequired'))
      if (pluginForm.value.events.length === 0) throw new Error(t('settings.plugins.eventsRequired'))
      pluginForm.value.id ||= newCustomPluginID()
      await request.post('/plugins/save', pluginForm.value)
    } else {
      const parsed = JSON.parse(pluginJsonText.value)
      const isBundle = Array.isArray(parsed)
      const items = isBundle ? parsed : [parsed]
      if (!items.length || items.some(item => !item || typeof item !== 'object' || Array.isArray(item))) {
        throw new Error(t('settings.plugins.invalidManifest'))
      }
      for (const item of items) {
        if (item.id == null || (typeof item.id === 'string' && !item.id.trim())) item.id = newCustomPluginID()
      }
      for (const [index, item] of items.entries()) {
        try {
          await request.post('/plugins/save', item)
        } catch (e: any) {
          pluginJsonText.value = JSON.stringify(isBundle ? items.slice(index) : item, null, 2)
          if (!index) throw e
          const reason = e.response?.data?.error || e.message || t('settings.plugins.saveFailed')
          pluginJsonError.value = t('settings.plugins.partialImport', { count: index, total: items.length, reason })
          await fetchPlugins(true)
          return
        }
      }
    }
    showPluginModal.value = false
    if (!await fetchPlugins(true)) return
    saved.value = true
    setTimeout(() => { saved.value = false }, 2500)
  } catch (e: any) {
    pluginJsonError.value = e.response?.data?.error || e.message || t('settings.plugins.saveFailed')
  } finally {
    pluginSaving.value = false
  }
}

function exportPluginsJSON() {
  if (!customPlugins.value.length || pluginListError.value) return
  const dataStr = 'data:application/json;charset=utf-8,' + encodeURIComponent(JSON.stringify(customPlugins.value, null, 2))
  const dlAnchor = document.createElement('a')
  dlAnchor.setAttribute('href', dataStr)
  dlAnchor.setAttribute('download', `anigo-plugins-${new Date().toISOString().slice(0, 10)}.json`)
  dlAnchor.click()
}

async function handlePluginFileImport(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file || pluginSaving.value) return
  input.value = ''
  const current = ++pluginFileRequest
  pluginFileReading.value = true
  pluginJsonError.value = ''
  try {
    const contents = await file.text()
    if (current === pluginFileRequest) pluginJsonText.value = contents
  } catch {
    if (current === pluginFileRequest) pluginJsonError.value = t('settings.plugins.fileReadFailed')
  } finally {
    if (current === pluginFileRequest) pluginFileReading.value = false
  }
}

// 数据迁移状态与操作
const showMigrateModal = ref(false)
const migrateMode = ref<'upload' | 'path'>('upload')
const migrateFile = ref<File | null>(null)
const migratePath = ref('data/autobangumi.db')
const migrating = ref(false)
const migrateResult = ref<any>(null)
const migrateError = ref('')

function openMigrateModal() {
  migrateFile.value = null
  migratePath.value = 'data/autobangumi.db'
  migrateResult.value = null
  migrateError.value = ''
  showMigrateModal.value = true
}

function onMigrateFileSelect(e: any) {
  const file = e.target.files?.[0]
  if (file) {
    migrateFile.value = file
    migrateError.value = ''
  }
}

async function executeMigration() {
  migrating.value = true
  migrateError.value = ''
  migrateResult.value = null
  try {
    if (migrateMode.value === 'upload') {
      if (!migrateFile.value) {
        throw new Error(t('settings.p10.selectMigrateFile'))
      }
      const formData = new FormData()
      formData.append('file', migrateFile.value)
      const { data } = await request.post('/migrate', formData, {
        headers: { 'Content-Type': 'multipart/form-data' }
      })
      migrateResult.value = data.stats || data
      window.showToast?.(t('settings.migrate.resultTitle'), 'success')
      await fetchPlugins()
    } else {
      if (!migratePath.value.trim()) {
        throw new Error(t('settings.p10.enterSourceDbPath'))
      }
      const { data } = await request.post('/migrate', { source_path: migratePath.value.trim() })
      migrateResult.value = data.stats || data
      window.showToast?.(t('settings.migrate.resultTitle'), 'success')
      await fetchPlugins()
    }
  } catch (e: any) {
    migrateError.value = e.response?.data?.error || e.message || t('settings.p10.migrateFailed')
    window.showToast?.(migrateError.value, 'error')
  } finally {
    migrating.value = false
  }
}

// 备份管理操作
async function fetchBackupList() {
  backupLoading.value = true
  error.value = ''
  try {
    const { data } = await request.get('/backup/list')
    backupList.value = data || []
    error.value = ''
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.p10.fetchBackupsFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    backupLoading.value = false
  }
}

async function createBackup() {
  creatingBackup.value = true
  try {
    await request.post('/backup/create', { include_episodes: showBackupEpisodes.value })
    saved.value = true
    window.showToast?.(t('settings.p10.backupCreated'), 'success')
    setTimeout(() => { saved.value = false }, 2500)
    await fetchBackupList()
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.p10.createBackupFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    creatingBackup.value = false
  }
}

async function restoreBackup(name: string) {
  if (!confirm(t('settings.p10.confirmRestoreBackup', { name }))) return
  restoringBackup.value = true
  try {
    await request.post('/backup/restore', { name })
    saved.value = true
    window.showToast?.(t('settings.p10.restoreSuccessAlert'), 'success')
    setTimeout(() => { saved.value = false }, 2500)
    await Promise.all([
      fetchBackupList(),
      fetchSettings?.(true),
      fetchCustomRegex?.(),
    ])
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.p10.restoreBackupFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    restoringBackup.value = false
  }
}

async function deleteBackup(name: string) {
  if (!confirm(t('settings.p10.confirmDeleteBackup', { name }))) return
  deletingBackup.value = name
  try {
    await request.delete(`/backup/${encodeURIComponent(name)}`)
    window.showToast?.(t('common.success'), 'success')
    await fetchBackupList()
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.p10.deleteBackupFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    deletingBackup.value = null
  }
}

async function downloadBackup(name: string) {
  downloadingBackup.value = name
  error.value = ''
  try {
    const response = await request.get(`/backup/download/${encodeURIComponent(name)}`, {
      responseType: 'blob',
    })
    const blob = response.data instanceof Blob ? response.data : new Blob([response.data])
    const url = window.URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    window.URL.revokeObjectURL(url)
  } catch (e: any) {
    let errMsg = e?.response?.data?.error
    const errData = e?.response?.data
    if (!errMsg && (errData instanceof Blob || typeof errData?.text === 'function')) {
      try {
        const text = await errData.text()
        const trimmed = text.trim()
        try {
          const parsed = JSON.parse(trimmed)
          errMsg = parsed?.error || parsed?.message
        } catch {
          if (trimmed && !trimmed.startsWith('<')) {
            errMsg = trimmed
          }
        }
      } catch {
        // ignore unreadable blob error payload
      }
    }
    const msg = errMsg || e?.message || t('settings.p10.downloadBackupFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    downloadingBackup.value = null
  }
}

function formatBackupSize(bytes: number): string {
  if (bytes > 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  if (bytes > 1e3) return (bytes / 1e3).toFixed(0) + ' KB'
  return bytes + ' B'
}

function formatBackupTime(timeStr: string): string {
  return new Date(timeStr).toLocaleString(locale?.value, {
    year: 'numeric', month: 'short', day: 'numeric',
    hour: '2-digit', minute: '2-digit'
  })
}

async function fetchLogs() {
  if (logLoading.value) return
  logLoading.value = true
  logsError.value = ''
  try {
    const { data } = await request.get('/logs?lines=300')
    if (data && Array.isArray(data.lines)) {
      logs.value = data.lines
      const total = typeof data.total === 'number' && Number.isFinite(data.total) ? data.total : data.lines.length
      logsTotal.value = total
      logsTruncated.value = typeof data.truncated === 'boolean'
        ? data.truncated
        : total > data.lines.length
    } else if (Array.isArray(data)) {
      logs.value = data
      logsTotal.value = data.length
      logsTruncated.value = false
    } else {
      logs.value = []
      logsTotal.value = 0
      logsTruncated.value = false
    }
    if (autoScrollBottom.value) {
      setTimeout(() => {
        if (logContainerRef.value) logContainerRef.value.scrollTop = logContainerRef.value.scrollHeight
      }, 50)
    }
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.p10.fetchLogsFailed')
    logsError.value = msg
    console.error('获取系统日志失败:', e)
    window.showToast?.(msg, 'error')
  } finally {
    logLoading.value = false
  }
}

async function copyAllLogs() {
  const content = (Array.isArray(logs.value) ? logs.value : []).join('\n')
  if (!content) {
    window.showToast?.(t('settings.p10.copyFailed'), 'error')
    return false
  }
  const copied = await copyToClipboard(content)
  window.showToast?.(
    t(copied ? 'settings.p10.allLogsCopied' : 'settings.p10.copyFailed'),
    copied ? 'success' : 'error',
  )
  return copied
}

function pollLogsIfVisible() {
  if (activeTab.value === 'logs' && autoRefreshLogs.value && (typeof document === 'undefined' || !document.hidden)) {
    void fetchLogs()
  }
}

watch(() => activeTab.value === 'logs' && autoRefreshLogs.value, (val) => {
  if (val) {
    if (!logTimer) logTimer = setInterval(pollLogsIfVisible, 3000)
  } else if (logTimer) {
    clearInterval(logTimer)
    logTimer = null
  }
})



  function stopLogPolling() {
    if (logTimer) {
      clearInterval(logTimer)
      logTimer = null
    }
  }

  return {
    modelLoading,
    modelOptions,
    backupLoading,
    backupList,
    creatingBackup,
    downloadingBackup,
    restoringBackup,
    deletingBackup,
    showBackupEpisodes,
    pluginLoading,
    pluginList,
    pluginListError,
    customPlugins,
    pluginListRequest,
    pendingPlugins,
    pluginSourceFilter,
    visiblePlugins,
    showPluginModal,
    pluginModalTab,
    pluginForm,
    pluginJsonText,
    pluginJsonError,
    pluginSaving,
    pluginFileReading,
    pluginFileRequest,
    availablePluginEvents,
    logs,
    logLoading,
    logsError,
    logFilter,
    logsTotal,
    logsTruncated,
    autoRefreshLogs,
    autoScrollBottom,
    logContainerRef,
    logTimer,
    logLevels,
    currentLogLevel,
    pluginRunning,
    isPluginActive,
    pluginIconComponent,
    enableNotifyPlugin,
    showMcpToken,
    generatedMcpToken,
    mcpConfigured,
    mcpGeneratingToken,
    mcpEndpointUrl,
    mcpClaudeConfigJson,
    generateMCPToken,
    copyText,
    copyClaudeConfig,
    copyCursorConfig,
    notifyLogs,
    notifyLogsLoading,
    notifyLogsError,
    notifyRead,
    notifyLogsTotal,
    notifyLogsPage,
    notifyLogsPageSize,
    notifyFilterChannel,
    notifyFilterStatus,
    notifyStats,
    notifyStatsError,
    clearingLogs,
    fetchNotifyStats,
    fetchNotifyLogs,
    clearNotifyLogs,
    sendTestNotify,
    fetchAIModels,
    connectBangumi,
    fetchPlugins,
    reloadPlugins,
    togglePlugin,
    deletePlugin,
    openAddPluginModal,
    newCustomPluginID,
    submitPluginForm,
    exportPluginsJSON,
    handlePluginFileImport,
    showMigrateModal,
    migrateMode,
    migrateFile,
    migratePath,
    migrating,
    migrateResult,
    migrateError,
    openMigrateModal,
    onMigrateFileSelect,
    executeMigration,
    fetchBackupList,
    createBackup,
    restoreBackup,
    deleteBackup,
    downloadBackup,
    formatBackupSize,
    formatBackupTime,
    fetchLogs,
    copyAllLogs,
    pollLogsIfVisible,
    stopLogPolling,
  }
}
