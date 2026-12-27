<script setup lang="ts">
import { ref, computed, watch, nextTick, onBeforeUnmount, onMounted, onUnmounted } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import { listEntry, listView, saveListView, type ListFilter, type ListSort } from '../utils/subscriptionListHistory'
import { extractETag, getViewCache, setViewCache } from '../utils/viewCache'
import request from '../utils/request'
import {
  Search, AlertTriangle, X, LayoutGrid, RefreshCw,
  RotateCcw, Trash2, Check, ImagePlus,
} from 'lucide-vue-next'
import SubscriptionCard from '../components/SubscriptionCard.vue'
import { useI18n } from 'vue-i18n'
import SubscriptionsHeader from '../components/subscription/SubscriptionsHeader.vue'
import SubscriptionsAiDrawer from '../components/subscription/SubscriptionsAiDrawer.vue'
import SubscriptionsListView from '../components/subscription/SubscriptionsListView.vue'
import SubscriptionsTrashView from '../components/subscription/SubscriptionsTrashView.vue'
import SubscriptionsTaskCenter from '../components/subscription/SubscriptionsTaskCenter.vue'
import SubscriptionsBatchDeleteModal from '../components/subscription/SubscriptionsBatchDeleteModal.vue'
import { useSubscriptionsDeleteQueue } from '../composables/useSubscriptionsDeleteQueue'

const { t } = useI18n()

interface Subscription {
  id: number
  title_cn: string
  title_en: string
  title_jp: string
  year: number
  season: number
  bangumi_id: string
  subgroup_name: string
  cover_url: string
  anime_type: string
  total_episodes: number
  current_episodes: number
  stalled_episodes: number
  enabled: boolean
  completed: boolean
  created_at: string
  updated_at: string
  deleted_at?: string
}

const router = useRouter()
const cachedActiveSubs = getViewCache<Subscription[]>('subscriptions:active')
const subs = ref<Subscription[]>(cachedActiveSubs?.data ?? [])
const loading = ref(!cachedActiveSubs)
let subsEtag = cachedActiveSubs?.etag
const error = ref('')
const deletingId = ref<number | null>(null)
const session = localStorage.getItem('token')
const previousEntry = window.history?.state?.subscriptionListEntry
const entry = listEntry(window.history)
const saved = listView(entry, session)
const filterText = ref(saved?.search ?? '')
const filterType = ref<ListFilter>(saved?.filter ?? 'all')
const sortBy = ref<ListSort>(saved?.sort ?? 'created_at')

const viewMode = ref<'grid' | 'list'>(
  localStorage.getItem('anigo_subs_view_mode') === 'list' ? 'list' : 'grid'
)
function setViewMode(mode: 'grid' | 'list') {
  viewMode.value = mode
  localStorage.setItem('anigo_subs_view_mode', mode)
}

const aiDrawerOpen = ref(false)
const aiInput = ref('')
const aiParsing = ref(false)
const aiResult = ref<any | null>(null)
const aiSubscribing = ref(false)

function openDetail(id: number) {
  router.push({ name: 'subscription-detail', params: { id }, state: { subscriptionListOrigin: entry ?? null } })
}

onBeforeRouteLeave(to => {
  if (!entry || !session || localStorage.getItem('token') !== session) return
  const id = to.name === 'subscription-detail' ? Number(to.params.id) : 0
  const card = id ? document.querySelector(`[data-subscription-id="${id}"]`) : null
  saveListView(entry, session, {
    search: filterText.value, filter: filterType.value, sort: sortBy.value, y: window.scrollY,
    card: card ? { id, top: card.getBoundingClientRect().top } : undefined,
  })
})

async function restoreScroll(ready: Promise<unknown>) {
  await ready
  await nextTick()
  if (window.history.state?.subscriptionListEntry !== entry || localStorage.getItem('token') !== session) return
  if (saved && (error.value || filterText.value !== saved.search || filterType.value !== saved.filter || sortBy.value !== saved.sort)) return
  window.scrollTo({ top: saved?.y ?? 0, behavior: 'instant' })
  if (!saved?.card) return
  const bounds = document.querySelector(`[data-subscription-id="${saved.card.id}"]`)?.getBoundingClientRect()
  if (bounds && (bounds.bottom <= 0 || bounds.top >= window.innerHeight)) {
    window.scrollBy({ top: bounds.top - saved.card.top, behavior: 'instant' })
  }
}

const deletedSubs = ref<Subscription[]>([])
const deletedLoading = ref(false)
const deletedSubsCount = computed(() => deletedSubs.value.length)

const activeSubsCount = computed(() => subs.value.filter(s => s.enabled && !s.completed).length)
const completedSubsCount = computed(() => subs.value.filter(s => s.completed).length)
const stalledSubsCount = computed(() => subs.value.filter(s => s.stalled_episodes > 0).length)

const statusTabs = computed(() => [
  { key: 'all' as ListFilter, label: t('subs.stats.all'), count: subs.value.length },
  { key: 'active' as ListFilter, label: t('subs.stats.active'), count: activeSubsCount.value },
  { key: 'completed' as ListFilter, label: t('subs.stats.completed'), count: completedSubsCount.value },
  { key: 'stalled' as ListFilter, label: t('subs.stats.stalled'), count: stalledSubsCount.value },
  { key: 'recycle' as ListFilter, label: t('subs.filter.recycle'), count: deletedSubsCount.value },
])

const {
  batchDeleteMode,
  batchDeleteSelected,
  undoBarVisible,
  remainingSeconds,
  deleteModalOpen,
  deletingSub,
  deleteFilesChecked,
  batchDeleteModalOpen,
  batchDeleteFilesChecked,
  pendingDeletes,
  undoDeleteFiles,
  undoCount,
  enterBatchDeleteMode,
  exitBatchDeleteMode,
  toggleBatchSelect,
  openBatchDeleteModal,
  confirmBatchDeleteWithFiles,
  scheduleDelete,
  executePendingDeletes,
  undoDelete,
  isPending,
  handleDelete,
  confirmSingleDelete,
  cleanup: cleanupDeleteQueue,
} = useSubscriptionsDeleteQueue<Subscription>({ subs, error, t })

function proxyImage(url: string | undefined): string {
  if (!url) return ''
  if (url.startsWith('/api/') || url.startsWith('data:') || url.includes('api/proxy/image')) return url
  let target = url
  if (url.startsWith('//')) target = 'https:' + url
  return `/api/proxy/image?url=${encodeURIComponent(target)}`
}

const filteredSubs = computed(() => {
  let list = filterType.value === 'recycle' ? [...deletedSubs.value] : [...subs.value]
  if (filterType.value === 'active') list = list.filter(s => s.enabled && !s.completed)
  else if (filterType.value === 'completed') list = list.filter(s => s.completed)
  else if (filterType.value === 'stalled') list = list.filter(s => s.stalled_episodes > 0)

  const q = filterText.value.trim().toLowerCase()
  if (q) {
    list = list.filter(s =>
      s.title_cn.toLowerCase().includes(q) ||
      (s.title_en && s.title_en.toLowerCase().includes(q)) ||
      (s.subgroup_name && s.subgroup_name.toLowerCase().includes(q)) ||
      (s.year && String(s.year).includes(q))
    )
  }

  list.sort((a, b) => {
    if (sortBy.value === 'title') return a.title_cn.localeCompare(b.title_cn)
    if (sortBy.value === 'progress') {
      const pa = a.total_episodes ? a.current_episodes / a.total_episodes : 0
      const pb = b.total_episodes ? b.current_episodes / b.total_episodes : 0
      if (pa !== pb) return pb - pa
      return b.current_episodes - a.current_episodes
    }
    if (sortBy.value === 'year') return b.year - a.year
    return new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
  })

  return list
})

const selectableVisibleSubs = computed(() => filterType.value === 'recycle'
  ? []
  : filteredSubs.value.filter(sub => !isPending(sub.id)))
const allVisibleSelected = computed(() => selectableVisibleSubs.value.length > 0
  && selectableVisibleSubs.value.every(sub => batchDeleteSelected.value.has(sub.id)))

function toggleSelectAllBatch() {
  const deselect = allVisibleSelected.value
  for (const { id } of selectableVisibleSubs.value) {
    if (deselect) batchDeleteSelected.value.delete(id)
    else batchDeleteSelected.value.add(id)
  }
}

let listClosed = false

function coalesceRefresh(load: () => Promise<void>) {
  let pending: Promise<void> | undefined
  let requested = false
  return () => {
    if (pending) {
      requested = true
      return pending
    }
    pending = (async () => {
      try {
        do {
          requested = false
          await load()
        } while (requested && !listClosed && !document.hidden)
      } finally {
        pending = undefined
      }
    })()
    return pending
  }
}

const fetchSubscriptions = coalesceRefresh(async () => {
  error.value = ''
  try {
    const config = subsEtag
      ? {
          headers: { 'If-None-Match': subsEtag },
          validateStatus: (status: number) => (status >= 200 && status < 300) || status === 304,
        }
      : undefined
    const res = config ? await request.get('/subscriptions', config) : await request.get('/subscriptions')
    if (res.status === 304) return
    subs.value = res.data || []
    const etag = extractETag(res.headers)
    subsEtag = etag
    setViewCache('subscriptions:active', subs.value, etag)
  } catch (e: any) {
    if (subs.value.length === 0) {
      error.value = e.response?.data?.error || t('subscriptions.error.load')
    }
  } finally {
    loading.value = false
  }
})

const fetchDeletedSubscriptions = coalesceRefresh(async () => {
  deletedLoading.value = true
  try {
    const { data } = await request.get('/subscriptions?deleted=true')
    deletedSubs.value = data || []
  } catch (e: any) {
    console.error('Failed to load recycle bin:', e)
  } finally {
    deletedLoading.value = false
  }
})

async function restoreSubscription(ids: number[]) {
  if (ids.length === 0) return
  try {
    await request.post('/subscriptions/batch-restore', { ids })
    window.showToast(t('subs.recycle.restoreSuccess', { count: ids.length }), 'success')
    await Promise.all([fetchSubscriptions(), fetchDeletedSubscriptions()])
  } catch (e: any) {
    window.showToast(e.response?.data?.error || t('subs.error.op'), 'error')
  }
}

watch(filterType, (newVal) => {
  if (newVal === 'recycle') fetchDeletedSubscriptions()
})

async function parseAiTask() {
  if (!aiInput.value.trim()) return
  aiParsing.value = true
  aiResult.value = null
  try {
    const { data } = await request.post('/parse', { input: aiInput.value.trim() })
    aiResult.value = data
  } catch (e: any) {
    window.showToast(e.response?.data?.error || t('subsP10.parseInputFailed'), 'error')
  } finally {
    aiParsing.value = false
  }
}

async function applyAiSubscribe() {
  if (!aiResult.value || !aiResult.value.title) return
  aiSubscribing.value = true
  try {
    const payload: any = {
      title_cn: aiResult.value.title,
      season: aiResult.value.season || 1,
      source_name: 'Mikan',
    }
    if (aiResult.value.subgroup_pref) {
      payload.subgroup_name = aiResult.value.subgroup_pref
      payload.allowed_subgroups = [aiResult.value.subgroup_pref]
    }
    await request.post('/subscriptions', payload)
    window.showToast(t('subs.quickSubscribeSuccess'), 'success')
    aiResult.value = null
    aiInput.value = ''
    await fetchSubscriptions()
  } catch (e: any) {
    window.showToast(e.response?.data?.error || t('subs.error.op'), 'error')
  } finally {
    aiSubscribing.value = false
  }
}

function adjustAiRules() {
  if (!aiResult.value) return
  router.push({
    path: '/subscriptions/new',
    query: {
      title: aiResult.value.title || '',
      season: String(aiResult.value.season || 1),
      subgroup: aiResult.value.subgroup_pref || undefined,
    },
  })
}

async function toggleEnabled(sub: Subscription) {
  try {
    await request.put(`/subscriptions/${sub.id}`, { enabled: !sub.enabled })
    sub.enabled = !sub.enabled
  } catch (e: any) {
    error.value = e.response?.data?.error || t('subscriptions.error.operation')
  }
}

declare global {
  interface Window {
    showToast: (message: string, type?: 'success' | 'error' | 'info') => void
  }
}

async function triggerSupplement(sub: any) {
  try {
    await request.post(`/subscriptions/${sub.id}/trigger-supplement`)
    window.showToast(t('subs.supplementTriggered'))
  } catch (e: any) {
    error.value = e.response?.data?.error || t('subs.error.supplement')
    window.showToast(error.value, 'error')
  }
}

async function triggerSupplementAll() {
  try {
    const { data } = await request.post('/subscriptions/supplement-all')
    window.showToast(data.message || t('subs.supplementAllTriggered'), 'success')
  } catch (e: any) {
    error.value = e.response?.data?.error || t('subs.error.supplementAll')
    window.showToast(error.value, 'error')
  }
}

const mergingCollections = ref(false)
const healingCovers = ref(false)
const coverHealResult = ref<{ checked: number; healed: number; failed: number; remaining: number } | null>(null)

function needsCoverHealLocal(url: string | undefined): boolean {
  const u = (url || '').trim().toLowerCase()
  if (!u) return true
  return u.includes('mikanime.tv') || u.includes('mikanani.')
}

const missingCoverCount = computed(() => subs.value.filter(sub => needsCoverHealLocal(sub.cover_url)).length)

async function triggerHealCovers() {
  if (healingCovers.value) return
  healingCovers.value = true
  coverHealResult.value = null
  try {
    const { data } = await request.post('/subscriptions/heal-covers')
    const checked = Number(data?.checked ?? 0)
    const healed = Number(data?.healed ?? 0)
    const failed = Number(data?.failed ?? 0)
    const remaining = Number(data?.remaining ?? 0)
    coverHealResult.value = { checked, healed, failed, remaining }
    if (healed > 0 && failed > 0) {
      window.showToast(t('subs.healCovers.partial', { checked, healed, failed }), 'info')
    } else if (healed > 0) {
      window.showToast(t('subs.healCovers.done', { checked, healed }), 'success')
    } else {
      window.showToast(t('subs.healCovers.noChanges', { checked }), 'info')
    }
    if (healed > 0) await fetchSubscriptions()
  } catch (e: any) {
    window.showToast(e.response?.data?.error || t('subs.healCovers.error'), 'error')
  } finally {
    healingCovers.value = false
  }
}

function listCoverFailed(event: Event) {
  const img = event.currentTarget as HTMLImageElement
  if (!img || img.src.startsWith('data:')) return
  img.src = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='88' height='128' viewBox='0 0 88 128'%3E%3Crect width='88' height='128' fill='%2318181b'/%3E%3Crect x='28' y='48' width='32' height='24' rx='4' fill='none' stroke='%2352525b' stroke-width='2'/%3E%3Ccircle cx='38' cy='56' r='2.5' fill='%2352525b'/%3E%3Cpath d='M30 69l10-9 8 7 4-4 6 6' fill='none' stroke='%2352525b' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E"
}

async function triggerMergeCollections() {
  mergingCollections.value = true
  try {
    const { data } = await request.post('/subscriptions/merge-collections', { apply: true })
    const count = data?.data?.total_applied ?? 0
    if (count > 0) {
      window.showToast(t('subs.mergeCollectionsSuccess', { count }), 'success')
      await fetchSubscriptions()
    } else {
      window.showToast(data?.message || t('subs.mergeCollectionsNoChanges'), 'info')
    }
  } catch (e: any) {
    window.showToast(e.response?.data?.error || t('subs.error.op'), 'error')
  } finally {
    mergingCollections.value = false
  }
}

let refreshTimer: ReturnType<typeof setInterval>
const taskCenter = ref({
  active: false,
  total: 0,
  completed: 0,
  logs: [] as { id: number; title: string; message: string }[],
  minimized: false
})

const addLog = (title: string, message: string) => {
  taskCenter.value.logs.unshift({ id: Date.now() + Math.random(), title, message })
  if (taskCenter.value.logs.length > 50) taskCenter.value.logs.pop()
}
let eventSource: EventSource | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | undefined

function closeEventStream() {
  clearTimeout(reconnectTimer)
  if (eventSource) {
    eventSource.onerror = null
    eventSource.close()
    eventSource = null
  }
}

function setupEventStream() {
  const token = localStorage.getItem('token')
  const apiPath = window.location.origin + '/api/events/stream' + (token ? '?token=' + token : '')
  eventSource = new EventSource(apiPath)

  eventSource.onerror = () => {
    closeEventStream()
    reconnectTimer = setTimeout(setupEventStream, 5000)
  }
  eventSource.onmessage = (event) => {
    const ev = JSON.parse(event.data)
    const payload = ev.Payload || {}

    if (ev.Type === 'supplement.triggered') {
      taskCenter.value.active = true
      taskCenter.value.total++
      addLog(payload.title, t('subsP10.supplementStart'))
    } else if (ev.Type === 'supplement.completed') {
      taskCenter.value.completed++
      if (payload.error) {
        addLog(payload.title, t('subsP10.supplementError', { error: payload.error }))
      } else if (!payload.new_count) {
        addLog(payload.title, t('subsP10.supplementDoneNoNew'))
      } else {
        addLog(payload.title, t('subsP10.supplementDoneAdded', { count: payload.new_count }))
      }
      if (payload.new_count > 0 && !document.hidden) void fetchSubscriptions()
      setTimeout(() => {
        if (taskCenter.value.completed >= taskCenter.value.total) {
          taskCenter.value.active = false
          taskCenter.value.total = 0
          taskCenter.value.completed = 0
        }
      }, 10000)
    } else if (ev.Type === 'supplement.progress') {
      const stage = String(payload.stage || payload.action || payload.kind || '').toLowerCase()
      const isAdded = stage === 'added' || stage === 'download_added' || Boolean(payload.message && payload.message.includes('已添加下载'))
      const isFetched = stage === 'fetched' || stage === 'candidates_fetched' || Boolean(payload.message && payload.message.includes('获取到'))
      if (payload.message && (isAdded || isFetched)) {
        addLog(payload.title, payload.message)
      }
      if (isAdded && !document.hidden) void fetchSubscriptions()
    }
  }
}

function refreshVisible(includeDeleted = false) {
  if (document.hidden) return
  void fetchSubscriptions()
  if (includeDeleted || filterType.value === 'recycle') void fetchDeletedSubscriptions()
}

const onVisibilityChange = () => refreshVisible(true)

onMounted(() => {
  const active = fetchSubscriptions()
  const deleted = fetchDeletedSubscriptions()
  if (previousEntry) {
    void restoreScroll(filterType.value === 'recycle' ? Promise.all([active, deleted]) : active)
  } else {
    window.scrollTo?.({ top: 0, behavior: 'instant' })
  }
  setupEventStream()
  document.addEventListener('visibilitychange', onVisibilityChange)
  window.addEventListener?.('keydown', handleSubsModalKeydown)
  refreshTimer = setInterval(refreshVisible, 30000)
})

function handleSubsModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (deleteModalOpen.value) {
    deleteModalOpen.value = false
  } else if (batchDeleteModalOpen.value) {
    batchDeleteModalOpen.value = false
  }
}

onBeforeUnmount(() => {
  window.removeEventListener?.('keydown', handleSubsModalKeydown)
})

onUnmounted(() => {
  listClosed = true
  document.removeEventListener('visibilitychange', onVisibilityChange)
  clearInterval(refreshTimer)
  closeEventStream()
  cleanupDeleteQueue()
})

void scheduleDelete
void executePendingDeletes
void pendingDeletes
</script>

<template>
  <div class="space-y-5 pb-16">
    <SubscriptionsHeader
      :status-tabs="statusTabs"
      :filter-type="filterType"
      :filter-text="filterText"
      :sort-by="sortBy"
      :view-mode="viewMode"
      :ai-drawer-open="aiDrawerOpen"
      :loading="loading"
      :healing-covers="healingCovers"
      :merging-collections="mergingCollections"
      :missing-cover-count="missingCoverCount"
      :batch-delete-mode="batchDeleteMode"
      :batch-delete-selected-size="batchDeleteSelected.size"
      :selectable-visible-count="selectableVisibleSubs.length"
      :all-visible-selected="allVisibleSelected"
      :filtered-count="filteredSubs.length"
      :total-count="subs.length"
      @update:filter-type="filterType = $event"
      @update:filter-text="filterText = $event"
      @update:sort-by="sortBy = $event"
      @set-view-mode="setViewMode"
      @toggle-ai-drawer="aiDrawerOpen = !aiDrawerOpen"
      @toggle-select-all="toggleSelectAllBatch"
      @exit-batch-delete="exitBatchDeleteMode"
      @open-batch-delete-modal="openBatchDeleteModal"
      @enter-batch-delete="enterBatchDeleteMode"
      @trigger-supplement-all="triggerSupplementAll"
      @trigger-heal-covers="triggerHealCovers"
      @trigger-merge-collections="triggerMergeCollections"
      @new-subscription="router.push('/subscriptions/new')"
    >
      <SubscriptionsAiDrawer
        :open="aiDrawerOpen"
        :ai-input="aiInput"
        :ai-parsing="aiParsing"
        :ai-result="aiResult"
        :ai-subscribing="aiSubscribing"
        @update:ai-input="aiInput = $event"
        @parse="parseAiTask"
        @subscribe="applyAiSubscribe"
        @adjust-rules="adjustAiRules"
        @search="(title) => router.push(`/search?q=${encodeURIComponent(title)}`)"
      />
    </SubscriptionsHeader>

    <Transition name="fade">
      <div
        v-if="healingCovers || coverHealResult"
        class="v2-panel px-4 py-3 flex items-center justify-between gap-3 border"
        :class="healingCovers ? 'border-[var(--v2-accent)]/35 bg-[var(--v2-accent)]/10 text-[var(--v2-ink)]' : (coverHealResult && coverHealResult.healed > 0 ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-400' : 'border-[var(--v2-border-strong)] bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]')"
      >
        <div class="flex items-center gap-2.5 text-xs font-medium min-w-0">
          <RefreshCw v-if="healingCovers" :size="15" class="animate-spin text-[var(--v2-accent)] shrink-0" />
          <Check v-else-if="coverHealResult && coverHealResult.healed > 0" :size="15" class="shrink-0" />
          <ImagePlus v-else :size="15" class="shrink-0" />
          <span v-if="healingCovers">{{ $t('subs.healCovers.running') }}</span>
          <span v-else-if="coverHealResult && coverHealResult.healed > 0 && coverHealResult.failed > 0">
            {{ $t('subs.healCovers.partial', coverHealResult) }}
          </span>
          <span v-else-if="coverHealResult && coverHealResult.healed > 0">
            {{ $t('subs.healCovers.done', coverHealResult) }}
          </span>
          <span v-else-if="coverHealResult">
            {{ $t('subs.healCovers.noChanges', coverHealResult) }}
          </span>
        </div>
        <button v-if="!healingCovers" type="button" class="p-1 rounded hover:bg-black/10 shrink-0" @click="coverHealResult = null">
          <X :size="14" />
        </button>
      </div>
    </Transition>

    <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex items-center justify-between gap-3">
      <div class="flex items-center gap-2.5 text-xs font-medium">
        <AlertTriangle :size="18" class="shrink-0" />
        <span>{{ error }}</span>
      </div>
      <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="error = ''">
        <X :size="14" />
      </button>
    </div>

    <div v-if="loading" class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 animate-pulse">
      <div v-for="i in 12" :key="i" class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
    </div>

    <div v-else-if="filteredSubs.length === 0" class="v2-panel py-16 px-6 text-center space-y-3">
      <div class="w-12 h-12 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
        <Trash2 v-if="filterType === 'recycle'" :size="22" />
        <LayoutGrid v-else :size="22" />
      </div>
      <h3 class="text-base font-bold text-[var(--v2-ink)]">
        {{ filterType === 'recycle' ? $t('subs.recycle.emptyTitle') : (subs.length > 0 ? $t('subs.empty.noResults') : $t('subs.empty.noSubs')) }}
      </h3>
      <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto">
        {{ filterType === 'recycle' ? $t('subs.recycle.emptyDesc') : (subs.length > 0 ? $t('subs.empty.noResultsDesc') : $t('subs.empty.noSubsDesc')) }}
      </p>
      <div class="pt-2">
        <button v-if="filterType === 'recycle'" type="button" class="v2-btn v2-btn-sm" @click="filterType = 'all'">
          <RotateCcw :size="13" /><span>{{ $t('subsP10.backToActive') }}</span>
        </button>
        <button v-else-if="subs.length === 0" type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="router.push('/search')">
          <Search :size="13" /><span>{{ $t('subs.empty.discover') }}</span>
        </button>
        <button v-else type="button" class="v2-btn v2-btn-sm" @click="filterText = ''; filterType = 'all'">
          <RefreshCw :size="13" /><span>{{ $t('subs.empty.clear') }}</span>
        </button>
      </div>
    </div>

    <SubscriptionsTrashView
      v-else-if="filterType === 'recycle'"
      :items="filteredSubs"
      :proxy-image="proxyImage"
      @restore="restoreSubscription"
    />

    <SubscriptionsListView
      v-else-if="viewMode === 'list'"
      :items="filteredSubs"
      :batch-delete-mode="batchDeleteMode"
      :batch-delete-selected="batchDeleteSelected"
      :is-pending="isPending"
      :proxy-image="proxyImage"
      :list-cover-failed="listCoverFailed"
      @toggle-select="toggleBatchSelect"
      @open-detail="openDetail"
      @supplement="triggerSupplement"
      @toggle-enabled="(sub) => toggleEnabled(sub as any)"
      @delete="(sub) => handleDelete(sub as any)"
    />

    <div v-else class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7">
      <SubscriptionCard
        v-for="sub in filteredSubs"
        :key="sub.id"
        :sub="sub"
        :data-subscription-id="sub.id"
        :deleting="deletingId === sub.id"
        :pending="isPending(sub.id)"
        :batch-delete-mode="batchDeleteMode && !isPending(sub.id)"
        :batch-selected="batchDeleteSelected.has(sub.id)"
        @click="batchDeleteMode ? (!isPending(sub.id) && toggleBatchSelect(sub.id)) : openDetail(sub.id)"
        @toggle="toggleEnabled(sub)"
        @delete="isPending(sub.id) ? null : handleDelete(sub)"
        @supplement="triggerSupplement(sub)"
      />
    </div>

    <Transition name="fade">
      <div v-if="undoBarVisible" class="fixed bottom-16 lg:bottom-5 left-0 right-0 z-50 px-4 pointer-events-none">
        <div class="max-w-lg mx-auto v2-panel border border-[var(--v2-border-strong)] shadow-2xl px-5 py-3.5 flex items-center gap-4 pointer-events-auto">
          <span class="text-xs sm:text-sm font-semibold flex-1 text-[var(--v2-ink)]">
            {{ $t('subs.undo.msg', { seconds: remainingSeconds, count: undoCount, files: undoDeleteFiles ? $t('subs.undo.withFiles') : '' }) }}
          </span>
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="undoDelete">{{ $t('subs.undo.btn') }}</button>
        </div>
      </div>
    </Transition>

    <dialog v-if="deleteModalOpen" role="dialog" aria-modal="true" class="modal modal-open" @click.self="deleteModalOpen = false">
      <div class="modal-box max-h-[90vh] overflow-y-auto">
        <h3 class="text-base font-bold mb-2 min-w-0 truncate">{{ $t('subs.modal.deleteTitle', { title: deletingSub?.title_cn }) }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mb-4">{{ $t('subs.modal.deleteDesc') }}</p>
        <label class="flex items-center gap-2.5 p-3 v2-panel-muted cursor-pointer mb-5">
          <input type="checkbox" v-model="deleteFilesChecked" class="checkbox checkbox-primary checkbox-sm" />
          <span class="text-xs font-semibold">{{ $t('subs.modal.deleteFiles') }}</span>
        </label>
        <div class="flex flex-wrap gap-2 justify-end">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="deleteModalOpen = false">{{ $t('common.cancel') }}</button>
          <button type="button" class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white" @click="confirmSingleDelete">{{ $t('subs.modal.confirmDelete') }}</button>
        </div>
      </div>
      <div class="modal-backdrop" @click="deleteModalOpen = false"></div>
    </dialog>

    <SubscriptionsBatchDeleteModal
      :open="batchDeleteModalOpen"
      :count="batchDeleteSelected.size"
      :delete-files="batchDeleteFilesChecked"
      @close="batchDeleteModalOpen = false"
      @update:delete-files="val => { batchDeleteFilesChecked = val }"
      @confirm="confirmBatchDeleteWithFiles"
    />

    <SubscriptionsTaskCenter
      :task-center="taskCenter"
      @toggle-minimize="taskCenter.minimized = !taskCenter.minimized"
      @close="taskCenter.active = false"
    />
  </div>
</template>
