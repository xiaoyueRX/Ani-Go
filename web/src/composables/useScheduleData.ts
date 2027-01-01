import { ref, computed, type Ref } from 'vue'
import request from '../utils/request'
import { extractETag, getViewCache, setViewCache } from '../utils/viewCache'

export interface ScheduleTorrentItem {
  title: string
  url: string
  source: string
  bangumi_id: string
  info_hash: string
  cover_url: string
  aired_time?: string
  aired_date?: string
  total_episodes?: number
  is_finished?: boolean
}

export interface ScheduleWeekDay<T extends ScheduleTorrentItem = ScheduleTorrentItem> {
  day_of_week: number
  label: string
  items: T[]
}

export interface UseScheduleDataOptions<T extends ScheduleTorrentItem = ScheduleTorrentItem> {
  t: (key: string, params?: Record<string, any>) => string
  isAuthenticated: Ref<boolean>
  checkAuth: () => Promise<boolean | void>
  hydrateMissingCovers: (days: ScheduleWeekDay<T>[]) => Promise<void> | void
}

const WEEK_ORDER = [1, 2, 3, 4, 5, 6, 7, 8, 9]

function normalizeScheduleDayOfWeek(dow: number): number {
  return dow === 0 ? 7 : dow
}

export function normScheduleKey(v?: string): string {
  return (v || '').trim().toLowerCase()
}

export function useScheduleData<T extends ScheduleTorrentItem = ScheduleTorrentItem>(
  options: UseScheduleDataOptions<T>,
) {
  const { t, isAuthenticated, checkAuth, hydrateMissingCovers } = options

  const weekDays = ref<ScheduleWeekDay<T>[]>([]) as Ref<ScheduleWeekDay<T>[]>
  const subscribedIds = ref<Record<string, boolean | string>>({})
  const loading = ref(true)
  const scheduleSource = ref<'mikan' | 'bangumi' | 'yuc'>('mikan')
  const isYucPluginEnabled = ref(false)
  const error = ref('')
  const fallbackSourceNotice = ref('')
  const activeFallbackSource = ref('')
  const effectiveScheduleSource = computed(() => activeFallbackSource.value || scheduleSource.value)
  const selectedDayFilter = ref<number | 'all'>('all')
  const scheduleSearch = ref('')
  const subStats = ref<Record<number, { downloaded: number; total: number }>>({})
  const subIdByKey = ref<Record<string, number>>({})
  const seasonNotice = ref('')
  const seasonNoticeDetail = ref('')

  const now = new Date()
  const currentYear = now.getFullYear()
  const currentMonth = now.getMonth() + 1
  let currentSeason = 4
  if (currentMonth >= 1 && currentMonth <= 3) currentSeason = 1
  else if (currentMonth >= 4 && currentMonth <= 6) currentSeason = 2
  else if (currentMonth >= 7 && currentMonth <= 9) currentSeason = 3

  const selectedYear = ref(currentYear)
  const selectedSeason = ref(currentSeason)

  const years = computed(() => {
    const arr: number[] = []
    const maxYear = currentSeason === 4 ? currentYear + 1 : currentYear
    for (let y = maxYear; y >= 2000; y--) arr.push(y)
    return arr
  })

  const allSeasons = computed(() => [
    { value: 1, label: t('schedule.seasons.winter') },
    { value: 2, label: t('schedule.seasons.spring') },
    { value: 3, label: t('schedule.seasons.summer') },
    { value: 4, label: t('schedule.seasons.autumn') },
  ])

  const maxSeason = computed(() => (selectedYear.value > currentYear ? 4 : Math.min(currentSeason + 1, 4)))
  const seasons = computed(() => (selectedYear.value < currentYear ? allSeasons.value : allSeasons.value.filter(s => s.value <= maxSeason.value)))

  const dayNames = computed<Record<number, string>>(() => ({
    0: t('schedule.days.sunday'),
    1: t('schedule.days.monday'),
    2: t('schedule.days.tuesday'),
    3: t('schedule.days.wednesday'),
    4: t('schedule.days.thursday'),
    5: t('schedule.days.friday'),
    6: t('schedule.days.saturday'),
    7: t('schedule.days.sunday'),
    8: t('schedule.days.movie'),
    9: t('schedule.days.ova'),
  }))

  const todayWeekday = computed(() => {
    const d = new Date().getDay()
    return d === 0 ? 7 : d
  })

  function seasonLabel(season: number): string {
    const map: Record<number, string> = {
      1: t('schedule.seasons.winter'),
      2: t('schedule.seasons.spring'),
      3: t('schedule.seasons.summer'),
      4: t('schedule.seasons.autumn'),
    }
    return map[Number(season)] || ''
  }

  function registerSubId(id: unknown, keys: Array<string | undefined>) {
    if (typeof id !== 'number' || id <= 0) return
    const next = { ...subIdByKey.value }
    for (const key of keys) {
      const clean = normScheduleKey(key)
      if (clean) next[clean] = id
    }
    subIdByKey.value = next
  }

  async function loadSubscribedMap() {
    if (!isAuthenticated.value) return
    try {
      const { data } = await request.get('/subscriptions')
      if (Array.isArray(data)) {
        const next: Record<string, number> = {}
        for (const s of data) {
          if (typeof s?.id !== 'number' || s.id <= 0) continue
          for (const k of [s.mikan_id, s.bangumi_id, s.metadata_id, s.title_cn]) {
            const clean = normScheduleKey(k)
            if (clean) next[clean] = s.id
          }
        }
        subIdByKey.value = next
      }
    } catch (e: any) {
      console.warn('Failed to load subscriptions map:', e)
      window.showToast?.(e?.response?.data?.error || t('schedule.error.subscriptionsLoadFailed'), 'info')
    }
  }

  function resolveSubscribedId(item: T | null): string | number | null {
    if (!item) return null
    if (item.info_hash && item.info_hash !== 'subscribed') return item.info_hash
    const mapped = subIdByKey.value[normScheduleKey(item.bangumi_id)] ?? subIdByKey.value[normScheduleKey(item.title)]
    if (mapped) return mapped
    const flag = subscribedIds.value[item.bangumi_id]
    if (flag && typeof flag !== 'boolean' && flag !== 'subscribed') return flag
    return null
  }

  function isItemSubscribed(item: T | null): boolean {
    if (!item) return false
    if (resolveSubscribedId(item)) return true
    return Boolean(item.info_hash || subscribedIds.value[item.bangumi_id])
  }

  function getSubId(item: T): number | null {
    if (item.info_hash && item.info_hash !== 'subscribed') {
      return parseInt(item.info_hash)
    }
    return null
  }

  function getItemStats(item: T) {
    const id = getSubId(item)
    if (id !== null && subStats.value[id]) return subStats.value[id]
    return null
  }

  async function checkYucPlugin() {
    try {
      const { data } = await request.get('/plugins')
      if (Array.isArray(data)) {
        const p = data.find((item: any) => item.id === 'yuc_schedule')
        isYucPluginEnabled.value = !!(p && p.enabled && (!p.status || p.status === 'active'))
        if (!isYucPluginEnabled.value && scheduleSource.value === 'yuc') {
          scheduleSource.value = 'mikan'
        }
      }
    } catch (e: any) {
      console.warn('Failed to check yuc schedule plugin status:', e)
      window.showToast?.(e?.response?.data?.error || t('schedule.error.pluginCheckFailed'), 'info')
    }
  }

  const sortedDays = computed(() => {
    const merged = new Map<number, ScheduleWeekDay<T>>()
    for (const d of weekDays.value) {
      const normalizedDow = normalizeScheduleDayOfWeek(d.day_of_week)
      if (normalizedDow < 1 || normalizedDow > 9) continue
      const validItems = (d.items || []).filter(item => item && item.title && item.title.trim().length > 0)
      const existing = merged.get(normalizedDow)
      if (existing) {
        existing.items = [...existing.items, ...validItems]
      } else {
        merged.set(normalizedDow, {
          ...d,
          day_of_week: normalizedDow,
          label: dayNames.value[normalizedDow] || d.label,
          items: validItems,
        })
      }
    }
    return [...merged.values()].sort((a, b) => WEEK_ORDER.indexOf(a.day_of_week) - WEEK_ORDER.indexOf(b.day_of_week))
  })

  const dayCounts = computed(() => {
    const map: Record<number, number> = {}
    for (const d of sortedDays.value) map[d.day_of_week] = d.items.length
    return map
  })

  const totalEntriesCount = computed(() => sortedDays.value.reduce((acc, d) => acc + d.items.length, 0))

  const filteredDays = computed(() => {
    let days = sortedDays.value
    if (selectedDayFilter.value !== 'all') {
      days = days.filter(d => d.day_of_week === selectedDayFilter.value)
    }
    if (scheduleSearch.value.trim()) {
      const q = scheduleSearch.value.toLowerCase()
      days = days.map(d => ({
        ...d,
        items: d.items.filter(i => i.title.toLowerCase().includes(q) || (i.bangumi_id && i.bangumi_id.includes(q))),
      })).filter(d => d.items.length > 0)
    }
    return days
  })

  const subscribedSchedule = computed(() => {
    const map: Record<string, T[]> = {}
    for (const day of sortedDays.value) {
      if (selectedDayFilter.value !== 'all' && day.day_of_week !== selectedDayFilter.value) continue
      let items = (day.items || []).filter(i => i && i.title && isItemSubscribed(i))
      if (scheduleSearch.value.trim()) {
        const q = scheduleSearch.value.toLowerCase()
        items = items.filter(i => i.title.toLowerCase().includes(q) || (i.bangumi_id && i.bangumi_id.includes(q)))
      }
      if (items.length > 0) map[dayNames.value[day.day_of_week] || day.label] = items
    }
    return map
  })

  const subscribedCount = computed(() => Object.values(subscribedSchedule.value).reduce((acc, items) => acc + items.length, 0))

  function applyScheduleData(data: any) {
    weekDays.value = data?.days || []
    void hydrateMissingCovers(weekDays.value)
    subscribedIds.value = data?.subscribed || {}
    subStats.value = data?.stats || data?.sub_stats || {}

    const fbSource = String(data?.fallback_source || '').trim().toLowerCase()
    activeFallbackSource.value = fbSource
    if (fbSource === 'yuc') {
      fallbackSourceNotice.value = t('schedule.fallbackMikanToYuc')
    } else if (fbSource === 'bangumi') {
      fallbackSourceNotice.value = t('schedule.fallbackMikanToBangumi')
    } else if (fbSource === 'mikan') {
      fallbackSourceNotice.value = t('schedule.fallbackToMikan')
    } else {
      fallbackSourceNotice.value = ''
    }

    const fbYear = Number(data?.fallback_year || 0)
    const fbSeason = Number(data?.fallback_season || 0)
    if (fbYear > 0 && (fbYear !== selectedYear.value || fbSeason !== selectedSeason.value)) {
      const reqYear = Number(data?.requested_year || selectedYear.value)
      const reqSeason = Number(data?.requested_season || selectedSeason.value)
      selectedYear.value = fbYear
      selectedSeason.value = fbSeason
      seasonNoticeDetail.value = t('schedule.fallback.detail', {
        reqYear, reqSeason: seasonLabel(reqSeason), fbYear, fbSeason: seasonLabel(fbSeason),
      })
      seasonNotice.value = t('schedule.fallback.title')
    } else {
      seasonNotice.value = ''
      seasonNoticeDetail.value = ''
    }
  }

  function setScheduleSource(src: 'mikan' | 'bangumi' | 'yuc') {
    if (scheduleSource.value === src) return
    scheduleSource.value = src
    activeFallbackSource.value = ''
    fallbackSourceNotice.value = ''
    void fetchSchedule(false)
  }

  function gotoPreviousSeason() {
    if (selectedSeason.value > 1) selectedSeason.value -= 1
    else { selectedSeason.value = 4; selectedYear.value -= 1 }
    void fetchSchedule(false)
  }

  async function fetchSchedule(allowMikanFallback = false, forceRefresh = false) {
    error.value = ''
    const endpoint = '/schedule'
    const params: Record<string, any> = { year: selectedYear.value, season: selectedSeason.value }
    if (scheduleSource.value === 'bangumi') params.source = 'bangumi'
    else if (scheduleSource.value === 'yuc') params.source = 'yuc'
    else params.source = 'mikan'
    if (forceRefresh) params.refresh = '1'

    const cacheKey = `schedule:${scheduleSource.value}:${selectedYear.value}:${selectedSeason.value}`
    const cached = !forceRefresh ? getViewCache<any>(cacheKey) : null
    if (cached?.data) {
      applyScheduleData(cached.data)
      loading.value = false
    } else {
      loading.value = true
    }

    const reqConfig: Record<string, any> = { params, timeout: 30000 }
    if (cached?.etag && !forceRefresh) {
      reqConfig.headers = { 'If-None-Match': cached.etag }
      reqConfig.validateStatus = (status: number) => (status >= 200 && status < 300) || status === 304
    }

    try {
      const res = await request.get(endpoint, reqConfig)
      if (res.status === 304) return
      applyScheduleData(res.data)
      setViewCache(cacheKey, res.data, extractETag(res.headers))
    } catch (e: any) {
      if (e.response?.status === 401) {
        await checkAuth()
        if (isAuthenticated.value) {
          try {
            const res = await request.get(endpoint, reqConfig)
            if (res.status === 304) return
            applyScheduleData(res.data)
            setViewCache(cacheKey, res.data, extractETag(res.headers))
            return
          } catch (retryErr: any) {
            if (!cached?.data) {
              error.value = retryErr?.code === 'ECONNABORTED' ? t('schedule.error.timeout') : t('schedule.error.failed')
            }
            return
          }
        } else {
          if (!cached?.data) error.value = t('schedule.error.offlineMode')
          loading.value = false
          return
        }
      }

      if (allowMikanFallback && scheduleSource.value === 'mikan') {
        try {
          scheduleSource.value = 'bangumi'
          const res = await request.get('/schedule', {
            params: { year: selectedYear.value, season: selectedSeason.value, source: 'bangumi' },
            timeout: 30000,
          })
          applyScheduleData(res.data)
          setViewCache(`schedule:bangumi:${selectedYear.value}:${selectedSeason.value}`, res.data, extractETag(res.headers))
          fallbackSourceNotice.value = t('schedule.fallbackMikanToBangumi')
          return
        } catch {
          scheduleSource.value = 'mikan'
        }
      }

      if (!cached?.data) {
        error.value = e.code === 'ECONNABORTED' ? t('schedule.error.timeout') : t('schedule.error.failed')
      }
    } finally {
      loading.value = false
    }
  }

  return {
    weekDays,
    subscribedIds,
    loading,
    scheduleSource,
    activeFallbackSource,
    effectiveScheduleSource,
    isYucPluginEnabled,
    error,
    fallbackSourceNotice,
    selectedDayFilter,
    scheduleSearch,
    subStats,
    subIdByKey,
    seasonNotice,
    seasonNoticeDetail,
    selectedYear,
    selectedSeason,
    years,
    seasons,
    dayNames,
    todayWeekday,
    sortedDays,
    dayCounts,
    totalEntriesCount,
    filteredDays,
    subscribedSchedule,
    subscribedCount,
    registerSubId,
    loadSubscribedMap,
    resolveSubscribedId,
    isItemSubscribed,
    getSubId,
    getItemStats,
    checkYucPlugin,
    setScheduleSource,
    gotoPreviousSeason,
    fetchSchedule,
  }
}
