<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { extractETag, getViewCache, setViewCache } from '../utils/viewCache'
import request from '../utils/request'
import {
  Antenna, LayoutGrid, RefreshCw,
  AlertTriangle, X, Calendar,
  SlidersHorizontal, WifiOff, Info, History, Sparkles, ListChecks
} from 'lucide-vue-next'
import OnboardingModal from '../components/OnboardingModal.vue'
import ChangelogModal from '../components/ChangelogModal.vue'
import ScheduleWeekdayStrip from '../components/schedule/ScheduleWeekdayStrip.vue'
import ScheduleGrid from '../components/schedule/ScheduleGrid.vue'
import ScheduleSubgroupModals from '../components/schedule/ScheduleSubgroupModals.vue'
import ScheduleDetailModal from '../components/schedule/ScheduleDetailModal.vue'
import { useVersion } from '../composables/useVersion'
import { useAuth } from '../composables/useAuth'
import { useI18n } from 'vue-i18n'
import { evaluateSubgroupSubmission, resolveMikanSelectionPayload } from '../utils/subscriptionRules'
import { useDefaultSubgroups } from '../composables/useDefaultSubgroups'
import { useScheduleCovers } from '../composables/useScheduleCovers'
import { useScheduleBatch } from '../composables/useScheduleBatch'

const { t } = useI18n()
const { isAuthenticated, isOfflineMode, initAuth, checkAuth } = useAuth()

interface TorrentItem {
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

interface BangumiEpisode {
  number: number
  title: string
}

interface BangumiAnime {
  id: string
  title_cn: string
  year: number
  total_eps: number
  description: string
  cover_url: string
}

interface WeekDay {
  day_of_week: number
  label: string
  items: TorrentItem[]
}

const router = useRouter()
const weekDays = ref<WeekDay[]>([])
const subscribedIds = ref<Record<string, boolean>>({})
const loading = ref(true)
const scheduleSource = ref<'mikan' | 'bangumi' | 'yuc'>('mikan')
const isYucPluginEnabled = ref(false)
const error = ref('')
const fallbackSourceNotice = ref('')
const activeTab = ref<'schedule' | 'mysub'>('schedule')
const selectedDayFilter = ref<number | 'all'>('all')
const selectedItem = ref<TorrentItem | null>(null)
const selectedMetadata = ref<{ anime: BangumiAnime; episodes: BangumiEpisode[] } | null>(null)
const metaLoading = ref(false)
const subStats = ref<Record<number, { downloaded: number; total: number }>>({})
const subIdByKey = ref<Record<string, number>>({})

interface MikanGroupOption {
  name: string
  rss_url: string
}
const modalGroups = ref<MikanGroupOption[]>([])
const modalGroupsLoading = ref(false)
const modalGroupsError = ref('')
const modalSelectedSubgroups = ref<Set<string>>(new Set())
const modalSubscribing = ref(false)
const modalSubError = ref('')
let modalGroupsController: AbortController | null = null

const normKey = (v?: string) => (v || '').trim().toLowerCase()

function registerSubId(id: unknown, keys: Array<string | undefined>) {
  if (typeof id !== 'number' || id <= 0) return
  const next = { ...subIdByKey.value }
  for (const key of keys) {
    const clean = normKey(key)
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
          const clean = normKey(k)
          if (clean) next[clean] = s.id
        }
      }
      subIdByKey.value = next
    }
  } catch {}
}

function resolveSubscribedId(item: TorrentItem | null): string | number | null {
  if (!item) return null
  if (item.info_hash && item.info_hash !== 'subscribed') return item.info_hash
  const mapped = subIdByKey.value[normKey(item.bangumi_id)] ?? subIdByKey.value[normKey(item.title)]
  if (mapped) return mapped
  const flag = subscribedIds.value[item.bangumi_id]
  if (flag && typeof flag !== 'boolean' && flag !== 'subscribed') return flag
  return null
}

function isItemSubscribed(item: TorrentItem | null): boolean {
  if (!item) return false
  if (resolveSubscribedId(item)) return true
  return Boolean(item.info_hash || subscribedIds.value[item.bangumi_id])
}

const { defaultSubgroups, loadDefaultSubgroups, saveDefaultSubgroups, isDefaultSubgroup } = useDefaultSubgroups()
const subgroupPromptMode = ref<'missing_default' | 'no_selection' | null>(null)
const highlightSubgroupList = ref(false)

const COMMON_SUBGROUPS = [
  '桜都字幕组', '千夏字幕组', '喵萌奶茶屋', 'LoliHouse',
  'Airota', 'ANi', '极影字幕社', 'SweetSub',
  'Haruhana', 'MingY', '星空字幕组',
]

const {
  getItemCover,
  handleCoverError,
  hydrateMissingCovers,
} = useScheduleCovers<TorrentItem>()

const {
  batchMode,
  selectedCount,
  subgroupPickerOpen,
  subgroupPickerItem,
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
} = useScheduleBatch<TorrentItem>({
  weekDays,
  defaultSubgroups,
  saveDefaultSubgroups,
  t,
  onRefresh: () => fetchSchedule(false),
})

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
  } catch {}
}

function getSubId(item: TorrentItem): number | null {
  if (item.info_hash && item.info_hash !== 'subscribed') {
    return parseInt(item.info_hash)
  }
  return null
}

function getItemStats(item: TorrentItem) {
  const id = getSubId(item)
  if (id !== null && subStats.value[id]) return subStats.value[id]
  return null
}

const now = new Date()
const currentYear = now.getFullYear()
const currentMonth = now.getMonth() + 1
let currentSeason = 1
if (currentMonth >= 1 && currentMonth <= 3) currentSeason = 1
else if (currentMonth >= 4 && currentMonth <= 6) currentSeason = 2
else if (currentMonth >= 7 && currentMonth <= 9) currentSeason = 3
else currentSeason = 4

const selectedYear = ref(currentYear)
const selectedSeason = ref(currentSeason)
const { changelog, showChangelog, checkVersion } = useVersion()

const years = computed(() => {
  const arr = []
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

const weekOrder = [1, 2, 3, 4, 5, 6, 7]
const dayNames = computed<Record<number, string>>(() => ({
  1: t('schedule.days.monday'),
  2: t('schedule.days.tuesday'),
  3: t('schedule.days.wednesday'),
  4: t('schedule.days.thursday'),
  5: t('schedule.days.friday'),
  6: t('schedule.days.saturday'),
  7: t('schedule.days.sunday'),
}))

const todayWeekday = computed(() => {
  const d = new Date().getDay()
  return d === 0 ? 7 : d
})

const sortedDays = computed(() =>
  [...weekDays.value]
    .filter(d => d.day_of_week >= 1 && d.day_of_week <= 7)
    .map(d => ({
      ...d,
      label: dayNames.value[d.day_of_week] || d.label,
      items: (d.items || []).filter(item => item && item.title && item.title.trim().length > 0)
    }))
    .sort((a, b) => weekOrder.indexOf(a.day_of_week) - weekOrder.indexOf(b.day_of_week))
)

const dayCounts = computed(() => {
  const map: Record<number, number> = {}
  for (const d of sortedDays.value) map[d.day_of_week] = d.items.length
  return map
})

const totalEntriesCount = computed(() => sortedDays.value.reduce((acc, d) => acc + d.items.length, 0))
const scheduleSearch = ref('')

function setScheduleSource(src: 'mikan' | 'bangumi' | 'yuc') {
  if (scheduleSource.value === src) return
  scheduleSource.value = src
  fallbackSourceNotice.value = ''
  void fetchSchedule(false)
}

const filteredDays = computed(() => {
  let days = sortedDays.value
  if (selectedDayFilter.value !== 'all') {
    days = days.filter(d => d.day_of_week === selectedDayFilter.value)
  }
  if (scheduleSearch.value.trim()) {
    const q = scheduleSearch.value.toLowerCase()
    days = days.map(d => ({
      ...d,
      items: d.items.filter(i => i.title.toLowerCase().includes(q) || (i.bangumi_id && i.bangumi_id.includes(q)))
    })).filter(d => d.items.length > 0)
  }
  return days
})

const subscribedSchedule = computed(() => {
  const map: Record<string, TorrentItem[]> = {}
  for (const day of weekDays.value) {
    if (day.day_of_week < 1 || day.day_of_week > 7) continue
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

async function handleItemClick(item: TorrentItem) {
  const subId = resolveSubscribedId(item)
  if (subId) {
    router.push(`/subscriptions/${subId}`)
    return
  }
  modalGroupsController?.abort()
  modalGroupsController = null
  selectedItem.value = item
  modalGroups.value = []
  modalGroupsError.value = ''
  modalSubError.value = ''
  modalSelectedSubgroups.value = new Set()
  modalSubscribing.value = false
  subgroupPromptMode.value = null
  highlightSubgroupList.value = false

  if (item.bangumi_id) {
    metaLoading.value = true
    selectedMetadata.value = null
    const tasks: Promise<void>[] = []

    tasks.push((async () => {
      try {
        const { data } = await request.get(`/bangumi/subject/${item.bangumi_id}`)
        selectedMetadata.value = data
      } catch (e) {
        console.error('Failed to fetch bangumi metadata:', e)
      } finally {
        metaLoading.value = false
      }
    })())

    if (item.source === 'Mikan' && isAuthenticated.value) {
      modalGroupsLoading.value = true
      const controller = new AbortController()
      modalGroupsController = controller
      tasks.push((async () => {
        try {
          const { data } = await request.get(`/mikan/groups?bangumi_id=${encodeURIComponent(item.bangumi_id)}`, {
            signal: controller.signal,
            timeout: 15000,
          })
          if (controller.signal.aborted) return
          modalGroups.value = Array.isArray(data) ? data : []
        } catch (e: any) {
          if (e?.name === 'CanceledError' || e?.code === 'ERR_CANCELED') return
          modalGroupsError.value = e?.response?.data?.error || t('schedule.modal.groupsFailed')
        } finally {
          if (!controller.signal.aborted) modalGroupsLoading.value = false
        }
      })())
    } else {
      modalGroupsLoading.value = false
    }
    await Promise.all(tasks)
  } else {
    modalGroupsLoading.value = false
  }
}

function toggleModalSubgroup(name: string) {
  const next = new Set(modalSelectedSubgroups.value)
  if (next.has(name)) next.delete(name)
  else next.add(name)
  modalSelectedSubgroups.value = next
}

function focusModalSubgroupList() {
  subgroupPromptMode.value = null
  highlightSubgroupList.value = true
}

function openDefaultSubgroupEditor() {
  subgroupPromptMode.value = null
  currentSubgroupSet.value = new Set(defaultSubgroups.value)
  customSubgroupInput.value = ''
  defaultSubgroupPickerOpen.value = true
}

async function subscribeFromModal(options?: { allowUnrestricted?: boolean }) {
  const item = selectedItem.value
  if (!item || modalSubscribing.value) return

  const picked = Array.from(modalSelectedSubgroups.value)
  const isMikan = item.source === 'Mikan'
  const hasLiveGroupList = isMikan && modalGroups.value.length > 0
  const decision = evaluateSubgroupSubmission({
    selectedNames: picked,
    defaultSubgroups: defaultSubgroups.value,
    availableGroups: modalGroups.value,
    hasLiveGroupList,
    allowUnrestricted: options?.allowUnrestricted,
  })

  if (decision.action !== 'submit') {
    subgroupPromptMode.value = decision.action === 'prompt_missing_default' ? 'missing_default' : 'no_selection'
    return
  }

  subgroupPromptMode.value = null
  modalSubscribing.value = true
  modalSubError.value = ''

  const mikanPayload = isMikan ? resolveMikanSelectionPayload(modalGroups.value, decision.groups) : null
  const subgroupName = isMikan
    ? mikanPayload?.subgroup_name
    : (decision.groups.length === 1 ? decision.groups[0] : (decision.groups.length > 1 ? '' : undefined))
  const subgroupNames = isMikan ? mikanPayload?.subgroup_names : (decision.groups.length ? decision.groups : undefined)
  const allowedSubgroups = isMikan ? mikanPayload?.allowed_subgroups : (decision.groups.length ? decision.groups : undefined)
  const rssUrl = isMikan ? (mikanPayload?.rss_url || undefined) : undefined

  try {
    const title = selectedMetadata.value?.anime?.title_cn?.trim() || item.title
    const { data } = await request.post<{ id?: number }>('/subscriptions', {
      title_cn: title,
      bangumi_id: isMikan ? undefined : item.bangumi_id || undefined,
      mikan_id: isMikan ? item.bangumi_id || undefined : undefined,
      metadata_id: item.source === 'BGM.tv' ? item.bangumi_id : undefined,
      metadata_provider: item.source === 'BGM.tv' ? 'BGM.tv' : undefined,
      cover_url: item.cover_url || '',
      rss_url: rssUrl,
      subgroup_name: subgroupName,
      subgroup_names: subgroupNames,
      allowed_subgroups: allowedSubgroups,
    })
    registerSubId(data?.id, [item.bangumi_id, item.title, title])
    if (item.bangumi_id) {
      subscribedIds.value = { ...subscribedIds.value, [item.bangumi_id]: true }
    }
    if (decision.usedDefaults && decision.groups.length > 0) {
      window.showToast?.(t('schedule.modal.subscribeSuccessDefault', { title, groups: decision.groups.join('、') }), 'success')
    } else {
      window.showToast?.(t('schedule.modal.subscribeSuccess', { title }), 'success')
    }
  } catch (e: any) {
    modalSubError.value = e?.response?.data?.error || t('schedule.modal.subscribeFailed')
  } finally {
    modalSubscribing.value = false
  }
}

function openCustomFormFromModal() {
  const item = selectedItem.value
  if (!item) return
  const title = selectedMetadata.value?.anime?.title_cn?.trim() || item.title
  const picked = Array.from(modalSelectedSubgroups.value)
  selectedItem.value = null
  router.push({
    path: '/subscriptions/new',
    query: { title, subgroup: picked[0] || undefined, bangumi_id: item.bangumi_id || undefined },
  })
}

const seasonNotice = ref('')
const seasonNoticeDetail = ref('')

function seasonLabel(season: number): string {
  const map: Record<number, string> = {
    1: t('schedule.seasons.winter'),
    2: t('schedule.seasons.spring'),
    3: t('schedule.seasons.summer'),
    4: t('schedule.seasons.autumn'),
  }
  return map[Number(season)] || ''
}

function applyScheduleData(data: any) {
  weekDays.value = data?.days || []
  void hydrateMissingCovers(weekDays.value)
  subscribedIds.value = data?.subscribed || {}
  subStats.value = data?.stats || data?.sub_stats || {}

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

function gotoPreviousSeason() {
  if (selectedSeason.value > 1) selectedSeason.value -= 1
  else { selectedSeason.value = 4; selectedYear.value -= 1 }
  void fetchSchedule(false)
}

async function fetchSchedule(allowMikanFallback = false, forceRefresh = false) {
  error.value = ''
  let endpoint = '/schedule'
  const params: Record<string, any> = { year: selectedYear.value, season: selectedSeason.value }
  if (scheduleSource.value === 'bangumi') endpoint = '/schedule/bangumi'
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
        } catch {}
      } else {
        if (!cached?.data) error.value = t('schedule.error.offlineMode')
        loading.value = false
        return
      }
    }

    if (allowMikanFallback && scheduleSource.value === 'mikan') {
      try {
        scheduleSource.value = 'bangumi'
        const res = await request.get('/schedule/bangumi', {
          params: { year: selectedYear.value, season: selectedSeason.value },
          timeout: 30000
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

function handleScheduleModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (subgroupPromptMode.value) { subgroupPromptMode.value = null; return }
  if (defaultSubgroupPickerOpen.value) { skipDefaultSubgroups(); return }
  if (subgroupPickerOpen.value) { cancelSubgroupPicker(); return }
  if (batchResultModal.value) { batchResultModal.value = false; return }
  if (selectedItem.value) { selectedItem.value = null }
}

onMounted(async () => {
  if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
    window.addEventListener('keydown', handleScheduleModalKeydown)
  }
  await checkYucPlugin()
  await initAuth()
  await Promise.all([fetchSchedule(true), loadSubscribedMap(), loadDefaultSubgroups()])
  checkVersion()
})

onUnmounted(() => {
  if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
    window.removeEventListener('keydown', handleScheduleModalKeydown)
  }
  modalGroupsController?.abort()
})
</script>

<template>
  <div class="space-y-5 pb-16">
    <!-- 顶部工作室时间表栏 -->
    <section class="v2-panel p-4 sm:p-5 space-y-4">
      <div class="space-y-3.5">
        <div class="flex items-center justify-between gap-3">
          <div class="min-w-0">
            <div class="flex items-center gap-2.5 flex-wrap">
              <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)] whitespace-nowrap">{{ $t('schedule.title') }}</h1>
              <span v-if="isOfflineMode" class="v2-pill text-amber-400 border-amber-500/30 bg-amber-500/10">
                <WifiOff :size="11" />
                <span>{{ $t('schedule.offlineMode') }}</span>
              </span>
            </div>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('schedule.subtitle') }}</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- 数据源切换 -->
          <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-xs">
            <button type="button" @click="setScheduleSource('bangumi')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer" :class="scheduleSource === 'bangumi' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
              <Calendar :size="12" /><span>{{ $t('schedule.sourceBangumi') }}</span>
            </button>
            <button type="button" @click="setScheduleSource('mikan')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer" :class="scheduleSource === 'mikan' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
              <Sparkles :size="12" /><span>{{ $t('schedule.sourceMikan') }}</span>
            </button>
            <button v-if="isYucPluginEnabled" type="button" @click="setScheduleSource('yuc')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer" :class="scheduleSource === 'yuc' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
              <Antenna :size="12" /><span>{{ $t('schedule.sourceYuc') }}</span>
            </button>
          </div>

          <!-- 季度选择 -->
          <div v-if="activeTab === 'schedule'" class="flex items-center gap-1 bg-[var(--v2-surface-2)] border border-[var(--v2-border)] rounded-lg px-1.5 h-8">
            <select v-model="selectedYear" @change="fetchSchedule(false)" class="bg-transparent text-xs font-semibold outline-none cursor-pointer">
              <option v-for="y in years" :key="y" :value="y">{{ y }}</option>
            </select>
            <span class="text-[var(--v2-border-strong)]">/</span>
            <select v-model="selectedSeason" @change="fetchSchedule(false)" class="bg-transparent text-xs font-semibold outline-none cursor-pointer">
              <option v-for="s in seasons" :key="s.value" :value="s.value">{{ s.label }}</option>
            </select>
          </div>

          <!-- 全站时间表 / 我的订阅 -->
          <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-xs">
            <button type="button" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 cursor-pointer" :class="activeTab === 'schedule' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)]' : 'text-[var(--v2-ink-muted)]'" @click="activeTab = 'schedule'">
              <Antenna :size="12" /><span>{{ $t('schedule.tabs.all') }}</span>
            </button>
            <button type="button" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 cursor-pointer" :class="activeTab === 'mysub' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)]' : 'text-[var(--v2-ink-muted)]'" @click="activeTab = 'mysub'">
              <LayoutGrid :size="12" /><span>{{ $t('schedule.tabs.mine') }}</span>
              <span v-if="subscribedCount > 0" class="font-mono text-[10px] text-[var(--v2-accent)]">({{ subscribedCount }})</span>
            </button>
          </div>

          <button v-if="!batchMode" type="button" class="v2-btn v2-btn-sm max-w-full" @click="openDefaultSubgroupEditor" :title="$t('schedule.defaultBtnTooltip')">
            <SlidersHorizontal :size="13" class="shrink-0" />
            <span class="truncate">{{ defaultSubgroups.length > 0 ? $t('schedule.defaultBtnSet', { groups: defaultSubgroups.slice(0, 2).join(', ') + (defaultSubgroups.length > 2 ? '…' : '') }) : $t('schedule.defaultBtnEmpty') }}</span>
          </button>

          <button v-if="!batchMode" type="button" class="v2-btn v2-btn-sm shrink-0" @click="enterBatchMode">
            <ListChecks :size="14" class="shrink-0" /><span>{{ $t('schedule.batchSubscribe') }}</span>
          </button>

          <button type="button" class="v2-btn v2-btn-sm w-8 px-0 shrink-0" @click="fetchSchedule(false, true)" :disabled="loading" :aria-label="$t('common.refresh')">
            <RefreshCw :size="14" :class="{ 'animate-spin': loading }" />
          </button>
        </div>
      </div>

      <ScheduleWeekdayStrip
        :selected-day-filter="selectedDayFilter"
        :week-order="weekOrder"
        :today-weekday="todayWeekday"
        :day-names="dayNames"
        :day-counts="dayCounts"
        :total-entries-count="totalEntriesCount"
        :schedule-search="scheduleSearch"
        @update:selected-day-filter="selectedDayFilter = $event"
        @update:schedule-search="scheduleSearch = $event"
      />
    </section>

    <div v-if="fallbackSourceNotice && !loading" class="v2-panel border-[var(--v2-accent)]/30 bg-[var(--v2-accent)]/8 px-4 py-3 flex items-center justify-between gap-3">
      <div class="flex items-center gap-2.5 text-xs font-medium text-[var(--v2-ink)]">
        <Info :size="16" class="text-[var(--v2-accent)] shrink-0" /><span>{{ fallbackSourceNotice }}</span>
      </div>
      <button type="button" class="p-1 rounded hover:bg-black/10" @click="fallbackSourceNotice = ''"><X :size="14" /></button>
    </div>

    <div v-if="seasonNotice && !loading" class="v2-panel border-sky-500/30 bg-sky-500/10 text-sky-300 px-4 py-3 flex items-start justify-between gap-3">
      <div class="flex items-start gap-2.5 text-xs">
        <Info :size="16" class="shrink-0 mt-0.5" />
        <div><p class="font-semibold">{{ seasonNotice }}</p><p class="opacity-85 mt-0.5">{{ seasonNoticeDetail }}</p></div>
      </div>
      <button type="button" class="p-1 rounded hover:bg-sky-500/20" @click="seasonNotice = ''"><X :size="14" /></button>
    </div>

    <div v-if="error && !loading" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="flex items-start sm:items-center gap-2.5 text-xs font-medium min-w-0">
        <AlertTriangle :size="18" class="shrink-0 mt-0.5 sm:mt-0" />
        <div class="min-w-0"><h3 class="font-semibold">{{ $t('schedule.error.sync') }}</h3><p class="opacity-85 mt-0.5 break-words">{{ error }}</p></div>
      </div>
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button type="button" class="v2-btn v2-btn-sm" @click="setScheduleSource('bangumi')">{{ $t('schedule.useBangumiSource') }}</button>
        <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="error = ''"><X :size="14" /></button>
      </div>
    </div>

    <div v-if="loading" class="grid gap-6">
      <div v-for="i in 2" :key="i" class="space-y-3">
        <div class="h-5 w-28 bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
        <div class="grid gap-4 grid-cols-2 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-7">
          <div v-for="j in 6" :key="j" class="space-y-2">
            <div class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
            <div class="space-y-1.5 px-0.5">
              <div class="h-3 w-full bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
              <div class="h-3 w-2/3 bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <div v-else-if="(activeTab === 'schedule' ? filteredDays.length === 0 : Object.keys(subscribedSchedule).length === 0)" class="v2-panel py-14 px-6 text-center space-y-3">
      <div class="w-12 h-12 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
        <Calendar :size="22" />
      </div>
      <h3 class="text-sm font-bold text-[var(--v2-ink)]">
        {{ scheduleSearch || selectedDayFilter !== 'all' ? $t('schedule.empty.noMatch') : $t('schedule.empty.title') }}
      </h3>
      <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto">
        {{ scheduleSearch || selectedDayFilter !== 'all' ? $t('schedule.empty.noMatchDesc') : $t('schedule.empty.desc') }}
      </p>
      <div class="pt-1 flex justify-center gap-2">
        <button v-if="!scheduleSearch && selectedDayFilter === 'all'" type="button" class="v2-btn v2-btn-sm" @click="gotoPreviousSeason">
          <History :size="13" /><span>{{ $t('schedule.empty.viewPrevious') }}</span>
        </button>
        <button v-else type="button" class="v2-btn v2-btn-sm" @click="scheduleSearch = ''; selectedDayFilter = 'all'">
          {{ $t('schedule.showFullWeek') }}
        </button>
      </div>
    </div>

    <ScheduleGrid
      v-else
      :active-tab="activeTab"
      :filtered-days="filteredDays"
      :subscribed-schedule="subscribedSchedule"
      :today-weekday="todayWeekday"
      :batch-mode="batchMode"
      :is-selected="isSelected"
      :is-item-subscribed="isItemSubscribed"
      :get-item-cover="getItemCover"
      :get-item-stats="getItemStats"
      :handle-cover-error="handleCoverError"
      @item-click="(item) => (batchMode ? toggleSelect(item) : handleItemClick(item))"
    />

    <div class="text-center py-4">
      <p class="text-xs text-[var(--v2-ink-subtle)]">
        {{ scheduleSource === 'bangumi' ? $t('schedule.creditBangumi') : (scheduleSource === 'yuc' ? $t('schedule.credit') : $t('schedule.creditMikan')) }}
      </p>
    </div>

    <div v-if="batchMode" class="fixed bottom-16 lg:bottom-5 left-0 right-0 z-50 px-3 sm:px-4 pointer-events-none">
      <div class="max-w-3xl mx-auto v2-panel border border-[var(--v2-border-strong)] shadow-2xl px-4 sm:px-5 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 sm:gap-4 pointer-events-auto">
        <div class="flex items-center gap-2.5 text-xs font-semibold min-w-0">
          <span class="shrink-0">{{ $t('schedule.batch.selected', { count: selectedCount }) }}</span>
          <span v-if="defaultSubgroups.length > 0" class="text-[var(--v2-ink-muted)] truncate">{{ defaultSubgroups.join(', ') }}</span>
        </div>
        <div class="flex items-center justify-end gap-2 shrink-0">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="exitBatchMode">{{ $t('common.cancel') }}</button>
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="selectedCount === 0 || selectedCount > 20 || batchSubmitting" @click="confirmBatchSubscribe">
            {{ $t('schedule.batch.confirm') }} ({{ selectedCount }})
          </button>
        </div>
      </div>
    </div>

    <ScheduleSubgroupModals
      :common-subgroups="COMMON_SUBGROUPS"
      :default-subgroup-picker-open="defaultSubgroupPickerOpen"
      :subgroup-picker-open="subgroupPickerOpen"
      :subgroup-picker-item-title="subgroupPickerItem?.title"
      :current-subgroup-set="currentSubgroupSet"
      :custom-subgroup-input="customSubgroupInput"
      :batch-mode="batchMode"
      :batch-result-modal="batchResultModal"
      :batch-result="batchResult"
      :subgroup-prompt-mode="subgroupPromptMode"
      :default-subgroups="defaultSubgroups"
      :modal-subscribing="modalSubscribing"
      @toggle-subgroup="toggleSubgroup"
      @update:custom-subgroup-input="customSubgroupInput = $event"
      @add-custom-subgroup="addCustomSubgroup"
      @clear-subgroups="currentSubgroupSet = new Set()"
      @skip-default-subgroups="skipDefaultSubgroups"
      @confirm-default-subgroups="confirmDefaultSubgroups"
      @cancel-subgroup-picker="cancelSubgroupPicker"
      @confirm-subgroup-picker="confirmSubgroupPicker"
      @close-batch-result="batchResultModal = false"
      @close-subgroup-prompt="subgroupPromptMode = null"
      @focus-modal-subgroup-list="focusModalSubgroupList"
      @open-default-subgroup-editor="openDefaultSubgroupEditor"
      @subscribe-any-subgroup="subscribeFromModal({ allowUnrestricted: true })"
    />

    <ScheduleDetailModal
      :selected-item="selectedItem"
      :selected-metadata="selectedMetadata"
      :meta-loading="metaLoading"
      :is-authenticated="isAuthenticated"
      :is-subscribed="selectedItem ? isItemSubscribed(selectedItem) : false"
      :subscribed-id="selectedItem ? resolveSubscribedId(selectedItem) : null"
      :cover-url="selectedItem ? getItemCover(selectedItem) : ''"
      :default-subgroups="defaultSubgroups"
      :modal-groups="modalGroups"
      :modal-groups-loading="modalGroupsLoading"
      :modal-groups-error="modalGroupsError"
      :modal-selected-subgroups="modalSelectedSubgroups"
      :modal-subscribing="modalSubscribing"
      :modal-sub-error="modalSubError"
      :highlight-subgroup-list="highlightSubgroupList"
      :common-subgroups="COMMON_SUBGROUPS"
      :is-default-subgroup="isDefaultSubgroup"
      @close="selectedItem = null"
      @open-default-editor="openDefaultSubgroupEditor"
      @toggle-subgroup="toggleModalSubgroup"
      @subscribe="subscribeFromModal()"
      @open-custom-form="openCustomFormFromModal"
      @view-detail="(id) => { selectedItem = null; router.push(`/subscriptions/${id}`) }"
      @search-anime="(title) => router.push(`/search?q=${encodeURIComponent(title)}`)"
    />

    <OnboardingModal />
    <ChangelogModal :show="showChangelog" :changelog="changelog" @close="showChangelog = false" />
  </div>
</template>

<style scoped>
.no-scrollbar { -ms-overflow-style: none; scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
.line-clamp-2 { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
