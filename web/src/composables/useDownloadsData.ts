import { ref, computed } from 'vue'
import request from '../utils/request'
import { isDownloaderUnavailableError } from './useDownloadsPolling'
import { type DownloadFilterTab } from '../components/downloads/DownloadFilterToolbar.vue'
import {
  groupDownloadsByAnime,
  sortDownloadTasks,
  type DownloadSortKey,
  type DownloadTask,
} from '../utils/downloadFormat'

export function useDownloadsData(t: (key: string) => string) {
  const tasks = ref<DownloadTask[]>([])
  const loading = ref(true)
  const error = ref('')
  const errorStatus = ref<number | null>(null)
  const errorCode = ref('')
  const searchQuery = ref('')
  const currentFilter = ref<DownloadFilterTab>('all')
  const unimportedOnly = ref(false)
  const sortBy = ref<DownloadSortKey>('active')
  const expandedGroups = ref<Record<string, boolean>>({})

  const activeReads = ref(0)
  let nextRequest = 0
  let lastApplied = 0

  const isDownloaderUnconfigured = computed(() =>
    isDownloaderUnavailableError(error.value, errorStatus.value, errorCode.value)
  )

  const hasActiveFilter = computed(() =>
    Boolean(searchQuery.value || currentFilter.value !== 'all' || unimportedOnly.value)
  )

  async function fetchDownloads() {
    const order = ++nextRequest
    activeReads.value++
    try {
      const { data } = await request.get('/downloads')
      if (order < lastApplied) return
      error.value = ''
      errorStatus.value = null
      errorCode.value = ''
      tasks.value = Array.isArray(data) ? data : []
    } catch (e: any) {
      if (order < lastApplied) return
      errorStatus.value = typeof e?.response?.status === 'number' ? e.response.status : null
      errorCode.value = String(e?.response?.data?.code || e?.code || '')
      error.value = e.response?.data?.error || t('downloads.action.loadFailed')
    } finally {
      activeReads.value--
      lastApplied = Math.max(lastApplied, order)
      loading.value = false
    }
  }

  const totalSpeedDown = computed(() => tasks.value.reduce((acc, cur) => acc + (cur.speed_down || 0), 0))
  const totalSpeedUp = computed(() => tasks.value.reduce((acc, cur) => acc + (cur.speed_up || 0), 0))
  const downloadingCount = computed(() => tasks.value.filter(t => t.display_status === 'downloading').length)
  const seedingCount = computed(() => tasks.value.filter(t => t.display_status === 'seeding').length)
  const completedCount = computed(() => tasks.value.filter(t => t.complete).length)
  const pausedCount = computed(() => tasks.value.filter(t => t.display_status === 'paused').length)

  const filteredTasks = computed(() => {
    let list = tasks.value
    if (currentFilter.value !== 'all') {
      list = currentFilter.value === 'completed'
        ? list.filter(t => t.complete)
        : list.filter(t => t.display_status === currentFilter.value)
    }
    if (unimportedOnly.value) {
      list = list.filter(t => t.pipeline_status !== 'imported')
    }
    if (searchQuery.value.trim()) {
      const q = searchQuery.value.trim().toLowerCase()
      list = list.filter(t =>
        t.name.toLowerCase().includes(q) ||
        t.hash.toLowerCase().includes(q) ||
        (t.anime_title && t.anime_title.toLowerCase().includes(q)) ||
        (t.release_group && t.release_group.toLowerCase().includes(q)) ||
        (t.save_path && t.save_path.toLowerCase().includes(q))
      )
    }
    return sortDownloadTasks(list, sortBy.value)
  })

  const groupedDownloads = computed(() => groupDownloadsByAnime(filteredTasks.value, sortBy.value))

  function toggleGroup(key: string) {
    const group = groupedDownloads.value.find(g => g.key === key)
    const current = Object.prototype.hasOwnProperty.call(expandedGroups.value, key)
      ? expandedGroups.value[key]
      : (group ? group.defaultExpanded : true)
    expandedGroups.value = { ...expandedGroups.value, [key]: !current }
  }

  return {
    tasks,
    loading,
    error,
    searchQuery,
    currentFilter,
    unimportedOnly,
    sortBy,
    expandedGroups,
    activeReads,
    isDownloaderUnconfigured,
    hasActiveFilter,
    fetchDownloads,
    totalSpeedDown,
    totalSpeedUp,
    downloadingCount,
    seedingCount,
    completedCount,
    pausedCount,
    filteredTasks,
    groupedDownloads,
    toggleGroup,
  }
}
