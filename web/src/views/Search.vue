<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChevronLeft, Plus } from 'lucide-vue-next'
import request from '../utils/request'
import SearchPluginDialog, { type SearchPluginTarget } from '../components/SearchPluginDialog.vue'
import SubscriptionReviewDialog, { type ReviewRelease } from '../components/SubscriptionReviewDialog.vue'
import SearchSourceBar, { type SourceToggleDef } from '../components/search/SearchSourceBar.vue'
import SearchResultList, { type SearchTorrentItem as TorrentItem } from '../components/search/SearchResultList.vue'
import SearchIdlePanel from '../components/search/SearchIdlePanel.vue'
import SearchGroupModal, { type SearchSubgroupInfo as SubgroupInfo } from '../components/search/SearchGroupModal.vue'
import { evaluateSubgroupSubmission, resolveMikanSelectionPayload } from '../utils/subscriptionRules'
import { useDefaultSubgroups } from '../composables/useDefaultSubgroups'

declare global {
  interface Window { showToast: (message: string, type?: 'success' | 'error' | 'info') => void }
}
interface SearchPlugin {
  id: string; name: string; enabled: boolean; status: string; origin: string; is_builtin: boolean; url?: string
  panel?: { actions: { id: string; label: string; placement?: string; input?: { format?: string }; result: string }[] }
}
const { t, locale } = useI18n()
const router = useRouter()
const route = useRoute()
const sourceBarRef = ref<InstanceType<typeof SearchSourceBar> | null>(null)
const query = ref('')
const results = ref<TorrentItem[]>([])
const loading = ref(false)
const error = ref('')
const rawError = ref('')
const hasSearched = ref(false)
const subscribed = ref<Set<string>>(new Set())
const subscribedIdMap = ref<Map<string, number>>(new Map())
const { defaultSubgroups, loadDefaultSubgroups, isDefaultSubgroup } = useDefaultSubgroups()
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
const sourceEnabled = ref<Record<string, boolean>>({ ACGRIP_ENABLED: false, NYAA_ENABLED: false, ANIMETOSHO_ENABLED: false })
const sourceToggling = ref<Record<string, boolean>>({})
const selectedSource = ref('all')
const inResultFilter = ref('')
const sortBy = ref<'default' | 'date' | 'size_desc' | 'size_asc'>('default')
const FILTER_PREF_KEY = 'anigo_search_filter_pref'
const selectedSubgroup = ref(localStorage.getItem(FILTER_PREF_KEY) || 'all')
const directDownloading = ref<Record<string, boolean>>({})
const batchMode = ref(false)
const selectedItems = ref<TorrentItem[]>([])
const batchProcessing = ref(false)
const pluginTargets = ref<SearchPluginTarget[]>([])
const pluginSelection = ref<{ item: { title: string; magnet: string }; targets: SearchPluginTarget[] } | null>(null)
let catalogRequest = 0
let searchRequest: AbortController | undefined
let activeView = true
const SEARCH_HISTORY_KEY = 'anigo_search_history'
const searchHistory = ref<string[]>([])
const reviewItems = ref<TorrentItem[]>([])
const showGroupModal = ref(false)
const groupSubmitting = ref(false)
let groupRequest: AbortController | undefined
const selectedItem = ref<TorrentItem | null>(null)
const subgroups = ref<SubgroupInfo[]>([])
const subgroupSearch = ref('')
const groupLoading = ref(false)
const groupError = ref('')
const selectedModalSubgroups = ref<Set<string>>(new Set())
const searchSubgroupPromptMode = ref<'missing_default' | 'no_selection' | null>(null)
const highlightSearchGroups = ref(false)
const normalizeSubKey = (value?: string) => (value || '').trim().toLowerCase()
function registerSubscribedId(id: unknown, keys: Array<string | undefined>) {
  if (typeof id !== 'number' || id <= 0) return
  const next = new Map(subscribedIdMap.value)
  for (const key of keys) { const clean = normalizeSubKey(key); if (clean) next.set(clean, id) }
  subscribedIdMap.value = next
}
function findSubscribedId(item: TorrentItem): number | undefined {
  return subscribedIdMap.value.get(normalizeSubKey(item.bangumi_id))
    ?? subscribedIdMap.value.get(normalizeSubKey(item.title))
}

async function loadSourceSettings() {
  try {
    const { data } = await request.get<Record<string, string>>('/settings')
    sourceEnabled.value = {
      ACGRIP_ENABLED: data?.ACGRIP_ENABLED === 'true',
      NYAA_ENABLED: data?.NYAA_ENABLED === 'true',
      ANIMETOSHO_ENABLED: data?.ANIMETOSHO_ENABLED === 'true',
    }
  } catch {}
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
    return '无法解析或连接资源站域名，请检查本地 DNS、宿主网络连通性或系统代理设置。'
  }
  if (lower.includes('timeout') || lower.includes('context deadline exceeded') || lower.includes('econnaborted')) {
    return '连接资源站响应超时，可在多源开关中切换直连站点（如 ACG.RIP）或检查代理后重试。'
  }
  if (lower.includes('connection refused')) return '目标站点或代理端口拒绝连接，请检查镜像域名或网络端口配置。'
  return raw
}

async function loadPluginTargets() {
  const generation = ++catalogRequest
  try {
    const { data } = await request.get<SearchPlugin[]>('/plugins')
    if (generation !== catalogRequest) return
    pluginTargets.value = data.filter(p => p.enabled && p.status === 'active').flatMap(p =>
      (p.panel?.actions ?? []).filter(a => a.placement === 'search_result' && a.input?.format === 'magnet' && a.result === 'message')
        .map(a => ({ id: p.id, name: p.name, official: p.is_builtin === true && p.origin === 'official', action: a.id, label: a.label, url: p.url ?? '' })))
  } catch {
    if (generation === catalogRequest) pluginTargets.value = []
  }
}
function sourceLink(item: TorrentItem) {
  for (const candidate of [item.episode_url, item.url]) {
    if (!candidate) continue
    try { const url = new URL(candidate); if (url.protocol === 'https:' || url.protocol === 'http:') return url.href } catch {}
  }
  return ''
}
function resourceMagnet(item: TorrentItem) { return item.magnet || item.alternate_magnet || '' }
function choosePlugin(item: TorrentItem) {
  const magnet = resourceMagnet(item)
  if (magnet && pluginTargets.value.length) pluginSelection.value = { item: { title: item.title, magnet }, targets: pluginTargets.value }
}
function loadSearchHistory() {
  try { const raw = localStorage.getItem(SEARCH_HISTORY_KEY); if (raw) searchHistory.value = JSON.parse(raw) } catch {}
}
function saveSearchHistory(q: string) {
  const clean = q.trim(); if (!clean) return
  searchHistory.value = Array.from(new Set([clean, ...searchHistory.value])).slice(0, 10)
  try { localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(searchHistory.value)) } catch {}
}
function removeHistoryItem(item: string) {
  searchHistory.value = searchHistory.value.filter(s => s !== item)
  try { localStorage.setItem(SEARCH_HISTORY_KEY, JSON.stringify(searchHistory.value)) } catch {}
}
function clearAllHistory() {
  searchHistory.value = []
  try { localStorage.removeItem(SEARCH_HISTORY_KEY) } catch {}
}

async function loadSubscribedList() {
  try {
    const { data } = await request.get('/subscriptions')
    if (Array.isArray(data)) {
      subscribed.value = new Set(data.map((s: any) => s.title_cn))
      for (const s of data) registerSubscribedId(s?.id, [s?.mikan_id, s?.bangumi_id, s?.metadata_id, s?.title_cn])
    }
  } catch {}
}
function handleSearchModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (searchSubgroupPromptMode.value) { searchSubgroupPromptMode.value = null; return }
  if (showGroupModal.value && !groupSubmitting.value) { closeGroups() }
}

onMounted(async () => {
  loadSearchHistory(); loadSubscribedList(); void loadDefaultSubgroups(); void loadSourceSettings(); void loadPluginTargets()
  window.addEventListener?.('focus', loadPluginTargets)
  window.addEventListener?.('keydown', handleSearchModalKeydown)
  const q = route.query.q
  if (typeof q === 'string' && q.trim()) { query.value = q; void handleSearch() }
  try { const { data } = await request.get('/search/capabilities'); aiConfigured.value = data.smart_search === true }
  catch { aiConfigured.value = false }
})

onUnmounted(() => {
  ++catalogRequest; activeView = false; searchRequest?.abort(); groupRequest?.abort()
  window.removeEventListener('focus', loadPluginTargets)
  window.removeEventListener?.('keydown', handleSearchModalKeydown)
})

const filteredSubgroups = computed(() => {
  if (!subgroupSearch.value.trim()) return subgroups.value
  const kw = subgroupSearch.value.toLowerCase()
  return subgroups.value.filter(g => g.name.toLowerCase().includes(kw))
})

async function handleSearch() {
  const q = query.value.trim()
  if (!q || batchProcessing.value) return
  searchRequest?.abort()
  const current = new AbortController(); searchRequest = current
  exitBatchMode()
  results.value = []; expandedQueries.value = []; usedAI.value = false; aiError.value = ''
  lastSearchTime.value = ''; saveSearchHistory(q); hasSearched.value = true; loading.value = true
  error.value = ''; rawError.value = ''; selectedSource.value = 'all'; inResultFilter.value = ''
  const start = Date.now()
  try {
    if (smartSearch.value) {
      const { data } = await request.post('/search/smart', { query: q, limit: 60 }, { timeout: 45000, signal: current.signal })
      if (current.signal.aborted) return
      results.value = data.items || []; expandedQueries.value = data.expanded_queries || [q]
      usedAI.value = !!data.used_ai; aiError.value = data.ai_error || ''
    } else {
      const { data } = await request.get('/search', { params: { q }, timeout: 30000, signal: current.signal })
      if (current.signal.aborted) return
      results.value = data || []; expandedQueries.value = [q]; usedAI.value = false; aiError.value = ''
    }
    lastSearchTime.value = new Date().toLocaleTimeString()
    searchDuration.value = Date.now() - start
  } catch (e: any) {
    if (current.signal.aborted) return
    const raw = e.response?.data?.error || e.message || t('search.error.failed') || '检索失败'
    rawError.value = raw
    error.value = e.code === 'ECONNABORTED' ? (t('search.error.timeout') || '检索超时') : humanizeError(raw)
  } finally { if (current === searchRequest) loading.value = false }
}
function quickSearch(keyword: string) { query.value = keyword; void handleSearch() }
function clearQuery() {
  if (batchProcessing.value) return
  searchRequest?.abort(); searchRequest = undefined
  loading.value = false; hasSearched.value = false; results.value = []; error.value = ''; rawError.value = ''
  expandedQueries.value = []; aiError.value = ''; usedAI.value = false; lastSearchTime.value = ''
  exitBatchMode(); query.value = ''; sourceBarRef.value?.focus()
}
const availableSources = computed(() => {
  const map = new Map<string, number>()
  for (const item of results.value) { const s = item.source || 'Other'; map.set(s, (map.get(s) || 0) + 1) }
  return map
})

function selectSubgroup(group: string) {
  selectedSubgroup.value = group
  try { localStorage.setItem(FILTER_PREF_KEY, group) } catch {}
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
  for (const item of results.value) { const g = extractItemSubgroup(item.title); if (g) map.set(g, (map.get(g) || 0) + 1) }
  return Array.from(map.entries()).sort((a, b) => b[1] - a[1]).slice(0, 10)
})

const filteredResults = computed(() => {
  let list = results.value
  if (selectedSource.value !== 'all') list = list.filter(item => item.source === selectedSource.value)
  if (selectedSubgroup.value !== 'all') list = list.filter(item => item.title.includes(selectedSubgroup.value))
  const kw = inResultFilter.value.trim().toLowerCase()
  if (kw) list = list.filter(item => item.title.toLowerCase().includes(kw))
  if (sortBy.value === 'date') list = [...list].sort((a, b) => new Date(b.pub_date || 0).getTime() - new Date(a.pub_date || 0).getTime())
  else if (sortBy.value === 'size_desc') list = [...list].sort((a, b) => (b.size || 0) - (a.size || 0))
  else if (sortBy.value === 'size_asc') list = [...list].sort((a, b) => (a.size || 0) - (b.size || 0))
  return list
})

function getItemKey(item: TorrentItem): string { return item.info_hash || item.magnet || item.url || item.title }
function canDownload(item: TorrentItem) { return Boolean(item.magnet || (item.url && (!item.url.includes('/Home/Bangumi/') || item.info_hash))) }
function queueDownload(item: TorrentItem) { return request.post('/downloads', { title: item.title, url: item.url, magnet: item.magnet, info_hash: item.info_hash }) }

async function directDownload(item: TorrentItem) {
  const key = getItemKey(item)
  if (!canDownload(item) || directDownloading.value[key]) return
  directDownloading.value[key] = true
  try {
    await queueDownload(item)
    window.showToast?.(t('search.action.downloadDirectSuccess') || '已添加到下载队列', 'success')
  } catch (e: any) {
    window.showToast?.(t('search.action.downloadDirectFailed', { error: e.response?.data?.error || e.message }) || '添加下载失败', 'error')
  } finally { directDownloading.value[key] = false }
}
function isItemSelected(item: TorrentItem): boolean { const key = getItemKey(item); return selectedItems.value.some(i => getItemKey(i) === key) }
function toggleItemSelection(item: TorrentItem) {
  const key = getItemKey(item)
  if (batchProcessing.value || !canDownload(item)) return
  const idx = selectedItems.value.findIndex(i => getItemKey(i) === key)
  if (idx >= 0) selectedItems.value.splice(idx, 1); else selectedItems.value.push(item)
}
const visibleDownloads = computed(() => filteredResults.value.filter(canDownload))
const allVisibleSelected = computed(() => visibleDownloads.value.length > 0 && visibleDownloads.value.every(isItemSelected))
function toggleSelectAll() {
  if (batchProcessing.value) return
  const selected = new Map(selectedItems.value.map(item => [getItemKey(item), item]))
  const remove = allVisibleSelected.value
  for (const item of visibleDownloads.value) { if (remove) selected.delete(getItemKey(item)); else selected.set(getItemKey(item), item) }
  selectedItems.value = [...selected.values()]
}
function exitBatchMode() { if (batchProcessing.value) return; batchMode.value = false; selectedItems.value = [] }

async function submitBatch(operation: 'download' | 'subscribe') {
  if (batchProcessing.value || !selectedItems.value.length) return
  const items = [...selectedItems.value]
  if (operation === 'subscribe') { reviewItems.value = items; return }
  const failed: TorrentItem[] = []
  batchProcessing.value = true
  for (const item of items) { if (!activeView) break; try { await queueDownload(item) } catch { failed.push(item) } }
  batchProcessing.value = false
  if (!activeView) return
  if (failed.length) {
    selectedItems.value = failed
    window.showToast?.(t('search.action.batchIncomplete', { succeeded: items.length - failed.length, failed: failed.length }), 'error')
  } else {
    window.showToast?.(t('search.action.batchDownloadSuccess', { count: items.length }), 'success')
    exitBatchMode()
  }
}
function markReviewedItems(items: ReviewRelease[], createdId?: number) {
  const accepted = new Set(items.map(item => item.title))
  for (const title of accepted) subscribed.value.add(title)
  registerSubscribedId(createdId, items.flatMap(item => [item.bangumi_id, item.title]))
  selectedItems.value = selectedItems.value.filter(item => !accepted.has(item.title))
  if (batchMode.value && !selectedItems.value.length) exitBatchMode()
}
function closeGroups() {
  groupRequest?.abort(); showGroupModal.value = false
  selectedModalSubgroups.value = new Set(); searchSubgroupPromptMode.value = null; highlightSearchGroups.value = false
}
function toggleModalSubgroup(name: string) {
  const next = new Set(selectedModalSubgroups.value)
  if (next.has(name)) next.delete(name); else next.add(name)
  selectedModalSubgroups.value = next
}
function focusSearchSubgroupList() { searchSubgroupPromptMode.value = null; highlightSearchGroups.value = true }

async function openSubscribe(item: TorrentItem) {
  if (groupSubmitting.value) return
  closeGroups()
  if (!item.bangumi_id || item.source !== 'Mikan') { reviewItems.value = [item]; return }
  const current = new AbortController()
  groupRequest = current; selectedItem.value = item; subgroups.value = []; selectedModalSubgroups.value = new Set()
  subgroupSearch.value = ''; groupError.value = ''; showGroupModal.value = true; groupLoading.value = true
  try {
    const { data } = await request.get('/mikan/groups', { params: { bangumi_id: item.bangumi_id }, timeout: 15000, signal: current.signal })
    if (!current.signal.aborted) subgroups.value = data || []
  } catch (e: any) {
    if (!current.signal.aborted) groupError.value = t(e.code === 'ECONNABORTED' ? 'schedule.error.timeout' : 'schedule.error.failed')
  } finally { if (groupRequest === current) groupLoading.value = false }
}

async function saveSubscription(item: TorrentItem, rssUrl: string, subgroupName?: string, allowedSubgroups?: string[]) {
  const { data } = await request.post<{ id?: number }>('/subscriptions', {
    title_cn: item.title,
    bangumi_id: item.source === 'Mikan' ? undefined : item.bangumi_id,
    mikan_id: item.source === 'Mikan' ? item.bangumi_id : undefined,
    rss_url: rssUrl || undefined, subgroup_name: subgroupName || undefined,
    subgroup_names: allowedSubgroups?.length ? allowedSubgroups : undefined,
    allowed_subgroups: allowedSubgroups?.length ? allowedSubgroups : undefined,
    filter_json: JSON.stringify({ source_url: item.url }), cover_url: item.cover_url || '',
  })
  subscribed.value.add(item.title)
  registerSubscribedId(data?.id, [item.bangumi_id, item.title])
}

async function subscribe(item: TorrentItem, rssUrl: string, subgroupName?: string, allowedSubgroups?: string[], usedDefaultGroups?: string[]) {
  if (groupSubmitting.value) return
  groupSubmitting.value = true
  try {
    await saveSubscription(item, rssUrl, subgroupName, allowedSubgroups)
    window.showToast?.(usedDefaultGroups?.length
      ? t('schedule.modal.subscribeSuccessDefault', { title: item.title, groups: usedDefaultGroups.join('、') })
      : (t('search.subscribed', { title: item.title }) || `成功订阅: ${item.title}`), 'success')
    closeGroups()
  } catch (e: any) {
    window.showToast?.(t('search.subscribeFailed', { error: e.response?.data?.error || e.message }) || '订阅失败', 'error')
  } finally { groupSubmitting.value = false }
}

async function confirmGroupSubscribe(options?: { allowUnrestricted?: boolean }) {
  if (!selectedItem.value) return
  const decision = evaluateSubgroupSubmission({
    selectedNames: Array.from(selectedModalSubgroups.value), defaultSubgroups: defaultSubgroups.value,
    availableGroups: subgroups.value, hasLiveGroupList: subgroups.value.length > 0, allowUnrestricted: options?.allowUnrestricted,
  })
  if (decision.action !== 'submit') {
    searchSubgroupPromptMode.value = decision.action === 'prompt_missing_default' ? 'missing_default' : 'no_selection'
    return
  }
  searchSubgroupPromptMode.value = null
  const payload = resolveMikanSelectionPayload(subgroups.value, decision.groups)
  await subscribe(selectedItem.value, payload.rss_url || '', payload.subgroup_name, payload.allowed_subgroups, decision.usedDefaults ? decision.groups : undefined)
}

async function copyMagnet(item: TorrentItem) {
  const magnet = resourceMagnet(item); if (!magnet) return
  let copied = false
  try { await navigator.clipboard.writeText(magnet); copied = true } catch {
    const input = document.createElement('textarea'); input.value = magnet
    try { document.body.appendChild(input); input.select(); copied = document.execCommand('copy') } catch { copied = false } finally { input.remove() }
  }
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
</script>

<template>
  <div class="space-y-5 pb-16">
    <!-- 顶部页头：第一个子元素必须为原生 <header>，仅使用 ChevronLeft/Plus/Search 图标（契约测试要求） -->
    <header class="app-page-header v2-panel p-4 sm:p-5">
      <div class="min-w-0 flex-1">
        <div class="flex items-center gap-2.5 flex-wrap">
          <h1 class="app-page-title">{{ $t('search.title') }}</h1>
          <span v-if="results.length > 0" class="v2-pill font-mono text-xs">{{ $t('search.resultsCount', { count: results.length }) }}</span>
        </div>
        <p class="app-page-subtitle">{{ $t('search.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <router-link to="/subscriptions/new" class="v2-btn v2-btn-sm">
          <Plus :size="15" aria-hidden="true" />
          <span>{{ $t('search.addManually') }}</span>
        </router-link>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="router.push('/schedule')">
          <ChevronLeft :size="15" />
          <span>{{ $t('search.back') }}</span>
        </button>
      </div>
    </header>

    <SearchSourceBar
      ref="sourceBarRef"
      v-model:query="query"
      v-model:smart-search="smartSearch"
      :loading="loading" :extra-sources="extraSources" :source-enabled="sourceEnabled" :source-toggling="sourceToggling"
      :ai-configured="aiConfigured" :ai-error="aiError" :expanded-queries="expandedQueries"
      :last-search-time="lastSearchTime" :search-duration="searchDuration" :results-count="results.length"
      :error="error" :raw-error="rawError"
      @search="handleSearch" @clear="clearQuery" @toggle-source="toggleSource" @clear-error="error = ''; rawError = ''"
    />

    <!-- 搜索加载骨架屏（契约保留在 Search.vue） -->
    <div v-if="loading && results.length === 0" class="space-y-3" data-testid="search-loading-skeleton">
      <div v-for="i in 5" :key="i" class="v2-panel p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3 animate-pulse">
        <div class="space-y-2 flex-1 min-w-0">
          <div class="h-4 w-3/4 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="flex items-center gap-2">
            <div class="h-3 w-16 rounded-full bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-20 rounded-full bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-24 rounded-full bg-[var(--v2-surface-2)]"></div>
          </div>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="h-8 w-20 rounded-lg bg-[var(--v2-surface-2)]"></div>
          <div class="h-8 w-20 rounded-lg bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>
    </div>

    <SearchResultList
      v-if="results.length > 0"
      v-model:selected-source="selectedSource" v-model:in-result-filter="inResultFilter" v-model:sort-by="sortBy"
      :results-count="results.length" :filtered-results="filteredResults" :available-sources="availableSources"
      :extracted-subgroups="extractedSubgroups" :selected-subgroup="selectedSubgroup"
      :batch-mode="batchMode" :batch-processing="batchProcessing" :selected-items="selectedItems"
      :visible-downloads-count="visibleDownloads.length" :all-visible-selected="allVisibleSelected"
      :direct-downloading="directDownloading" :plugin-targets-count="pluginTargets.length" :subscribed="subscribed"
      :is-item-selected="isItemSelected" :can-download="canDownload" :get-item-key="getItemKey"
      :resource-magnet="resourceMagnet" :source-link="sourceLink" :format-pub-date="formatPubDate"
      :find-subscribed-id="findSubscribedId" :extract-item-subgroup="extractItemSubgroup"
      @select-subgroup="selectSubgroup" @toggle-batch-mode="batchMode ? exitBatchMode() : (batchMode = true)"
      @exit-batch-mode="exitBatchMode" @toggle-select-all="toggleSelectAll" @submit-batch="submitBatch"
      @toggle-item="toggleItemSelection" @direct-download="directDownload" @choose-plugin="choosePlugin"
      @copy-magnet="copyMagnet" @open-subscribe="openSubscribe" @view-detail="id => router.push(`/subscriptions/${id}`)"
    />

    <SearchIdlePanel
      v-else-if="!loading && results.length === 0"
      :has-searched="hasSearched" :error="error" :search-history="searchHistory"
      @quick-search="quickSearch" @remove-history="removeHistoryItem" @clear-history="clearAllHistory"
    />

    <SearchGroupModal
      v-model:subgroup-search="subgroupSearch"
      :show-group-modal="showGroupModal" :group-submitting="groupSubmitting" :group-loading="groupLoading" :group-error="groupError"
      :selected-title="selectedItem?.title || ''" :subgroups="subgroups" :filtered-subgroups="filteredSubgroups"
      :selected-modal-subgroups="selectedModalSubgroups" :default-subgroups="defaultSubgroups"
      :highlight-search-groups="highlightSearchGroups" :search-subgroup-prompt-mode="searchSubgroupPromptMode"
      :is-default-subgroup="isDefaultSubgroup"
      @close="closeGroups" @toggle-subgroup="toggleModalSubgroup" @confirm="confirmGroupSubscribe"
      @subscribe-empty="selectedItem && subscribe(selectedItem, '')" @focus-subgroup-list="focusSearchSubgroupList"
    />

    <SubscriptionReviewDialog v-if="reviewItems.length" :items="reviewItems" @saved="markReviewedItems" @close="reviewItems = []" />
    <SearchPluginDialog v-if="pluginSelection" :item="pluginSelection.item" :targets="pluginSelection.targets" @close="pluginSelection = null; loadPluginTargets()" />
  </div>
</template>
