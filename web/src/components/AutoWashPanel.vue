<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Ban,
  Check,
  Clock,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Zap,
} from 'lucide-vue-next'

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

type WeightDimensionKey = 'source_weights' | 'resolution_weights' | 'codec_weights' | 'subtitle_weights'

const { t } = useI18n()

function createFallbackConfig(): WashConfig {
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

function cloneConfig(src: WashConfig): WashConfig {
  return JSON.parse(JSON.stringify(src))
}

function normalizeRules(list: WeightedRule[] | undefined): WeightedRule[] {
  if (!Array.isArray(list)) return []
  return list.map(r => ({
    name: String(r.name || ''),
    aliases: Array.isArray(r.aliases) ? r.aliases.map(a => String(a)) : [],
    all_keywords: Array.isArray(r.all_keywords) ? r.all_keywords.map(k => String(k)) : [],
    score: Number.isFinite(Number(r.score)) ? Number(r.score) : 0,
  }))
}

function hydrateConfig(raw: Partial<WashConfig> | undefined): WashConfig {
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
const auditsError = ref('')
const actionBusyId = ref<number | null>(null)

let configFetchSeq = 0
let auditFetchSeq = 0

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

function formatAliases(aliases?: string[]): string {
  return Array.isArray(aliases) ? aliases.join(', ') : ''
}

function parseAliases(raw: string): string[] {
  return raw
    .split(/[,，/]/)
    .map(s => s.trim())
    .filter(Boolean)
}

function updateRuleAliases(list: WeightedRule[], idx: number, raw: string) {
  if (!list[idx]) return
  list[idx].aliases = parseAliases(raw)
}

function moveSubgroup(idx: number, delta: -1 | 1) {
  const list = config.value.subgroup_weights
  const target = idx + delta
  if (idx < 0 || idx >= list.length || target < 0 || target >= list.length) return
  const next = [...list]
  const currentItem = next[idx]
  const targetItem = next[target]
  // 交换顺位并同步交换分值，使上移即提权、下移即降权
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
    setTimeout(() => {
      configSaved.value = false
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
    }
  }
}

async function executeImmediateCleanup(id: number) {
  if (actionBusyId.value !== null) return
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

async function cancelPendingCleanup(id: number) {
  if (actionBusyId.value !== null) return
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

function statusBadgeClass(status: string): string {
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

function formatDateTime(raw?: string | null): string {
  if (!raw) return '-'
  const dt = new Date(raw)
  if (Number.isNaN(dt.getTime())) return raw
  return dt.toLocaleString()
}

onMounted(() => {
  fetchConfig()
  fetchAudits()
})
</script>

<template>
  <div class="space-y-5">
    <!-- 1. 热切换全局策略与旧版清理配置 -->
    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2 flex-wrap">
            <SlidersHorizontal :size="16" class="text-[var(--v2-accent)]" />
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.title') }}</h3>
            <span
              class="v2-pill text-[10px] font-semibold"
              :class="config.enabled ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'"
            >
              {{ config.enabled ? t('settings.washTab.statusEnabled') : t('settings.washTab.statusDisabled') }}
            </span>
            <span v-if="config.dry_run" class="v2-pill text-[10px] font-semibold text-purple-300">
              {{ t('settings.washTab.dryRunBadge') }}
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.desc') }}</p>
        </div>

        <div class="flex flex-wrap items-center gap-2 shrink-0">
          <button
            type="button"
            class="v2-btn v2-btn-ghost v2-btn-sm"
            :disabled="savingConfig || loadingConfig"
            @click="resetToDefaults"
          >
            <RotateCcw :size="13" />
            <span>{{ t('settings.washTab.resetDefaults') }}</span>
          </button>
          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm"
            :disabled="savingConfig || loadingConfig"
            @click="saveConfig"
          >
            <RefreshCw v-if="savingConfig" :size="13" class="animate-spin" />
            <Check v-else :size="13" />
            <span>{{ configSaved ? t('settings.washTab.savedSuccess') : t('settings.washTab.saveHot') }}</span>
          </button>
        </div>
      </div>

      <div v-if="configError" class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <AlertCircle :size="14" class="shrink-0" />
          <span>{{ configError }}</span>
        </div>
        <button
          type="button"
          data-testid="auto-wash-config-retry"
          class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
          :disabled="loadingConfig"
          @click="fetchConfig"
        >
          <RefreshCw :size="12" :class="{ 'animate-spin': loadingConfig }" />
          <span>{{ t('settings.washTab.retry') }}</span>
        </button>
      </div>

      <div
        v-if="loadingConfig && !hasLoadedConfig"
        data-testid="auto-wash-skeleton"
        class="grid grid-cols-1 md:grid-cols-2 gap-3.5"
      >
        <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-2.5 animate-pulse">
          <div class="h-4 w-32 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3 w-52 max-w-full rounded bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>

      <!-- 主开关与 Dry-Run 预演开关 -->
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3.5">
        <div class="v2-panel-muted p-4 flex items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="text-xs font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.enableLabel') }}</div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.enableDesc') }}</p>
          </div>
          <input v-model="config.enabled" type="checkbox" class="toggle toggle-primary shrink-0" />
        </div>

        <div class="v2-panel-muted p-4 flex items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="text-xs font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.dryRunLabel') }}</div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.dryRunDesc') }}</p>
          </div>
          <input v-model="config.dry_run" type="checkbox" class="toggle toggle-secondary shrink-0" />
        </div>
      </div>

      <!-- 最小提分防抖阈值 + 旧版清理策略 -->
      <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <div class="v2-panel-muted p-4 space-y-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink)]">{{ t('settings.washTab.minScoreDeltaLabel') }}</label>
          <input
            v-model.number="config.min_score_delta"
            type="number"
            min="0"
            max="10000"
            class="v2-input font-mono text-xs"
          />
          <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ t('settings.washTab.minScoreDeltaHint') }}</p>
        </div>

        <div class="v2-panel-muted p-4 space-y-2 lg:col-span-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink)]">{{ t('settings.washTab.cleanupPolicyLabel') }}</label>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <button
              type="button"
              class="text-left p-3 rounded-lg border transition-colors"
              :class="config.cleanup_policy === 'delayed'
                ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/10'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface)] hover:border-[var(--v2-ink-subtle)]'"
              @click="config.cleanup_policy = 'delayed'"
            >
              <div class="flex items-center gap-2 text-xs font-bold text-[var(--v2-ink)]">
                <Clock :size="14" class="text-amber-400" />
                <span>{{ t('settings.washTab.policyDelayed') }}</span>
              </div>
              <p class="text-[11px] text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.policyDelayedDesc') }}</p>
            </button>

            <button
              type="button"
              class="text-left p-3 rounded-lg border transition-colors"
              :class="config.cleanup_policy === 'immediate'
                ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/10'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface)] hover:border-[var(--v2-ink-subtle)]'"
              @click="config.cleanup_policy = 'immediate'"
            >
              <div class="flex items-center gap-2 text-xs font-bold text-[var(--v2-ink)]">
                <Zap :size="14" class="text-emerald-400" />
                <span>{{ t('settings.washTab.policyImmediate') }}</span>
              </div>
              <p class="text-[11px] text-[var(--v2-ink-muted)] mt-1">{{ t('settings.washTab.policyImmediateDesc') }}</p>
            </button>
          </div>

          <div v-if="config.cleanup_policy === 'delayed'" class="pt-2 flex flex-wrap items-center gap-3">
            <label class="text-xs font-medium text-[var(--v2-ink-muted)]">{{ t('settings.washTab.delayHoursLabel') }}</label>
            <input
              v-model.number="config.cleanup_delay_hours"
              type="number"
              min="1"
              max="720"
              class="v2-input font-mono text-xs w-28"
            />
            <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ t('settings.washTab.delayHoursHint') }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- 2. 字幕组顺位权重 & 画质/来源/编码/字幕评分维度 -->
    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
        <div>
          <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.subgroupTitle') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.subgroupDesc') }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="addSubgroup">
          <Plus :size="13" />
          <span>{{ t('settings.washTab.addRule') }}</span>
        </button>
      </div>

      <div v-if="config.subgroup_weights.length === 0" class="v2-panel-muted p-4 text-center text-xs text-[var(--v2-ink-muted)]">
        {{ t('settings.washTab.rulesEmpty') }}
      </div>
      <div v-else class="space-y-2">
        <div
          v-for="(rule, idx) in config.subgroup_weights"
          :key="`sg-${idx}`"
          class="v2-panel-muted p-3 grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center"
        >
          <div class="md:col-span-1 flex items-center gap-1">
            <span class="font-mono text-xs font-bold text-[var(--v2-accent)] w-5">#{{ idx + 1 }}</span>
            <button type="button" class="v2-btn v2-btn-ghost p-1" :disabled="idx === 0" @click="moveSubgroup(idx, -1)">
              <ArrowUp :size="13" />
            </button>
            <button type="button" class="v2-btn v2-btn-ghost p-1" :disabled="idx === config.subgroup_weights.length - 1" @click="moveSubgroup(idx, 1)">
              <ArrowDown :size="13" />
            </button>
          </div>
          <div class="md:col-span-3">
            <input
              v-model="rule.name"
              type="text"
              class="v2-input text-xs"
              :placeholder="t('settings.washTab.ruleNamePlaceholder')"
            />
          </div>
          <div class="md:col-span-5">
            <input
              :value="formatAliases(rule.aliases)"
              type="text"
              class="v2-input text-xs font-mono"
              :placeholder="t('settings.washTab.aliasesPlaceholder')"
              @input="updateRuleAliases(config.subgroup_weights, idx, ($event.target as HTMLInputElement).value)"
            />
          </div>
          <div class="md:col-span-2">
            <input
              v-model.number="rule.score"
              type="number"
              class="v2-input text-xs font-mono"
              :placeholder="t('settings.washTab.scorePlaceholder')"
            />
          </div>
          <div class="md:col-span-1 flex justify-end">
            <button type="button" class="v2-btn v2-btn-ghost p-1.5 text-red-400" @click="removeSubgroup(idx)">
              <Trash2 :size="14" />
            </button>
          </div>
        </div>
      </div>

      <!-- 来源/分辨率/编码/字幕语言评分维度切换 -->
      <div class="pt-3 border-t border-[var(--v2-border)] space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="tab in weightTabs"
              :key="tab.key"
              type="button"
              class="v2-btn v2-btn-sm"
              :class="activeWeightTab === tab.key ? 'v2-btn-primary' : 'v2-btn-ghost'"
              @click="activeWeightTab = tab.key"
            >
              {{ tab.label }}
            </button>
          </div>
          <button type="button" class="v2-btn v2-btn-sm" @click="addActiveDimensionRule">
            <Plus :size="13" />
            <span>{{ t('settings.washTab.addRule') }}</span>
          </button>
        </div>

        <div v-if="activeWeightRules.length === 0" class="v2-panel-muted p-4 text-center text-xs text-[var(--v2-ink-muted)]">
          {{ t('settings.washTab.rulesEmpty') }}
        </div>
        <div v-else class="space-y-2">
          <div
            v-for="(rule, idx) in activeWeightRules"
            :key="`${activeWeightTab}-${idx}`"
            class="v2-panel-muted p-3 grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center"
          >
            <div class="md:col-span-3">
              <input v-model="rule.name" type="text" class="v2-input text-xs" :placeholder="t('settings.washTab.ruleNamePlaceholder')" />
            </div>
            <div class="md:col-span-6">
              <input
                :value="formatAliases(rule.aliases)"
                type="text"
                class="v2-input text-xs font-mono"
                :placeholder="t('settings.washTab.aliasesPlaceholder')"
                @input="updateRuleAliases(activeWeightRules, idx, ($event.target as HTMLInputElement).value)"
              />
            </div>
            <div class="md:col-span-2">
              <input v-model.number="rule.score" type="number" class="v2-input text-xs font-mono" />
            </div>
            <div class="md:col-span-1 flex justify-end">
              <button type="button" class="v2-btn v2-btn-ghost p-1.5 text-red-400" @click="removeActiveDimensionRule(idx)">
                <Trash2 :size="14" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 3. 实时标题打分测试器 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <div class="flex items-center gap-2">
          <Sparkles :size="15" class="text-[var(--v2-accent)]" />
          <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.testerTitle') }}</h3>
        </div>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.testerDesc') }}</p>
      </div>

      <div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
        <div class="space-y-1.5">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.testerCandidateLabel') }}</label>
          <input
            v-model="testTitle"
            type="text"
            class="v2-input font-mono text-xs"
            :placeholder="t('settings.washTab.testerCandidatePlaceholder')"
            @keydown.enter="runScoreTest"
          />
        </div>
        <div class="space-y-1.5">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.testerCompareLabel') }}</label>
          <input
            v-model="testCompareTitle"
            type="text"
            class="v2-input font-mono text-xs"
            :placeholder="t('settings.washTab.testerComparePlaceholder')"
            @keydown.enter="runScoreTest"
          />
        </div>
      </div>

      <div class="flex items-center gap-2.5">
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="testLoading" @click="runScoreTest">
          <RefreshCw v-if="testLoading" :size="13" class="animate-spin" />
          <Play v-else :size="13" />
          <span>{{ testLoading ? t('settings.washTab.testing') : t('settings.washTab.testBtn') }}</span>
        </button>
      </div>

      <div v-if="testError" class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex items-center gap-2">
        <AlertCircle :size="14" />
        <span>{{ testError }}</span>
      </div>

      <div v-if="testResult" class="v2-panel-muted p-4 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <span class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.totalScoreLabel') }}</span>
            <span class="text-lg font-extrabold font-mono text-[var(--v2-accent)]">{{ testResult.breakdown.total_score }}</span>
          </div>
          <div v-if="testResult.comparison" class="flex items-center gap-2 flex-wrap">
            <span
              class="px-2.5 py-1 rounded-full text-xs font-bold border"
              :class="testResult.comparison.should_upgrade
                ? 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30'
                : 'bg-amber-500/15 text-amber-400 border-amber-500/30'"
            >
              {{ testResult.comparison.should_upgrade ? t('settings.washTab.wouldUpgrade') : t('settings.washTab.wouldSkip') }}
              ({{ testResult.comparison.score_delta >= 0 ? '+' : '' }}{{ testResult.comparison.score_delta }})
            </span>
            <span class="text-xs text-[var(--v2-ink-muted)]">{{ testResult.comparison.reason }}</span>
          </div>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-5 gap-2.5">
          <div
            v-for="dim in [testResult.breakdown.subgroup, testResult.breakdown.source, testResult.breakdown.resolution, testResult.breakdown.codec, testResult.breakdown.subtitle]"
            :key="dim.dimension"
            class="p-2.5 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]"
          >
            <div class="text-[10px] uppercase tracking-wider text-[var(--v2-ink-subtle)]">{{ dim.dimension }}</div>
            <div class="text-xs font-bold text-[var(--v2-ink)] truncate mt-0.5">{{ dim.rule_name || '-' }}</div>
            <div class="text-xs font-mono font-semibold text-emerald-400 mt-0.5">+{{ dim.score }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- 4. 洗版历史与待清理队列审计面板 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2 flex-wrap">
            <ShieldCheck :size="16" class="text-emerald-400" />
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.auditTitle') }}</h3>
            <span v-if="pendingCleanupCount > 0" class="v2-pill text-[10px] font-semibold text-amber-400">
              {{ t('settings.washTab.pendingBadge', { count: pendingCleanupCount }) }}
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.auditDesc') }}</p>
        </div>

        <button type="button" class="v2-btn v2-btn-sm shrink-0" :disabled="auditsLoading" @click="fetchAudits(auditStatusFilter)">
          <RefreshCw :size="13" :class="auditsLoading ? 'animate-spin' : ''" />
          <span>{{ t('settings.washTab.refreshAudits') }}</span>
        </button>
      </div>

      <!-- 状态筛选栏 -->
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="st in ['', 'pending_cleanup', 'cleaned', 'upgraded', 'dry_run', 'failed']"
          :key="st || 'all'"
          type="button"
          class="v2-btn v2-btn-sm text-xs"
          :class="auditStatusFilter === st ? 'v2-btn-primary' : 'v2-btn-ghost'"
          @click="fetchAudits(st)"
        >
          <span>{{ st ? t(`settings.washTab.statuses.${st}`) : t('settings.washTab.statuses.all') }}</span>
          <span v-if="st" class="font-mono text-[10px] opacity-80">({{ auditStats[st] || 0 }})</span>
        </button>
      </div>

      <div v-if="auditsError" class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <AlertCircle :size="14" class="shrink-0" />
          <span>{{ auditsError }}</span>
        </div>
        <button
          type="button"
          data-testid="auto-wash-audits-retry"
          class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
          :disabled="auditsLoading"
          @click="fetchAudits(auditStatusFilter)"
        >
          <RefreshCw :size="12" :class="{ 'animate-spin': auditsLoading }" />
          <span>{{ t('settings.washTab.retry') }}</span>
        </button>
      </div>

      <div v-if="audits.length === 0 && !auditsLoading" class="v2-panel-muted p-6 text-center text-xs text-[var(--v2-ink-muted)]">
        {{ t('settings.washTab.auditEmpty') }}
      </div>

      <div v-else class="space-y-2.5">
        <div
          v-for="item in audits"
          :key="item.id"
          class="v2-panel-muted p-3.5 space-y-2"
        >
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 flex-wrap">
              <span class="text-xs font-bold text-[var(--v2-ink)]">
                {{ item.subscription_title || `#${item.subscription_id}` }}
              </span>
              <span class="v2-pill font-mono text-[10px]">S{{ String(item.season).padStart(2, '0') }}E{{ item.episode_number }}</span>
              <span class="px-2 py-0.5 rounded-full text-[10px] font-bold border" :class="statusBadgeClass(item.status)">
                {{ t(`settings.washTab.statuses.${item.status}`) }}
              </span>
              <span class="font-mono text-xs font-bold text-emerald-400">
                {{ item.old_score }} → {{ item.new_score }} (+{{ item.score_delta }})
              </span>
            </div>

            <div class="flex items-center gap-2">
              <template v-if="item.status === 'pending_cleanup'">
                <button
                  type="button"
                  class="v2-btn v2-btn-sm bg-emerald-500/15 text-emerald-400 border border-emerald-500/30 hover:bg-emerald-500/25"
                  :disabled="actionBusyId === item.id"
                  @click="executeImmediateCleanup(item.id)"
                >
                  <Trash2 :size="12" />
                  <span>{{ t('settings.washTab.cleanupNow') }}</span>
                </button>
                <button
                  type="button"
                  class="v2-btn v2-btn-ghost v2-btn-sm"
                  :disabled="actionBusyId === item.id"
                  @click="cancelPendingCleanup(item.id)"
                >
                  <Ban :size="12" />
                  <span>{{ t('settings.washTab.cancelCleanup') }}</span>
                </button>
              </template>
              <span class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">{{ formatDateTime(item.created_at) }}</span>
            </div>
          </div>

          <div class="grid grid-cols-1 lg:grid-cols-2 gap-2 text-[11px] font-mono">
            <div class="p-2 rounded bg-[var(--v2-surface)] border border-[var(--v2-border)] truncate" :title="item.old_title">
              <span class="text-[var(--v2-ink-subtle)] mr-1.5">OLD:</span>
              <span class="text-[var(--v2-ink-muted)]">{{ item.old_title }}</span>
            </div>
            <div class="p-2 rounded bg-[var(--v2-surface)] border border-[var(--v2-border)] truncate" :title="item.new_title">
              <span class="text-emerald-400 mr-1.5">NEW:</span>
              <span class="text-[var(--v2-ink)]">{{ item.new_title }}</span>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[var(--v2-ink-muted)]">
            <span v-if="item.cleanup_after && item.status === 'pending_cleanup'">
              {{ t('settings.washTab.scheduledAt', { time: formatDateTime(item.cleanup_after) }) }}
            </span>
            <span v-if="item.reason">{{ item.reason }}</span>
            <span v-if="item.error_msg" class="text-red-400">{{ item.error_msg }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
