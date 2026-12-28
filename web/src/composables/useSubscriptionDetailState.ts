import { computed, ref, type ComputedRef, type Ref } from 'vue'
import request from '../utils/request'
import { summarizeRules } from '../utils/subscriptionRules'
import type { Episode, Subscription } from './useSubscriptionDetailActions'

export type EpFilterStatus = 'all' | 'needs_review' | 'downloading' | 'organized' | 'failed'

export interface UseSubscriptionDetailStateOptions {
  id: number
  t: (key: string, params?: Record<string, unknown>) => string
  sub: Ref<Subscription | null>
  episodes: Ref<Episode[]>
  loading: Ref<boolean>
  error: Ref<string>
  showEdit: Ref<boolean>
  updatingEps: Ref<Set<number>>
  selectedEpisodes: Ref<Set<number>>
  showBulkActions: Ref<boolean>
  bulkActionLoading: Ref<boolean>
}

export function useSubscriptionDetailState(opts: UseSubscriptionDetailStateOptions): {
  proxyImage: (url?: string) => string
  episodeLabel: (ep: Episode) => string
  clearSelection: () => void
  fetchDetail: () => Promise<void>
  markDetailSaved: () => void
  invalidateDetailRead: () => void
  activeRuleBadges: ComputedRef<ReturnType<typeof summarizeRules>>
  progress: ComputedRef<number | null>
  epStatusFilter: Ref<EpFilterStatus>
  epSearchQuery: Ref<string>
  epFilterCounts: ComputedRef<Record<EpFilterStatus, number>>
  filteredEpisodes: ComputedRef<Episode[]>
  groupedEpisodes: ComputedRef<[string, Episode[]][]>
  toggleEpisodeSelect: (epId: number) => void
  toggleSelectAll: (groupEps: Episode[]) => void
  refreshVisibleDetail: () => void
} {
  const {
    id,
    t,
    sub,
    episodes,
    loading,
    error,
    showEdit,
    updatingEps,
    selectedEpisodes,
    showBulkActions,
    bulkActionLoading,
  } = opts

  let detailRead = 0

  function proxyImage(url: string | undefined): string {
    if (!url) return ''
    if (url.includes('api/proxy/image')) return url
    let target = url
    if (url.startsWith('//')) target = 'https:' + url
    return `/api/proxy/image?url=${encodeURIComponent(target)}`
  }

  function episodeLabel(ep: Episode): string {
    if (
      ep.number === 0
      && ['movie', 'film', '剧场版', '劇場版'].includes(sub.value?.anime_type?.trim().toLowerCase() ?? '')
    ) {
      return t('detail.logs.unnumbered')
    }
    const season = ep.season === 0 || ep.season > 1 ? `S${ep.season}` : ''
    return `${season}E${ep.number}`
  }

  function clearSelection() {
    selectedEpisodes.value.clear()
    showBulkActions.value = false
  }

  function markDetailSaved() {
    ++detailRead
    loading.value = false
  }

  function invalidateDetailRead() {
    ++detailRead
  }

  async function fetchDetail() {
    const sequence = ++detailRead
    loading.value = true
    try {
      const { data } = await request.get(`/subscriptions/${id}`)
      if (sequence !== detailRead) return
      error.value = ''
      sub.value = data.subscription
      episodes.value = data.episodes || []
      const visible = new Set(episodes.value.map(ep => ep.id))
      selectedEpisodes.value = new Set([...selectedEpisodes.value].filter(epId => visible.has(epId)))
      showBulkActions.value = selectedEpisodes.value.size > 0
    } catch (e: any) {
      if (sequence !== detailRead) return
      error.value = e.response?.data?.error || t('detail.error.load')
      if ([401, 403, 404].includes(e.response?.status)) {
        sub.value = null
        episodes.value = []
        clearSelection()
      }
    } finally {
      if (sequence === detailRead) loading.value = false
    }
  }

  const activeRuleBadges = computed(() => (sub.value ? summarizeRules(sub.value) : []))
  const progress = computed(() => {
    if (!sub.value || sub.value.total_episodes <= 0) return null
    return Math.min(100, (sub.value.current_episodes / sub.value.total_episodes) * 100)
  })

  const epStatusFilter = ref<EpFilterStatus>('all')
  const epSearchQuery = ref('')

  const epFilterCounts = computed(() => {
    const counts: Record<EpFilterStatus, number> = {
      all: episodes.value.length,
      needs_review: 0,
      downloading: 0,
      organized: 0,
      failed: 0,
    }
    for (const ep of episodes.value) {
      if (ep.status === 'needs_review') counts.needs_review++
      else if (ep.status === 'failed') counts.failed++
      else if (ep.status === 'organized' || ep.status === 'completed') counts.organized++
      else counts.downloading++
    }
    return counts
  })

  const filteredEpisodes = computed(() => {
    let list = episodes.value
    if (epStatusFilter.value === 'needs_review') list = list.filter(ep => ep.status === 'needs_review')
    else if (epStatusFilter.value === 'failed') list = list.filter(ep => ep.status === 'failed')
    else if (epStatusFilter.value === 'organized') list = list.filter(ep => ep.status === 'organized' || ep.status === 'completed')
    else if (epStatusFilter.value === 'downloading') list = list.filter(ep => !['needs_review', 'failed', 'organized', 'completed'].includes(ep.status))
    const q = epSearchQuery.value.trim().toLowerCase()
    if (q) {
      list = list.filter(ep =>
        (ep.original_name || '').toLowerCase().includes(q)
        || (ep.title || '').toLowerCase().includes(q)
        || (ep.group_name || '').toLowerCase().includes(q)
        || episodeLabel(ep).toLowerCase().includes(q),
      )
    }
    return list
  })

  const groupedEpisodes = computed<[string, Episode[]][]>(() => {
    const groups: Record<string, Episode[]> = {}
    for (const ep of filteredEpisodes.value) {
      const key = ep.group_name || t('detail.logs.ungrouped')
      if (!groups[key]) groups[key] = []
      groups[key].push(ep)
    }
    return Object.entries(groups).sort(([a], [b]) => {
      if (a === t('detail.logs.ungrouped')) return 1
      if (b === t('detail.logs.ungrouped')) return -1
      return a.localeCompare(b)
    })
  })

  function toggleEpisodeSelect(epId: number) {
    if (bulkActionLoading.value) return
    if (selectedEpisodes.value.has(epId)) selectedEpisodes.value.delete(epId)
    else selectedEpisodes.value.add(epId)
    showBulkActions.value = selectedEpisodes.value.size > 0
  }

  function toggleSelectAll(groupEps: Episode[]) {
    if (bulkActionLoading.value) return
    const allSelected = groupEps.every(ep => selectedEpisodes.value.has(ep.id))
    if (allSelected) groupEps.forEach(ep => selectedEpisodes.value.delete(ep.id))
    else groupEps.forEach(ep => selectedEpisodes.value.add(ep.id))
    showBulkActions.value = selectedEpisodes.value.size > 0
  }

  function refreshVisibleDetail() {
    if (!document.hidden && !loading.value && !showEdit.value && !bulkActionLoading.value && !updatingEps.value.size) {
      void fetchDetail()
    }
  }

  return {
    proxyImage,
    episodeLabel,
    clearSelection,
    fetchDetail,
    markDetailSaved,
    invalidateDetailRead,
    activeRuleBadges,
    progress,
    epStatusFilter,
    epSearchQuery,
    epFilterCounts,
    filteredEpisodes,
    groupedEpisodes,
    toggleEpisodeSelect,
    toggleSelectAll,
    refreshVisibleDetail,
  }
}
