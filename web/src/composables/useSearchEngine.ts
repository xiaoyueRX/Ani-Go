import { ref, computed, type Ref, type ComputedRef } from 'vue'
import request from '../utils/request'
import { copyToClipboard } from '../utils/clipboard'
import type { SearchPluginTarget } from '../components/SearchPluginDialog.vue'
import type { SourceToggleDef } from '../components/search/SearchSourceBar.vue'
import type { SearchTorrentItem as TorrentItem } from '../components/search/SearchResultList.vue'

export interface SearchPlugin {
  id: string
  name: string
  enabled: boolean
  status: string
  origin: string
  is_builtin: boolean
  url?: string
  panel?: {
    actions: {
      id: string
      label: string
      placement?: string
      input?: { format?: string }
      result: string
    }[]
  }
}

export interface UseSearchEngineOptions {
  t: (key: string, params?: Record<string, unknown>) => string
  locale: Ref<string>
  batchProcessing: Ref<boolean>
  exitBatchMode: () => void
  focusSearchInput: () => void
}

const FILTER_PREF_KEY = 'anigo_search_filter_pref'
const SEARCH_HISTORY_KEY = 'anigo_search_history'

function normalizeSourceWarnings(list: unknown): string[] {
  if (!Array.isArray(list)) return []
  return list
    .map(item => {
      if (typeof item === 'string') return item.trim()
      if (item && typeof item === 'object') {
        const src = String((item as any).source || (item as any).name || '').trim()
        const status = String((item as any).status || '').trim()
        const msg = String((item as any).error || (item as any).reason || (item as any).message || '').trim()
        const detail = msg || status
        if (src && detail) {
          if (status && msg && status.toLowerCase() === 'cooldown' && !msg.toLowerCase().includes('cooldown')) {
            return `${src}: cooldown (${msg})`
          }
          return `${src}: ${detail}`
        }
        return src || detail
      }
      return ''
    })
    .filter(Boolean)
}

export function parseSourceWarnings(headers?: Record<string, any> | Headers | null): string[] {
  if (!headers) return []
  try {
    let raw: unknown
    if (typeof (headers as any).get === 'function') {
      raw = (headers as any).get('x-source-warnings') ?? (headers as any).get('X-Source-Warnings')
    } else {
      raw = (headers as Record<string, any>)['x-source-warnings'] ?? (headers as Record<string, any>)['X-Source-Warnings']
      if (raw === undefined) {
        const key = Object.keys(headers).find(k => k.toLowerCase() === 'x-source-warnings')
        if (key) raw = (headers as Record<string, any>)[key]
      }
    }
    if (!raw || typeof raw !== 'string') return []
    const trimmed = raw.trim()
    if (!trimmed) return []
    const candidates = [trimmed]
    try {
      const decoded = decodeURIComponent(trimmed)
      if (decoded !== trimmed) candidates.push(decoded)
    } catch {
      // ignore malformed URI encoding
    }
    for (const candidate of candidates) {
      try {
        const parsed = JSON.parse(candidate)
        if (Array.isArray(parsed)) {
          return normalizeSourceWarnings(parsed)
        }
      } catch {
        // try next candidate
      }
    }
  } catch {
    // never let warning parsing affect search results
  }
  return []
}

export function useSearchEngine(opts: UseSearchEngineOptions): {
  query: Ref<string>
  results: Ref<TorrentItem[]>
  loading: Ref<boolean>
  error: Ref<string>
  rawError: Ref<string>
  sourceWarnings: Ref<string[]>
  hasSearched: Ref<boolean>
  lastSearchTime: Ref<string>
  searchDuration: Ref<number>
  smartSearch: Ref<boolean>
  expandedQueries: Ref<string[]>
  usedAI: Ref<boolean>
  aiError: Ref<string>
  aiConfigured: Ref<boolean>
  extraSources: SourceToggleDef[]
  sourceEnabled: Ref<Record<string, boolean>>
  sourceToggling: Ref<Record<string, boolean>>
  selectedSource: Ref<string>
  inResultFilter: Ref<string>
  sortBy: Ref<'default' | 'date' | 'size_desc' | 'size_asc'>
  selectedSubgroup: Ref<string>
  searchHistory: Ref<string[]>
  pluginTargets: Ref<SearchPluginTarget[]>
  pluginSelection: Ref<{ item: { title: string; magnet: string }; targets: SearchPluginTarget[] } | null>
  availableSources: ComputedRef<Map<string, number>>
  extractedSubgroups: ComputedRef<[string, number][]>
  filteredResults: ComputedRef<TorrentItem[]>
  loadSourceSettings: () => Promise<void>
  toggleSource: (src: SourceToggleDef) => Promise<void>
  loadPluginTargets: () => Promise<void>
  choosePlugin: (item: TorrentItem) => void
  loadSearchHistory: () => void
  removeHistoryItem: (item: string) => void
  clearAllHistory: () => void
  loadCapabilities: () => Promise<void>
  handleSearch: () => Promise<void>
  quickSearch: (keyword: string) => void
  clearQuery: () => void
  selectSubgroup: (group: string) => void
  extractItemSubgroup: (title: string) => string
  sourceLink: (item: TorrentItem) => string
  resourceMagnet: (item: TorrentItem) => string
  copyMagnet: (item: TorrentItem) => Promise<void>
  formatPubDate: (d?: string) => string
  cleanup: () => void
} {
  const { t, locale, batchProcessing, exitBatchMode, focusSearchInput } = opts

  const query = ref('')
  const results = ref<TorrentItem[]>([])
  const loading = ref(false)
  const error = ref('')
  const rawError = ref('')
  const sourceWarnings = ref<string[]>([])
  const hasSearched = ref(false)
  const lastSearchTime = ref('')
  const searchDuration = ref(0)
  const smartSearch = ref(false)
  const expandedQueries = ref<string[]>([])
  const usedAI = ref(false)
  const aiError = ref('')
  const aiConfigured = ref(false)

  const extraSources: SourceToggleDef[] = [
    { key: 'ACGRIP_ENABLED', label: 'ACG.RIP', tagKey: 'acgrip' },
    { key: 'NYAA_ENABLED', label: 'Nyaa', tagKey: 'nyaa' },
    { key: 'ANIMETOSHO_ENABLED', label: 'AnimeTosho', tagKey: 'animetosho' },
  ]
  const sourceEnabled = ref<Record<string, boolean>>({
    ACGRIP_ENABLED: false,
    NYAA_ENABLED: false,
    ANIMETOSHO_ENABLED: false,
  })
  const sourceToggling = ref<Record<string, boolean>>({})
  const selectedSource = ref('all')
  const inResultFilter = ref('')
  const sortBy = ref<'default' | 'date' | 'size_desc' | 'size_asc'>('default')
  const selectedSubgroup = ref(localStorage.getItem(FILTER_PREF_KEY) || 'all')
  const searchHistory = ref<string[]>([])
  const pluginTargets = ref<SearchPluginTarget[]>([])
  const pluginSelection = ref<{ item: { title: string; magnet: string }; targets: SearchPluginTarget[] } | null>(null)

  let catalogRequest = 0
  let searchRequest: AbortController | undefined

  async function loadSourceSettings() {
    try {
      const { data } = await request.get<Record<string, string>>('/settings')
      sourceEnabled.value = {
        ACGRIP_ENABLED: data?.ACGRIP_ENABLED === 'true',
        NYAA_ENABLED: data?.NYAA_ENABLED === 'true',
        ANIMETOSHO_ENABLED: data?.ANIMETOSHO_ENABLED === 'true',
      }
    } catch (e: any) {
      console.warn('Failed to load search source settings:', e)
      window.showToast?.(e?.response?.data?.error || t('search.sourceSettingsLoadFailed'), 'error')
    }
  }

  async function toggleSource(src: SourceToggleDef) {
    if (sourceToggling.value[src.key]) return
    const next = !sourceEnabled.value[src.key]
    sourceToggling.value[src.key] = true
    sourceEnabled.value[src.key] = next
    try {
      await request.put('/settings', { settings: { [src.key]: next ? 'true' : 'false' } })
      window.showToast?.(t(next ? 'search.sourceEnabledToast' : 'search.sourceDisabledToast', { label: src.label }), 'success')
    } catch (e: any) {
      sourceEnabled.value[src.key] = !next
      window.showToast?.(e?.response?.data?.error || t('search.sourceToggleFailed', { label: src.label }), 'error')
    } finally {
      sourceToggling.value[src.key] = false
    }
  }

  function humanizeError(raw: string): string {
    const lower = raw.toLowerCase()
    if (lower.includes('network is unreachable') || lower.includes('no such host') || lower.includes('lookup ')) {
      return t('search.networkErrors.dns')
    }
    if (lower.includes('timeout') || lower.includes('context deadline exceeded') || lower.includes('econnaborted')) {
      return t('search.networkErrors.timeout')
    }
    if (lower.includes('connection refused')) return t('search.networkErrors.refused')
    return raw
  }

  async function loadPluginTargets() {
    const generation = ++catalogRequest
    try {
      const { data } = await request.get<SearchPlugin[]>('/plugins')
      if (generation !== catalogRequest) return
      pluginTargets.value = data
        .filter(p => p.enabled && p.status === 'active')
        .flatMap(p =>
          (p.panel?.actions ?? [])
            .filter(a => a.placement === 'search_result' && a.input?.format === 'magnet' && a.result === 'message')
            .map(a => ({
              id: p.id,
              name: p.name,
              official: p.is_builtin === true && p.origin === 'official',
              action: a.id,
              label: a.label,
              url: p.url ?? '',
            }))
        )
    } catch {
      if (generation === catalogRequest) pluginTargets.value = []
    }
  }

  function sourceLink(item: TorrentItem) {
    for (const candidate of [item.episode_url, item.url]) {
      if (!candidate) continue
      try {
        const url = new URL(candidate)
        if (url.protocol === 'https:' || url.protocol === 'http:') return url.href
      } catch {}
    }
    return ''
  }

  function resourceMagnet(item: TorrentItem) {
    return item.magnet || item.alternate_magnet || ''
  }

  function choosePlugin(item: TorrentItem) {
    const magnet = resourceMagnet(item)
    if (magnet && pluginTargets.value.length) {
      pluginSelection.value = { item: { title: item.title, magnet }, targets: pluginTargets.value }
    }
  }

  function loadSearchHistory() {
    try {
      const raw = localStorage.getItem(SEARCH_HISTORY_KEY)
      if (raw) searchHistory.value = JSON.parse(raw)
    } catch {}
  }

  function saveSearchHistory(q: string) {
    const clean = q.trim()
    if (!clean) return
    searchHistory.value = Array.from(new Set([clean, ...searchHistory.value])).slice(0, 10)
    try {
      localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(searchHistory.value))
    } catch {}
  }

  function removeHistoryItem(item: string) {
    searchHistory.value = searchHistory.value.filter(s => s !== item)
    try {
      localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(searchHistory.value))
    } catch {}
  }

  function clearAllHistory() {
    searchHistory.value = []
    try {
      localStorage.removeItem(SEARCH_HISTORY_KEY)
    } catch {}
  }

  async function loadCapabilities() {
    try {
      const { data } = await request.get('/search/capabilities')
      aiConfigured.value = data.smart_search === true
    } catch {
      aiConfigured.value = false
    }
  }

  async function handleSearch() {
    const q = query.value.trim()
    if (!q || batchProcessing.value) return
    searchRequest?.abort()
    const current = new AbortController()
    searchRequest = current
    exitBatchMode()
    results.value = []
    expandedQueries.value = []
    usedAI.value = false
    aiError.value = ''
    lastSearchTime.value = ''
    saveSearchHistory(q)
    hasSearched.value = true
    loading.value = true
    error.value = ''
    rawError.value = ''
    sourceWarnings.value = []
    selectedSource.value = 'all'
    inResultFilter.value = ''
    const start = Date.now()
    try {
      if (smartSearch.value) {
        const resp = await request.post(
          '/search/smart',
          { query: q, limit: 60 },
          { timeout: 45000, signal: current.signal }
        )
        if (current.signal.aborted) return
        const data = resp?.data || {}
        results.value = data.items || []
        const bodyWarnings = normalizeSourceWarnings(data.warnings)
        const headerWarnings = parseSourceWarnings(resp?.headers)
        sourceWarnings.value = Array.from(new Set([...bodyWarnings, ...headerWarnings]))
        expandedQueries.value = data.expanded_queries || [q]
        usedAI.value = !!data.used_ai
        aiError.value = data.ai_error || ''
      } else {
        const resp = await request.get('/search', {
          params: { q },
          timeout: 30000,
          signal: current.signal,
        })
        if (current.signal.aborted) return
        results.value = resp?.data || []
        sourceWarnings.value = parseSourceWarnings(resp?.headers)
        expandedQueries.value = [q]
        usedAI.value = false
        aiError.value = ''
      }
      if (
        selectedSubgroup.value !== 'all' &&
        !results.value.some(item => item.title.includes(selectedSubgroup.value))
      ) {
        selectSubgroup('all')
      }
      lastSearchTime.value = new Date().toLocaleTimeString()
      searchDuration.value = Date.now() - start
    } catch (e: any) {
      if (current.signal.aborted) return
      const raw = e.response?.data?.error || e.message || t('search.error.failed')
      rawError.value = raw
      error.value = e.code === 'ECONNABORTED' ? t('search.error.timeout') : humanizeError(raw)
    } finally {
      if (current === searchRequest) loading.value = false
    }
  }

  function quickSearch(keyword: string) {
    query.value = keyword
    void handleSearch()
  }

  function clearQuery() {
    if (batchProcessing.value) return
    searchRequest?.abort()
    searchRequest = undefined
    loading.value = false
    hasSearched.value = false
    results.value = []
    error.value = ''
    rawError.value = ''
    sourceWarnings.value = []
    expandedQueries.value = []
    aiError.value = ''
    usedAI.value = false
    lastSearchTime.value = ''
    exitBatchMode()
    query.value = ''
    focusSearchInput()
  }

  const availableSources = computed(() => {
    const map = new Map<string, number>()
    for (const item of results.value) {
      const s = item.source || 'Other'
      map.set(s, (map.get(s) || 0) + 1)
    }
    return map
  })

  function selectSubgroup(group: string) {
    selectedSubgroup.value = group
    try {
      localStorage.setItem(FILTER_PREF_KEY, group)
    } catch {}
  }

  function extractItemSubgroup(title: string): string {
    const m = title.match(/^[\[【]([^\]】]+)[\]】]/)
    if (m && m[1]) {
      const g = m[1].trim()
      if (!/^(1080p|720p|4k|2160p|hevc|x264|x265|bilibili|web-dl)$/i.test(g) && g.length <= 28) return g
    }
    return ''
  }

  const extractedSubgroups = computed(() => {
    const map = new Map<string, number>()
    for (const item of results.value) {
      const g = extractItemSubgroup(item.title)
      if (g) map.set(g, (map.get(g) || 0) + 1)
    }
    return Array.from(map.entries()).sort((a, b) => b[1] - a[1]).slice(0, 10)
  })

  const filteredResults = computed(() => {
    let list = results.value
    if (selectedSource.value !== 'all') list = list.filter(item => item.source === selectedSource.value)
    if (selectedSubgroup.value !== 'all') list = list.filter(item => item.title.includes(selectedSubgroup.value))
    const kw = inResultFilter.value.trim().toLowerCase()
    if (kw) list = list.filter(item => item.title.toLowerCase().includes(kw))
    if (sortBy.value === 'date') {
      list = [...list].sort((a, b) => new Date(b.pub_date || 0).getTime() - new Date(a.pub_date || 0).getTime())
    } else if (sortBy.value === 'size_desc') {
      list = [...list].sort((a, b) => (b.size || 0) - (a.size || 0))
    } else if (sortBy.value === 'size_asc') {
      list = [...list].sort((a, b) => (a.size || 0) - (b.size || 0))
    }
    return list
  })

  async function copyMagnet(item: TorrentItem) {
    const magnet = resourceMagnet(item)
    if (!magnet) return
    const copied = await copyToClipboard(magnet)
    window.showToast?.(t(copied ? 'search.action.magnetCopied' : 'search.action.copyFailed'), copied ? 'success' : 'error')
  }

  function formatPubDate(d?: string): string {
    if (!d || d.startsWith('0001-01-01')) return ''
    const date = new Date(d)
    if (Number.isNaN(date.getTime())) return ''
    const hours = (Date.now() - date.getTime()) / 3600000
    if (hours >= 0 && hours < 1) return t('search.time.now')
    if (hours >= 1 && hours < 24) return t('search.time.hours', { count: Math.floor(hours) })
    if (hours >= 24 && hours < 48) return t('search.time.yesterday')
    if (hours >= 48 && hours < 744) return t('search.time.days', { count: Math.floor(hours / 24) })
    return date.toLocaleDateString(locale.value)
  }

  function cleanup() {
    ++catalogRequest
    searchRequest?.abort()
  }

  return {
    query,
    results,
    loading,
    error,
    rawError,
    sourceWarnings,
    hasSearched,
    lastSearchTime,
    searchDuration,
    smartSearch,
    expandedQueries,
    usedAI,
    aiError,
    aiConfigured,
    extraSources,
    sourceEnabled,
    sourceToggling,
    selectedSource,
    inResultFilter,
    sortBy,
    selectedSubgroup,
    searchHistory,
    pluginTargets,
    pluginSelection,
    availableSources,
    extractedSubgroups,
    filteredResults,
    loadSourceSettings,
    toggleSource,
    loadPluginTargets,
    choosePlugin,
    loadSearchHistory,
    removeHistoryItem,
    clearAllHistory,
    loadCapabilities,
    handleSearch,
    quickSearch,
    clearQuery,
    selectSubgroup,
    extractItemSubgroup,
    sourceLink,
    resourceMagnet,
    copyMagnet,
    formatPubDate,
    cleanup,
  }
}
