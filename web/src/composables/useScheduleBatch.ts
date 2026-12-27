import { ref, computed, type Ref } from 'vue'
import request from '../utils/request'

export interface BatchTorrentItem {
  title: string
  url: string
  source: string
  bangumi_id: string
  info_hash: string
  cover_url: string
  total_episodes?: number
  is_finished?: boolean
}

export interface BatchWeekDay<T extends BatchTorrentItem = BatchTorrentItem> {
  day_of_week: number
  label: string
  items: T[]
}

export interface UseScheduleBatchOptions<T extends BatchTorrentItem> {
  weekDays: Ref<BatchWeekDay<T>[]>
  defaultSubgroups: Ref<string[]>
  saveDefaultSubgroups: (names: string[]) => Promise<string[]>
  t: (key: string, params?: Record<string, any>) => string
  onRefresh: () => Promise<void>
}

export const MAX_BATCH_SUBSCRIBE = 20

export function useScheduleBatch<T extends BatchTorrentItem = BatchTorrentItem>(options: UseScheduleBatchOptions<T>) {
  const { weekDays, defaultSubgroups, saveDefaultSubgroups, t, onRefresh } = options

  const batchMode = ref(false)
  const selectedItems = ref<Set<string>>(new Set())
  const subgroupPickerOpen = ref(false)
  const subgroupPickerItem = ref<T | null>(null)
  const selectedSubgroups = ref<Map<string, string[]>>(new Map())
  const currentSubgroupSet = ref<Set<string>>(new Set())
  const customSubgroupInput = ref('')
  const defaultSubgroupPickerOpen = ref(false)
  const batchResultModal = ref(false)
  const batchResult = ref<{ success: { title: string; id: number }[]; failed: { title: string; error: string }[] }>({
    success: [],
    failed: [],
  })
  const batchSubmitting = ref(false)

  const selectedCount = computed(() => selectedItems.value.size)

  function toggleSelect(item: T) {
    const id = item.title
    const newSet = new Set(selectedItems.value)
    if (newSet.has(id)) {
      newSet.delete(id)
      const newMap = new Map(selectedSubgroups.value)
      newMap.delete(id)
      selectedSubgroups.value = newMap
      selectedItems.value = newSet
      return
    }
    if (newSet.size >= MAX_BATCH_SUBSCRIBE) return
    if (defaultSubgroups.value.length > 0) {
      newSet.add(id)
      selectedItems.value = newSet
      const newMap = new Map(selectedSubgroups.value)
      newMap.set(id, [...defaultSubgroups.value])
      selectedSubgroups.value = newMap
      return
    }
    subgroupPickerItem.value = item
    currentSubgroupSet.value = new Set()
    subgroupPickerOpen.value = true
  }

  function confirmSubgroupPicker() {
    if (!subgroupPickerItem.value) return
    const id = subgroupPickerItem.value.title
    const newSet = new Set(selectedItems.value)
    newSet.add(id)
    selectedItems.value = newSet
    const newMap = new Map(selectedSubgroups.value)
    newMap.set(id, [...currentSubgroupSet.value])
    selectedSubgroups.value = newMap
    subgroupPickerOpen.value = false
    subgroupPickerItem.value = null
  }

  function cancelSubgroupPicker() {
    subgroupPickerOpen.value = false
    subgroupPickerItem.value = null
    currentSubgroupSet.value = new Set()
  }

  async function confirmDefaultSubgroups() {
    await saveDefaultSubgroups([...currentSubgroupSet.value])
    defaultSubgroupPickerOpen.value = false
  }

  function skipDefaultSubgroups() {
    defaultSubgroupPickerOpen.value = false
  }

  function toggleSubgroup(name: string) {
    const newSet = new Set(currentSubgroupSet.value)
    if (newSet.has(name)) newSet.delete(name)
    else newSet.add(name)
    currentSubgroupSet.value = newSet
  }

  function addCustomSubgroup() {
    const val = customSubgroupInput.value.trim()
    if (!val || val.length > 20 || currentSubgroupSet.value.has(val)) return
    const newSet = new Set(currentSubgroupSet.value)
    newSet.add(val)
    currentSubgroupSet.value = newSet
    customSubgroupInput.value = ''
  }

  function isSelected(item: T): boolean {
    return selectedItems.value.has(item.title)
  }

  function enterBatchMode() {
    batchMode.value = true
    selectedItems.value = new Set()
    selectedSubgroups.value = new Map()
    currentSubgroupSet.value = new Set(defaultSubgroups.value)
    customSubgroupInput.value = ''
    defaultSubgroupPickerOpen.value = true
  }

  function exitBatchMode() {
    batchMode.value = false
    selectedItems.value = new Set()
    selectedSubgroups.value = new Map()
  }

  async function confirmBatchSubscribe() {
    if (selectedItems.value.size === 0) return
    const allItems: { item: T; title: string; bangumi_id: string; cover_url: string; subgroups: string[] }[] = []
    for (const day of weekDays.value) {
      for (const item of day.items) {
        if (selectedItems.value.has(item.title)) {
          allItems.push({
            item,
            title: item.title,
            bangumi_id: item.bangumi_id,
            cover_url: item.cover_url || '',
            subgroups: selectedSubgroups.value.get(item.title) || [],
          })
        }
      }
    }
    if (allItems.length > MAX_BATCH_SUBSCRIBE) {
      batchResult.value = {
        success: [],
        failed: [{ title: t('schedule.batchMaxLimit', { max: MAX_BATCH_SUBSCRIBE }), error: '' }],
      }
      batchResultModal.value = true
      return
    }
    batchSubmitting.value = true
    try {
      const payload = {
        items: allItems.map(i => ({
          title_cn: i.title,
          bangumi_id: i.bangumi_id,
          mikan_id: i.item.source === 'Mikan' ? i.bangumi_id : undefined,
          metadata_id: i.item.source === 'BGM.tv' ? i.bangumi_id : undefined,
          metadata_provider: i.item.source === 'BGM.tv' ? 'BGM.tv' : undefined,
          cover_url: i.cover_url,
          subgroups: i.subgroups,
          total_episodes: i.item.total_episodes || 0,
          is_finished: i.item.is_finished || false,
        })),
      }
      const { data } = await request.post('/subscriptions/batch', payload, { timeout: 30000 })
      batchResult.value = data
      await onRefresh()
      batchMode.value = false
      selectedItems.value = new Set()
      batchResultModal.value = true
    } catch (e: any) {
      batchResult.value = {
        success: [],
        failed: [{ title: t('schedule.batchFailed'), error: e.response?.data?.error || e.message }],
      }
      batchResultModal.value = true
    } finally {
      batchSubmitting.value = false
    }
  }

  return {
    batchMode,
    selectedItems,
    selectedCount,
    subgroupPickerOpen,
    subgroupPickerItem,
    selectedSubgroups,
    currentSubgroupSet,
    customSubgroupInput,
    defaultSubgroupPickerOpen,
    batchResultModal,
    batchResult,
    batchSubmitting,
    toggleSelect,
    confirmSubgroupPicker,
    cancelSubgroupPicker,
    confirmDefaultSubgroups,
    skipDefaultSubgroups,
    toggleSubgroup,
    addCustomSubgroup,
    isSelected,
    enterBatchMode,
    exitBatchMode,
    confirmBatchSubscribe,
  }
}
