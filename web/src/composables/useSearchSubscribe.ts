import { ref, computed, type Ref, type ComputedRef } from 'vue'
import request from '../utils/request'
import type { ReviewRelease } from '../components/SubscriptionReviewDialog.vue'
import type { SearchTorrentItem as TorrentItem } from '../components/search/SearchResultList.vue'
import type { SearchSubgroupInfo as SubgroupInfo } from '../components/search/SearchGroupModal.vue'
import { evaluateSubgroupSubmission, resolveMikanSelectionPayload } from '../utils/subscriptionRules'

export interface UseSearchSubscribeOptions {
  t: (key: string, params?: Record<string, unknown>) => string
  filteredResults: ComputedRef<TorrentItem[]>
  defaultSubgroups: Ref<string[]>
  batchProcessing?: Ref<boolean>
}

export function useSearchSubscribe(opts: UseSearchSubscribeOptions): {
  subscribed: Ref<Set<string>>
  subscribedIdMap: Ref<Map<string, number>>
  directDownloading: Ref<Record<string, boolean>>
  batchMode: Ref<boolean>
  selectedItems: Ref<TorrentItem[]>
  batchProcessing: Ref<boolean>
  reviewItems: Ref<TorrentItem[]>
  showGroupModal: Ref<boolean>
  groupSubmitting: Ref<boolean>
  selectedItem: Ref<TorrentItem | null>
  subgroups: Ref<SubgroupInfo[]>
  subgroupSearch: Ref<string>
  groupLoading: Ref<boolean>
  groupError: Ref<string>
  selectedModalSubgroups: Ref<Set<string>>
  searchSubgroupPromptMode: Ref<'missing_default' | 'no_selection' | null>
  highlightSearchGroups: Ref<boolean>
  filteredSubgroups: ComputedRef<SubgroupInfo[]>
  visibleDownloads: ComputedRef<TorrentItem[]>
  allVisibleSelected: ComputedRef<boolean>
  loadSubscribedList: () => Promise<void>
  findSubscribedId: (item: TorrentItem) => number | undefined
  getItemKey: (item: TorrentItem) => string
  canDownload: (item: TorrentItem) => boolean
  directDownload: (item: TorrentItem) => Promise<void>
  isItemSelected: (item: TorrentItem) => boolean
  toggleItemSelection: (item: TorrentItem) => void
  toggleSelectAll: () => void
  exitBatchMode: () => void
  submitBatch: (operation: 'download' | 'subscribe') => Promise<void>
  markReviewedItems: (items: ReviewRelease[], createdId?: number) => void
  closeGroups: () => void
  toggleModalSubgroup: (name: string) => void
  focusSearchSubgroupList: () => void
  openSubscribe: (item: TorrentItem) => Promise<void>
  saveSubscription: (item: TorrentItem, rssUrl: string, subgroupName?: string, allowedSubgroups?: string[]) => Promise<void>
  subscribe: (
    item: TorrentItem,
    rssUrl: string,
    subgroupName?: string,
    allowedSubgroups?: string[],
    usedDefaultGroups?: string[]
  ) => Promise<void>
  confirmGroupSubscribe: (options?: { allowUnrestricted?: boolean }) => Promise<void>
  cleanup: () => void
} {
  const { t, filteredResults, defaultSubgroups } = opts

  const subscribed = ref<Set<string>>(new Set())
  const subscribedIdMap = ref<Map<string, number>>(new Map())
  const directDownloading = ref<Record<string, boolean>>({})
  const batchMode = ref(false)
  const selectedItems = ref<TorrentItem[]>([])
  const batchProcessing = opts.batchProcessing ?? ref(false)
  const reviewItems = ref<TorrentItem[]>([])
  const showGroupModal = ref(false)
  const groupSubmitting = ref(false)
  const selectedItem = ref<TorrentItem | null>(null)
  const subgroups = ref<SubgroupInfo[]>([])
  const subgroupSearch = ref('')
  const groupLoading = ref(false)
  const groupError = ref('')
  const selectedModalSubgroups = ref<Set<string>>(new Set())
  const searchSubgroupPromptMode = ref<'missing_default' | 'no_selection' | null>(null)
  const highlightSearchGroups = ref(false)

  let activeView = true
  let groupRequest: AbortController | undefined

  const normalizeSubKey = (value?: string) => (value || '').trim().toLowerCase()

  function registerSubscribedId(id: unknown, keys: Array<string | undefined>) {
    if (typeof id !== 'number' || id <= 0) return
    const next = new Map(subscribedIdMap.value)
    for (const key of keys) {
      const clean = normalizeSubKey(key)
      if (clean) next.set(clean, id)
    }
    subscribedIdMap.value = next
  }

  function findSubscribedId(item: TorrentItem): number | undefined {
    return (
      subscribedIdMap.value.get(normalizeSubKey(item.bangumi_id)) ??
      subscribedIdMap.value.get(normalizeSubKey(item.title))
    )
  }

  async function loadSubscribedList() {
    try {
      const { data } = await request.get('/subscriptions')
      if (Array.isArray(data)) {
        subscribed.value = new Set(data.map((s: any) => s.title_cn))
        for (const s of data) {
          registerSubscribedId(s?.id, [s?.mikan_id, s?.bangumi_id, s?.metadata_id, s?.title_cn])
        }
      }
    } catch (e: any) {
      console.warn('Failed to load subscriptions:', e)
      window.showToast?.(e?.response?.data?.error || t('search.subscriptionsLoadFailed'), 'info')
    }
  }

  const filteredSubgroups = computed(() => {
    if (!subgroupSearch.value.trim()) return subgroups.value
    const kw = subgroupSearch.value.toLowerCase()
    return subgroups.value.filter(g => g.name.toLowerCase().includes(kw))
  })

  function getItemKey(item: TorrentItem): string {
    return item.info_hash || item.magnet || item.url || item.title
  }

  function canDownload(item: TorrentItem) {
    return Boolean(item.magnet || (item.url && (!item.url.includes('/Home/Bangumi/') || item.info_hash)))
  }

  function queueDownload(item: TorrentItem) {
    return request.post('/downloads', {
      title: item.title,
      url: item.url,
      magnet: item.magnet,
      info_hash: item.info_hash,
    })
  }

  async function directDownload(item: TorrentItem) {
    const key = getItemKey(item)
    if (!canDownload(item) || directDownloading.value[key]) return
    directDownloading.value[key] = true
    try {
      await queueDownload(item)
      window.showToast?.(t('search.action.downloadDirectSuccess'), 'success')
    } catch (e: any) {
      window.showToast?.(
        t('search.action.downloadDirectFailed', { error: e.response?.data?.error || e.message }),
        'error'
      )
    } finally {
      directDownloading.value[key] = false
    }
  }

  function isItemSelected(item: TorrentItem): boolean {
    const key = getItemKey(item)
    return selectedItems.value.some(i => getItemKey(i) === key)
  }

  function toggleItemSelection(item: TorrentItem) {
    const key = getItemKey(item)
    if (batchProcessing.value || !canDownload(item)) return
    const idx = selectedItems.value.findIndex(i => getItemKey(i) === key)
    if (idx >= 0) selectedItems.value.splice(idx, 1)
    else selectedItems.value.push(item)
  }

  const visibleDownloads = computed(() => filteredResults.value.filter(canDownload))
  const allVisibleSelected = computed(
    () => visibleDownloads.value.length > 0 && visibleDownloads.value.every(isItemSelected)
  )

  function toggleSelectAll() {
    if (batchProcessing.value) return
    const selected = new Map(selectedItems.value.map(item => [getItemKey(item), item]))
    const remove = allVisibleSelected.value
    for (const item of visibleDownloads.value) {
      if (remove) selected.delete(getItemKey(item))
      else selected.set(getItemKey(item), item)
    }
    selectedItems.value = [...selected.values()]
  }

  function exitBatchMode() {
    if (batchProcessing.value) return
    batchMode.value = false
    selectedItems.value = []
  }

  async function submitBatch(operation: 'download' | 'subscribe') {
    if (batchProcessing.value || !selectedItems.value.length) return
    const items = [...selectedItems.value]
    if (operation === 'subscribe') {
      reviewItems.value = items
      return
    }
    const failed: TorrentItem[] = []
    batchProcessing.value = true
    for (const item of items) {
      if (!activeView) break
      try {
        await queueDownload(item)
      } catch {
        failed.push(item)
      }
    }
    batchProcessing.value = false
    if (!activeView) return
    if (failed.length) {
      selectedItems.value = failed
      window.showToast?.(
        t('search.action.batchIncomplete', { succeeded: items.length - failed.length, failed: failed.length }),
        'error'
      )
    } else {
      window.showToast?.(t('search.action.batchDownloadSuccess', { count: items.length }), 'success')
      exitBatchMode()
    }
  }

  function markReviewedItems(items: ReviewRelease[], createdId?: number) {
    const accepted = new Set(items.map(item => item.title))
    for (const title of accepted) subscribed.value.add(title)
    registerSubscribedId(
      createdId,
      items.flatMap(item => [item.bangumi_id, item.title])
    )
    selectedItems.value = selectedItems.value.filter(item => !accepted.has(item.title))
    if (batchMode.value && !selectedItems.value.length) exitBatchMode()
  }

  function closeGroups() {
    groupRequest?.abort()
    showGroupModal.value = false
    selectedModalSubgroups.value = new Set()
    searchSubgroupPromptMode.value = null
    highlightSearchGroups.value = false
  }

  function toggleModalSubgroup(name: string) {
    const next = new Set(selectedModalSubgroups.value)
    if (next.has(name)) next.delete(name)
    else next.add(name)
    selectedModalSubgroups.value = next
  }

  function focusSearchSubgroupList() {
    searchSubgroupPromptMode.value = null
    highlightSearchGroups.value = true
  }

  async function openSubscribe(item: TorrentItem) {
    if (groupSubmitting.value) return
    closeGroups()
    const isMikanSource = (item.source || '').trim().toLowerCase() === 'mikan'
    if (!item.bangumi_id || !isMikanSource) {
      reviewItems.value = [item]
      return
    }
    const current = new AbortController()
    groupRequest = current
    selectedItem.value = item
    subgroups.value = []
    selectedModalSubgroups.value = new Set()
    subgroupSearch.value = ''
    groupError.value = ''
    showGroupModal.value = true
    groupLoading.value = true
    try {
      const { data } = await request.get('/mikan/groups', {
        params: { mikan_id: item.bangumi_id },
        timeout: 15000,
        signal: current.signal,
      })
      if (!current.signal.aborted) subgroups.value = data || []
    } catch (e: any) {
      if (!current.signal.aborted) {
        const status = e?.response?.status
        const serverError = typeof e?.response?.data?.error === 'string' ? e.response.data.error.trim() : ''
        if (status === 404) {
          groupError.value = serverError || t('schedule.modal.groupsNotFound')
        } else if (e?.code === 'ECONNABORTED') {
          groupError.value = t('schedule.error.timeout')
        } else {
          groupError.value = serverError || t('schedule.modal.groupsFailed')
        }
      }
    } finally {
      if (groupRequest === current) groupLoading.value = false
    }
  }

  async function saveSubscription(
    item: TorrentItem,
    rssUrl: string,
    subgroupName?: string,
    allowedSubgroups?: string[]
  ) {
    const { data } = await request.post<{ id?: number }>('/subscriptions', {
      title_cn: item.title,
      bangumi_id: item.source === 'Mikan' ? undefined : item.bangumi_id,
      mikan_id: item.source === 'Mikan' ? item.bangumi_id : undefined,
      rss_url: rssUrl || undefined,
      subgroup_name: subgroupName || undefined,
      subgroup_names: allowedSubgroups?.length ? allowedSubgroups : undefined,
      allowed_subgroups: allowedSubgroups?.length ? allowedSubgroups : undefined,
      filter_json: JSON.stringify({ source_url: item.url }),
      cover_url: item.cover_url || '',
    })
    subscribed.value.add(item.title)
    registerSubscribedId(data?.id, [item.bangumi_id, item.title])
  }

  async function subscribe(
    item: TorrentItem,
    rssUrl: string,
    subgroupName?: string,
    allowedSubgroups?: string[],
    usedDefaultGroups?: string[]
  ) {
    if (groupSubmitting.value) return
    groupSubmitting.value = true
    try {
      await saveSubscription(item, rssUrl, subgroupName, allowedSubgroups)
      window.showToast?.(
        usedDefaultGroups?.length
          ? t('schedule.modal.subscribeSuccessDefault', { title: item.title, groups: usedDefaultGroups.join('、') })
          : t('search.subscribed', { title: item.title }),
        'success'
      )
      closeGroups()
    } catch (e: any) {
      window.showToast?.(t('search.subscribeFailed', { error: e.response?.data?.error || e.message }), 'error')
    } finally {
      groupSubmitting.value = false
    }
  }

  async function confirmGroupSubscribe(options?: { allowUnrestricted?: boolean }) {
    if (!selectedItem.value) return
    const decision = evaluateSubgroupSubmission({
      selectedNames: Array.from(selectedModalSubgroups.value),
      defaultSubgroups: defaultSubgroups.value,
      availableGroups: subgroups.value,
      hasLiveGroupList: subgroups.value.length > 0,
      allowUnrestricted: options?.allowUnrestricted,
    })
    if (decision.action !== 'submit') {
      searchSubgroupPromptMode.value = decision.action === 'prompt_missing_default' ? 'missing_default' : 'no_selection'
      return
    }
    searchSubgroupPromptMode.value = null
    const payload = resolveMikanSelectionPayload(subgroups.value, decision.groups)
    await subscribe(
      selectedItem.value,
      payload.rss_url || '',
      payload.subgroup_name,
      payload.allowed_subgroups,
      decision.usedDefaults ? decision.groups : undefined
    )
  }

  function cleanup() {
    activeView = false
    groupRequest?.abort()
  }

  return {
    subscribed,
    subscribedIdMap,
    directDownloading,
    batchMode,
    selectedItems,
    batchProcessing,
    reviewItems,
    showGroupModal,
    groupSubmitting,
    selectedItem,
    subgroups,
    subgroupSearch,
    groupLoading,
    groupError,
    selectedModalSubgroups,
    searchSubgroupPromptMode,
    highlightSearchGroups,
    filteredSubgroups,
    visibleDownloads,
    allVisibleSelected,
    loadSubscribedList,
    findSubscribedId,
    getItemKey,
    canDownload,
    directDownload,
    isItemSelected,
    toggleItemSelection,
    toggleSelectAll,
    exitBatchMode,
    submitBatch,
    markReviewedItems,
    closeGroups,
    toggleModalSubgroup,
    focusSearchSubgroupList,
    openSubscribe,
    saveSubscription,
    subscribe,
    confirmGroupSubscribe,
    cleanup,
  }
}
