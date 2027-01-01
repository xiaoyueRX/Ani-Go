import { ref, computed, nextTick, type Ref, type ComputedRef } from 'vue'
import { listEntry, listView, type ListFilter, type ListSort } from '../utils/subscriptionListHistory'
import { extractETag, getViewCache, setViewCache } from '../utils/viewCache'
import request from '../utils/request'

export interface SubscriptionItem {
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

export interface UseSubscriptionsDataOptions {
  t: (key: string, params?: Record<string, unknown>) => string
  isClosed: () => boolean
}

export function useSubscriptionsData(opts: UseSubscriptionsDataOptions): {
  subs: Ref<SubscriptionItem[]>
  deletedSubs: Ref<SubscriptionItem[]>
  loading: Ref<boolean>
  deletedLoading: Ref<boolean>
  deletedError: Ref<string>
  error: Ref<string>
  filterText: Ref<string>
  filterType: Ref<ListFilter>
  sortBy: Ref<ListSort>
  viewMode: Ref<'grid' | 'list'>
  setViewMode: (mode: 'grid' | 'list') => void
  statusTabs: ComputedRef<{ key: ListFilter; label: string; count: number }[]>
  filteredSubs: ComputedRef<SubscriptionItem[]>
  entry: string | undefined
  previousEntry: unknown
  session: string | null
  saved: ReturnType<typeof listView>
  proxyImage: (url: string | undefined) => string
  fetchSubscriptions: () => Promise<void>
  fetchDeletedSubscriptions: () => Promise<void>
  restoreScroll: (ready: Promise<unknown>) => Promise<void>
} {
  const { t, isClosed } = opts

  const cachedActiveSubs = getViewCache<SubscriptionItem[]>('subscriptions:active')
  const subs = ref<SubscriptionItem[]>(cachedActiveSubs?.data ?? [])
  const loading = ref(!cachedActiveSubs)
  let subsEtag = cachedActiveSubs?.etag
  const error = ref('')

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

  async function restoreScroll(ready: Promise<unknown>) {
    await ready
    await nextTick()
    if (window.history.state?.subscriptionListEntry !== entry || localStorage.getItem('token') !== session) return
    if (
      saved &&
      (error.value ||
        filterText.value !== saved.search ||
        filterType.value !== saved.filter ||
        sortBy.value !== saved.sort)
    ) {
      return
    }
    window.scrollTo({ top: saved?.y ?? 0, behavior: 'instant' })
    if (!saved?.card) return
    const bounds = document.querySelector(`[data-subscription-id="${saved.card.id}"]`)?.getBoundingClientRect()
    if (bounds && (bounds.bottom <= 0 || bounds.top >= window.innerHeight)) {
      window.scrollBy({ top: bounds.top - saved.card.top, behavior: 'instant' })
    }
  }

  const deletedSubs = ref<SubscriptionItem[]>([])
  const deletedLoading = ref(false)
  const deletedError = ref('')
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
      list = list.filter(
        s =>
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
          } while (requested && !isClosed() && !document.hidden)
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
      const msg = e.response?.data?.error || t('subs.error.load')
      if (subs.value.length === 0) {
        error.value = msg
      } else {
        window.showToast?.(msg, 'error')
      }
    } finally {
      loading.value = false
    }
  })

  const fetchDeletedSubscriptions = coalesceRefresh(async () => {
    deletedLoading.value = true
    deletedError.value = ''
    try {
      const { data } = await request.get('/subscriptions?deleted=true')
      deletedSubs.value = data || []
    } catch (e: any) {
      const msg = e?.response?.data?.error || t('subs.recycle.loadFailed')
      deletedError.value = msg
      console.error('Failed to load recycle bin:', e)
      window.showToast?.(msg, 'error')
    } finally {
      deletedLoading.value = false
    }
  })

  return {
    subs,
    deletedSubs,
    loading,
    deletedLoading,
    deletedError,
    error,
    filterText,
    filterType,
    sortBy,
    viewMode,
    setViewMode,
    statusTabs,
    filteredSubs,
    entry,
    previousEntry,
    session,
    saved,
    proxyImage,
    fetchSubscriptions,
    fetchDeletedSubscriptions,
    restoreScroll,
  }
}
