import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'

export interface WeightedRule {
  name: string
  aliases?: string[]
  all_keywords?: string[]
  score: number
}

export interface WashConfig {
  enabled: boolean
  dry_run: boolean
  min_score_delta: number
  cleanup_policy: 'delayed' | 'immediate'
  cleanup_delay_hours: number
  min_file_size_bytes: number
  subgroup_weights: WeightedRule[]
  source_weights: WeightedRule[]
  resolution_weights: WeightedRule[]
  codec_weights: WeightedRule[]
  subtitle_weights: WeightedRule[]
  version_step_score: number
}

export interface DimensionMatch {
  dimension: string
  rule_name?: string
  matched_by?: string
  score: number
}

export interface ScoreBreakdown {
  title: string
  total_score: number
  subgroup: DimensionMatch
  source: DimensionMatch
  resolution: DimensionMatch
  codec: DimensionMatch
  subtitle: DimensionMatch
  version: number
  version_bonus: number
  matches: DimensionMatch[]
}

export interface WashDecision {
  should_upgrade: boolean
  dry_run: boolean
  old: ScoreBreakdown
  new: ScoreBreakdown
  score_delta: number
  min_score_delta: number
  reason: string
}

export interface WashScoreResult {
  breakdown: ScoreBreakdown
  comparison?: WashDecision
}

export interface WashAuditItem {
  id: number
  subscription_id: number
  subscription_title?: string
  season: number
  episode_number: number
  old_episode_id: number
  new_episode_id: number
  old_title: string
  new_title: string
  old_group: string
  new_group: string
  old_score: number
  new_score: number
  score_delta: number
  old_file_path: string
  new_file_path: string
  old_torrent_hash: string
  new_torrent_hash: string
  cleanup_policy: string
  cleanup_delay_hours: number
  cleanup_after?: string | null
  cleaned_at?: string | null
  cleanup_cancelled: boolean
  status: 'dry_run' | 'upgraded' | 'pending_cleanup' | 'cleaned' | 'failed'
  reason?: string
  error_msg?: string
  created_at: string
  updated_at: string
}

export type WeightDimensionKey = 'source_weights' | 'resolution_weights' | 'codec_weights' | 'subtitle_weights'

export function createFallbackConfig(): WashConfig {
  return {
    enabled: false,
    dry_run: false,
    min_score_delta: 50,
    cleanup_policy: 'delayed',
    cleanup_delay_hours: 24,
    min_file_size_bytes: 1024,
    version_step_score: 0,
    subgroup_weights: [
      { name: 'LoliHouse', aliases: ['SweetSub'], score: 300 },
      { name: '喵萌奶茶屋', aliases: ['Nekomoe kissaten', '喵萌Production', 'Nekomoe'], score: 250 },
      { name: 'ANi', aliases: ['巴哈', 'Bahamut', 'Baha'], score: 150 },
    ],
    source_weights: [
      { name: 'BDRip', aliases: ['BDMV', 'Blu-Ray', 'BluRay', 'BD'], score: 300 },
      { name: 'WEB-DL', aliases: ['WEBDL'], score: 150 },
      { name: 'WebRip', aliases: ['WEB-Rip', 'B-Global', 'Baha'], score: 120 },
    ],
    resolution_weights: [
      { name: '2160p', aliases: ['4K', 'UHD'], score: 250 },
      { name: '1080p', aliases: ['FHD'], score: 180 },
      { name: '720p', aliases: ['1280x720'], score: 80 },
    ],
    codec_weights: [
      { name: 'HEVC-10bit', aliases: ['HEVC-10bit', 'x265 10bit', 'Ma10p'], all_keywords: ['HEVC|x265|H265|H.265', '10bit|10-bit|Hi10P|Ma10p'], score: 120 },
      { name: 'HEVC', aliases: ['x265', 'H.265', 'H265'], score: 90 },
      { name: 'AVC', aliases: ['x264', 'H.264', 'H264'], score: 40 },
    ],
    subtitle_weights: [
      { name: '简繁内封', aliases: ['简繁内封', '简繁日内封'], all_keywords: ['简繁|CHS&CHT|CHS_CHT', '内封|外挂|MKV|ASS'], score: 150 },
      { name: '简日', aliases: ['简日双语', '简日', 'CHS_JP', 'JPSC'], score: 100 },
      { name: '单简', aliases: ['简体', '简中', 'CHS', 'SC'], score: 70 },
    ],
  }
}

export function cloneConfig(src: WashConfig): WashConfig {
  return JSON.parse(JSON.stringify(src))
}

export function normalizeRules(list: WeightedRule[] | undefined): WeightedRule[] {
  if (!Array.isArray(list)) return []
  return list.map(r => ({
    name: String(r.name || ''),
    aliases: Array.isArray(r.aliases) ? r.aliases.map(a => String(a)) : [],
    all_keywords: Array.isArray(r.all_keywords) ? r.all_keywords.map(k => String(k)) : [],
    score: Number.isFinite(Number(r.score)) ? Number(r.score) : 0,
  }))
}

export function hydrateConfig(raw: Partial<WashConfig> | undefined): WashConfig {
  const fb = createFallbackConfig()
  if (!raw) return fb
  return {
    enabled: Boolean(raw.enabled),
    dry_run: Boolean(raw.dry_run),
    min_score_delta: Number.isFinite(Number(raw.min_score_delta)) ? Number(raw.min_score_delta) : fb.min_score_delta,
    cleanup_policy: raw.cleanup_policy === 'immediate' ? 'immediate' : 'delayed',
    cleanup_delay_hours: Number.isFinite(Number(raw.cleanup_delay_hours)) && Number(raw.cleanup_delay_hours) > 0
      ? Number(raw.cleanup_delay_hours)
      : 24,
    min_file_size_bytes: Number.isFinite(Number(raw.min_file_size_bytes)) && Number(raw.min_file_size_bytes) > 0
      ? Number(raw.min_file_size_bytes)
      : 1024,
    version_step_score: Number.isFinite(Number(raw.version_step_score)) ? Number(raw.version_step_score) : 0,
    subgroup_weights: raw.subgroup_weights ? normalizeRules(raw.subgroup_weights) : fb.subgroup_weights,
    source_weights: raw.source_weights ? normalizeRules(raw.source_weights) : fb.source_weights,
    resolution_weights: raw.resolution_weights ? normalizeRules(raw.resolution_weights) : fb.resolution_weights,
    codec_weights: raw.codec_weights ? normalizeRules(raw.codec_weights) : fb.codec_weights,
    subtitle_weights: raw.subtitle_weights ? normalizeRules(raw.subtitle_weights) : fb.subtitle_weights,
  }
}

export function formatAliases(aliases?: string[]): string {
  return Array.isArray(aliases) ? aliases.join(', ') : ''
}

export function parseAliases(raw: string): string[] {
  return raw
    .split(/[,，/]/)
    .map(s => s.trim())
    .filter(Boolean)
}

export function updateRuleAliases(list: WeightedRule[], idx: number, raw: string) {
  if (!list[idx]) return
  list[idx].aliases = parseAliases(raw)
}

export function statusBadgeClass(status: string): string {
  switch (status) {
    case 'cleaned':
      return 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30'
    case 'upgraded':
      return 'bg-sky-500/15 text-sky-400 border-sky-500/30'
    case 'pending_cleanup':
      return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
    case 'dry_run':
      return 'bg-purple-500/15 text-purple-300 border-purple-500/30'
    case 'failed':
      return 'bg-red-500/15 text-red-400 border-red-500/30'
    default:
      return 'bg-white/10 text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
  }
}

export function formatDateTime(raw?: string | null): string {
  if (!raw) return '-'
  const dt = new Date(raw)
  if (Number.isNaN(dt.getTime())) return raw
  return dt.toLocaleString()
}

export function useAutoWash() {
  const { t } = useI18n()

  const config = ref<WashConfig>(createFallbackConfig())
  const defaults = ref<WashConfig>(createFallbackConfig())
  const loadingConfig = ref(false)
  const hasLoadedConfig = ref(false)
  const savingConfig = ref(false)
  const configSaved = ref(false)
  const configError = ref('')
  const activeWeightTab = ref<WeightDimensionKey>('source_weights')

  // 标题打分试算器状态
  const testTitle = ref('[LoliHouse] Frieren - 01 [BDRip 1080p HEVC-10bit FLAC][简繁内封字幕]')
  const testCompareTitle = ref('[ANi] Frieren - 01 [720P][WebRip][AVC][CHS]')
  const testGroupName = ref('')
  const testLoading = ref(false)
  const testError = ref('')
  const testResult = ref<WashScoreResult | null>(null)

  // 洗版审计历史与待清理队列状态
  const audits = ref<WashAuditItem[]>([])
  const auditTotal = ref(0)
  const pendingCleanupCount = ref(0)
  const auditStats = ref<Record<string, number>>({
    dry_run: 0,
    upgraded: 0,
    pending_cleanup: 0,
    cleaned: 0,
    failed: 0,
  })
  const auditStatusFilter = ref('')
  const auditsLoading = ref(false)
  const hasLoadedAudits = ref(false)
  const auditsError = ref('')
  const actionBusyId = ref<number | null>(null)
  const confirmingCleanupId = ref<number | null>(null)

  let configFetchSeq = 0
  let auditFetchSeq = 0
  let savedTimer: ReturnType<typeof setTimeout> | null = null

  function clearSavedTimer() {
    if (savedTimer !== null) {
      clearTimeout(savedTimer)
      savedTimer = null
    }
  }

  const weightTabs = computed<{ key: WeightDimensionKey; label: string }[]>(() => [
    { key: 'source_weights', label: t('settings.washTab.dimSource') },
    { key: 'resolution_weights', label: t('settings.washTab.dimResolution') },
    { key: 'codec_weights', label: t('settings.washTab.dimCodec') },
    { key: 'subtitle_weights', label: t('settings.washTab.dimSubtitle') },
  ])

  const activeWeightRules = computed<WeightedRule[]>({
    get: () => config.value[activeWeightTab.value],
    set: (val) => {
      config.value[activeWeightTab.value] = val
    },
  })

  function moveSubgroup(idx: number, delta: -1 | 1) {
    const list = config.value.subgroup_weights
    const target = idx + delta
    if (idx < 0 || idx >= list.length || target < 0 || target >= list.length) return
    const next = [...list]
    const currentItem = next[idx]
    const targetItem = next[target]
    const currentScore = currentItem.score
    currentItem.score = targetItem.score
    targetItem.score = currentScore
    next[idx] = targetItem
    next[target] = currentItem
    config.value.subgroup_weights = next
  }

  function addSubgroup() {
    const list = config.value.subgroup_weights
    const lastScore = list.length > 0 ? Math.max(10, list[list.length - 1].score - 20) : 200
    config.value.subgroup_weights = [
      ...list,
      { name: '', aliases: [], score: lastScore },
    ]
  }

  function removeSubgroup(idx: number) {
    config.value.subgroup_weights = config.value.subgroup_weights.filter((_, i) => i !== idx)
  }

  function addActiveDimensionRule() {
    const key = activeWeightTab.value
    config.value[key] = [
      ...config.value[key],
      { name: '', aliases: [], score: 100 },
    ]
  }

  function removeActiveDimensionRule(idx: number) {
    const key = activeWeightTab.value
    config.value[key] = config.value[key].filter((_, i) => i !== idx)
  }

  async function fetchConfig() {
    const seq = ++configFetchSeq
    loadingConfig.value = true
    configError.value = ''
    try {
      const { data } = await request.get<{ config?: WashConfig; defaults?: WashConfig }>('/wash/config')
      if (seq !== configFetchSeq) return
      if (data?.defaults) {
        defaults.value = hydrateConfig(data.defaults)
      }
      config.value = hydrateConfig(data?.config)
    } catch (e: any) {
      if (seq !== configFetchSeq) return
      configError.value = e?.response?.data?.error || e?.message || t('settings.washTab.loadFailed')
    } finally {
      if (seq === configFetchSeq) {
        loadingConfig.value = false
        hasLoadedConfig.value = true
      }
    }
  }

  async function saveConfig() {
    if (savingConfig.value) return
    savingConfig.value = true
    configSaved.value = false
    configError.value = ''
    try {
      const payload: WashConfig = {
        ...cloneConfig(config.value),
        min_score_delta: Math.max(0, Number(config.value.min_score_delta) || 0),
        cleanup_delay_hours: config.value.cleanup_policy === 'delayed'
          ? Math.max(1, Number(config.value.cleanup_delay_hours) || 24)
          : Math.max(0, Number(config.value.cleanup_delay_hours) || 0),
        subgroup_weights: config.value.subgroup_weights.filter(r => r.name.trim() !== ''),
        source_weights: config.value.source_weights.filter(r => r.name.trim() !== ''),
        resolution_weights: config.value.resolution_weights.filter(r => r.name.trim() !== ''),
        codec_weights: config.value.codec_weights.filter(r => r.name.trim() !== ''),
        subtitle_weights: config.value.subtitle_weights.filter(r => r.name.trim() !== ''),
      }
      const { data } = await request.put<{ config?: WashConfig; defaults?: WashConfig }>('/wash/config', payload)
      if (data?.config) {
        config.value = hydrateConfig(data.config)
      }
      configSaved.value = true
      window.showToast?.(t('settings.washTab.savedSuccess'), 'success')
      clearSavedTimer()
      savedTimer = setTimeout(() => {
        configSaved.value = false
        savedTimer = null
      }, 3000)
    } catch (e: any) {
      configError.value = e?.response?.data?.error || e?.message || t('settings.washTab.saveFailed')
      window.showToast?.(configError.value, 'error')
    } finally {
      savingConfig.value = false
    }
  }

  function resetToDefaults() {
    config.value = cloneConfig(defaults.value)
  }

  async function runScoreTest() {
    const title = testTitle.value.trim()
    if (!title) {
      testError.value = t('settings.washTab.testerEmptyTitle')
      return
    }
    testLoading.value = true
    testError.value = ''
    try {
      const payload = {
        title,
        group_name: testGroupName.value.trim(),
        compare_title: testCompareTitle.value.trim(),
        config: {
          ...cloneConfig(config.value),
          subgroup_weights: config.value.subgroup_weights.filter(r => r.name.trim() !== ''),
          source_weights: config.value.source_weights.filter(r => r.name.trim() !== ''),
          resolution_weights: config.value.resolution_weights.filter(r => r.name.trim() !== ''),
          codec_weights: config.value.codec_weights.filter(r => r.name.trim() !== ''),
          subtitle_weights: config.value.subtitle_weights.filter(r => r.name.trim() !== ''),
        },
      }
      const { data } = await request.post<WashScoreResult>('/wash/score', payload)
      testResult.value = data
    } catch (e: any) {
      testError.value = e?.response?.data?.error || e?.message || t('settings.washTab.testerFailed')
    } finally {
      testLoading.value = false
    }
  }

  async function fetchAudits(status = auditStatusFilter.value) {
    auditStatusFilter.value = status
    const seq = ++auditFetchSeq
    auditsLoading.value = true
    auditsError.value = ''
    try {
      const params: Record<string, string | number> = { limit: 50 }
      if (status) params.status = status
      const { data } = await request.get<{
        items?: WashAuditItem[]
        total?: number
        pending_cleanup_count?: number
        stats?: Record<string, number>
      }>('/wash/audits', { params })
      if (seq !== auditFetchSeq) return
      audits.value = Array.isArray(data?.items) ? data.items : []
      auditTotal.value = Number(data?.total || 0)
      pendingCleanupCount.value = Number(data?.pending_cleanup_count || 0)
      if (data?.stats) {
        auditStats.value = {
          dry_run: Number(data.stats.dry_run || 0),
          upgraded: Number(data.stats.upgraded || 0),
          pending_cleanup: Number(data.stats.pending_cleanup || 0),
          cleaned: Number(data.stats.cleaned || 0),
          failed: Number(data.stats.failed || 0),
        }
      }
    } catch (e: any) {
      if (seq !== auditFetchSeq) return
      auditsError.value = e?.response?.data?.error || e?.message || t('settings.washTab.auditLoadFailed')
    } finally {
      if (seq === auditFetchSeq) {
        auditsLoading.value = false
        hasLoadedAudits.value = true
      }
    }
  }

  async function executeImmediateCleanup(id: number) {
    if (actionBusyId.value !== null) return
    confirmingCleanupId.value = null
    actionBusyId.value = id
    auditsError.value = ''
    try {
      const { data } = await request.post<WashAuditItem>(`/wash/audits/${id}/cleanup`, {})
      audits.value = audits.value.map(item => (item.id === id ? data : item))
      window.showToast?.(t('settings.washTab.cleanupNowSuccess'), 'success')
      await fetchAudits(auditStatusFilter.value)
    } catch (e: any) {
      auditsError.value = e?.response?.data?.error || e?.message || t('settings.washTab.cleanupNowFailed')
      window.showToast?.(auditsError.value, 'error')
    } finally {
      actionBusyId.value = null
    }
  }

  async function requestImmediateCleanup(id: number) {
    if (actionBusyId.value !== null) return
    if (confirmingCleanupId.value !== id) {
      confirmingCleanupId.value = id
      return
    }
    await executeImmediateCleanup(id)
  }

  async function cancelPendingCleanup(id: number) {
    if (actionBusyId.value !== null) return
    confirmingCleanupId.value = null
    actionBusyId.value = id
    auditsError.value = ''
    try {
      const { data } = await request.post<WashAuditItem>(`/wash/audits/${id}/cancel`, {})
      audits.value = audits.value.map(item => (item.id === id ? data : item))
      window.showToast?.(t('settings.washTab.cancelCleanupSuccess'), 'info')
      await fetchAudits(auditStatusFilter.value)
    } catch (e: any) {
      auditsError.value = e?.response?.data?.error || e?.message || t('settings.washTab.cancelCleanupFailed')
      window.showToast?.(auditsError.value, 'error')
    } finally {
      actionBusyId.value = null
    }
  }

  onMounted(() => {
    void fetchConfig()
    void fetchAudits()
  })

  onUnmounted(() => {
    clearSavedTimer()
  })

  return {
    config,
    defaults,
    loadingConfig,
    hasLoadedConfig,
    savingConfig,
    configSaved,
    configError,
    activeWeightTab,
    weightTabs,
    activeWeightRules,
    testTitle,
    testCompareTitle,
    testGroupName,
    testLoading,
    testError,
    testResult,
    audits,
    auditTotal,
    pendingCleanupCount,
    auditStats,
    auditStatusFilter,
    auditsLoading,
    hasLoadedAudits,
    auditsError,
    actionBusyId,
    confirmingCleanupId,
    formatAliases,
    parseAliases,
    updateRuleAliases,
    statusBadgeClass,
    formatDateTime,
    moveSubgroup,
    addSubgroup,
    removeSubgroup,
    addActiveDimensionRule,
    removeActiveDimensionRule,
    fetchConfig,
    saveConfig,
    resetToDefaults,
    runScoreTest,
    fetchAudits,
    executeImmediateCleanup,
    requestImmediateCleanup,
    cancelPendingCleanup,
  }
}
