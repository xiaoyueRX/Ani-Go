<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import {
  BellRing,
  Check,
  CheckCircle2,
  Clock,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  Send,
  ShieldAlert,
  Trash2,
  X,
  XCircle,
} from 'lucide-vue-next'

export type ChannelType = 'qqbot' | 'webhook' | 'telegram' | 'wecom' | 'feishu' | 'bark'

export interface NotificationChannelItem {
  id: number
  name: string
  type: ChannelType
  enabled: boolean
  config: Record<string, any>
  configured_secrets?: string[]
  endpoint_hint?: string
  events: string[]
  created_at?: string
  updated_at?: string
}

export interface NotificationEventMeta {
  type: string
  category: string
  default_severity: string
  label_zh: string
  label_en: string
}

export interface NotificationTestResult {
  success: boolean
  channel_id: number
  channel_name: string
  channel_type: string
  event_type: string
  latency_ms: number
  error?: string
}

interface HeaderPair {
  key: string
  value: string
}

const DEFAULT_EVENTS: NotificationEventMeta[] = [
  { type: 'media.imported', category: 'media', default_severity: 'info', label_zh: '新番入库', label_en: 'Media Imported' },
  { type: 'media.washed', category: 'media', default_severity: 'info', label_zh: '自动洗版替换', label_en: 'Auto Wash Replaced' },
  { type: 'relay.transferred', category: 'relay', default_severity: 'info', label_zh: '慢种中转回传', label_en: 'Relay Transferred' },
  { type: 'fault.bgm_token_401', category: 'fault', default_severity: 'error', label_zh: 'BGM Token 失效 (401)', label_en: 'BGM Token Invalid (401)' },
  { type: 'fault.not_in_qb', category: 'fault', default_severity: 'warning', label_zh: '推送种子不在 qB', label_en: 'Torrent Missing in qB' },
  { type: 'fault.queue_stalled', category: 'fault', default_severity: 'warning', label_zh: '队列堵塞 / 死种', label_en: 'Queue Stalled / Dead Torrent' },
  { type: 'system.test', category: 'system', default_severity: 'info', label_zh: '测试事件', label_en: 'Test Event' },
]

const CHANNEL_TYPES: ChannelType[] = ['qqbot', 'webhook', 'telegram', 'wecom', 'feishu', 'bark']
const SECRET_PLACEHOLDER = '********'

const { t, te, locale } = useI18n()

const loading = ref(false)
const loadError = ref('')
const channels = ref<NotificationChannelItem[]>([])
const eventTypes = ref<NotificationEventMeta[]>([...DEFAULT_EVENTS])
const cooldownSeconds = ref<number>(1800)
const savingCooldown = ref(false)

const togglingIds = ref<Record<number, boolean>>({})
const testingId = ref<number | null>(null)
const testFeedback = ref<Record<number, NotificationTestResult>>({})

const editorOpen = ref(false)
const savingChannel = ref(false)
const formError = ref('')
const editingChannel = ref<NotificationChannelItem | null>(null)

const formName = ref('')
const formType = ref<ChannelType>('webhook')
const formEnabled = ref(true)
const formEvents = ref<string[]>([])
const formConfig = ref<Record<string, string>>({})
const formHeaders = ref<HeaderPair[]>([])
const formClearSecret = ref(false)

type QQBindPhase = 'idle' | 'loading' | 'waiting' | 'scanned' | 'bound' | 'expired' | 'error'
const qqBindPhase = ref<QQBindPhase>('idle')
const qqBindQrImage = ref('')
const qqBindQrUrl = ref('')
const qqBindMessage = ref('')
let qqBindTimer: ReturnType<typeof setInterval> | null = null
let qqBindSeq = 0
let qqBindPolling = false

function stopQQBindPolling(resetState = false) {
  qqBindSeq += 1
  qqBindPolling = false
  if (qqBindTimer !== null) {
    clearInterval(qqBindTimer)
    qqBindTimer = null
  }
  if (resetState) {
    qqBindPhase.value = 'idle'
    qqBindQrImage.value = ''
    qqBindQrUrl.value = ''
    qqBindMessage.value = ''
  }
}

async function startQQBind() {
  stopQQBindPolling(false)
  const seq = qqBindSeq
  qqBindPhase.value = 'loading'
  qqBindMessage.value = ''
  qqBindQrImage.value = ''
  qqBindQrUrl.value = ''

  let sessionId = ''
  try {
    const { data } = await request.post('/notifications/qq/bind/start')
    if (seq !== qqBindSeq) return
    sessionId = String(data?.session_id || '')
    qqBindQrImage.value = String(data?.qr_image || '')
    qqBindQrUrl.value = String(data?.qr_url || '')
    if (!sessionId || !qqBindQrImage.value) {
      throw new Error(t('notifyCenter.qqBind.startFailed'))
    }
    qqBindPhase.value = 'waiting'
  } catch (err: any) {
    if (seq !== qqBindSeq) return
    qqBindPhase.value = 'error'
    qqBindMessage.value = err?.response?.data?.error || err?.message || t('notifyCenter.qqBind.startFailed')
    return
  }

  qqBindTimer = setInterval(async () => {
    if (seq !== qqBindSeq || qqBindPolling) return
    qqBindPolling = true
    try {
      const { data } = await request.post('/notifications/qq/bind/poll', { session_id: sessionId })
      if (seq !== qqBindSeq) return
      const state = String(data?.state || 'waiting')
      if (state === 'bound' && data?.app_id && data?.app_secret && data?.user_openid) {
        stopQQBindPolling(false)
        formConfig.value.app_id = String(data.app_id)
        formConfig.value.app_secret = String(data.app_secret)
        formConfig.value.user_openid = String(data.user_openid)
        if (!formName.value.trim()) {
          formName.value = t('notifyCenter.qqBind.defaultChannelName')
        }
        qqBindPhase.value = 'bound'
        qqBindQrImage.value = ''
        qqBindMessage.value = t('notifyCenter.qqBind.boundSuccess')
        notifyToast(t('notifyCenter.qqBind.boundSuccess'), 'success')
      } else if (state === 'scanned') {
        qqBindPhase.value = 'scanned'
        qqBindMessage.value = ''
      } else if (state === 'expired') {
        stopQQBindPolling(false)
        qqBindPhase.value = 'expired'
        qqBindMessage.value = String(data?.message || t('notifyCenter.qqBind.expired'))
      } else if (state === 'error') {
        stopQQBindPolling(false)
        qqBindPhase.value = 'error'
        qqBindMessage.value = String(data?.message || t('notifyCenter.qqBind.pollFailed'))
      } else {
        qqBindPhase.value = 'waiting'
      }
    } catch {
      // 单次网络抖动不中断轮询
    } finally {
      qqBindPolling = false
    }
  }, 2500)
}

function notifyToast(message: string, type: 'success' | 'error' | 'info' = 'success') {
  if (typeof window !== 'undefined' && typeof window.showToast === 'function') {
    window.showToast(message, type)
  }
}

function eventLabel(evType: string): string {
  const key = `notifyCenter.events.${evType}`
  if (te && te(key)) {
    return t(key)
  }
  const found = eventTypes.value.find(item => item.type === evType)
  if (found) {
    return locale.value === 'zh' ? found.label_zh : found.label_en
  }
  return evType
}

function channelTypeLabel(chType: string): string {
  const key = `notifyCenter.channelTypes.${chType}`
  if (te && te(key)) {
    return t(key)
  }
  return chType
}

function hasStoredSecret(field: string): boolean {
  if (!editingChannel.value || editingChannel.value.type !== formType.value) return false
  return Boolean(editingChannel.value.configured_secrets?.includes(field))
}

async function loadAll() {
  loading.value = true
  loadError.value = ''
  try {
    const { data } = await request.get('/notifications/channels')
    channels.value = Array.isArray(data?.channels) ? data.channels : []
    if (Array.isArray(data?.event_types) && data.event_types.length > 0) {
      eventTypes.value = data.event_types
    }
    if (typeof data?.cooldown_seconds === 'number') {
      cooldownSeconds.value = data.cooldown_seconds
    }
  } catch (err: any) {
    loadError.value = err?.response?.data?.error || t('notifyCenter.loadFailed')
  } finally {
    loading.value = false
  }
}

async function saveCooldown() {
  const raw = cooldownSeconds.value as unknown
  if (raw === '' || raw === null || raw === undefined) {
    notifyToast(t('notifyCenter.cooldownInvalid'), 'error')
    return
  }
  const val = Number(raw)
  if (!Number.isInteger(val) || val < 0 || val > 604800) {
    notifyToast(t('notifyCenter.cooldownInvalid'), 'error')
    return
  }
  savingCooldown.value = true
  try {
    const { data } = await request.put('/notifications/config', { cooldown_seconds: val })
    if (typeof data?.cooldown_seconds === 'number') {
      cooldownSeconds.value = data.cooldown_seconds
    }
    notifyToast(t('notifyCenter.cooldownSaved'), 'success')
  } catch (err: any) {
    notifyToast(err?.response?.data?.error || t('notifyCenter.saveFailed'), 'error')
  } finally {
    savingCooldown.value = false
  }
}

function resetConfigForType(chType: ChannelType, existing?: NotificationChannelItem | null) {
  const cfg = existing && existing.type === chType ? (existing.config || {}) : {}
  formClearSecret.value = false
  if (chType === 'qqbot') {
    formConfig.value = {
      app_id: String(cfg.app_id || ''),
      app_secret: '',
      user_openid: String(cfg.user_openid || ''),
    }
    formHeaders.value = []
  } else if (chType === 'webhook') {
    formConfig.value = {
      url: String(cfg.url || ''),
      secret: '',
    }
    const headersObj = cfg.headers && typeof cfg.headers === 'object' ? cfg.headers : {}
    formHeaders.value = Object.entries(headersObj).map(([k, v]) => ({
      key: String(k),
      value: String(v ?? ''),
    }))
  } else if (chType === 'telegram') {
    formConfig.value = {
      bot_token: '',
      chat_id: String(cfg.chat_id || ''),
      api_base: String(cfg.api_base || ''),
    }
    formHeaders.value = []
  } else if (chType === 'wecom') {
    formConfig.value = {
      webhook_url: '',
    }
    formHeaders.value = []
  } else if (chType === 'feishu') {
    formConfig.value = {
      webhook_url: '',
      secret: '',
    }
    formHeaders.value = []
  } else {
    formConfig.value = {
      push_url: '',
      group: String(cfg.group || 'Ani-Go'),
      sound: String(cfg.sound || ''),
      icon: String(cfg.icon || ''),
    }
    formHeaders.value = []
  }
}

function openCreateModal() {
  stopQQBindPolling(true)
  editingChannel.value = null
  formError.value = ''
  formName.value = ''
  formType.value = 'webhook'
  formEnabled.value = true
  formEvents.value = eventTypes.value
    .filter(ev => ev.type !== 'system.test')
    .map(ev => ev.type)
  resetConfigForType('webhook', null)
  editorOpen.value = true
}

function openEditModal(ch: NotificationChannelItem) {
  stopQQBindPolling(true)
  editingChannel.value = ch
  formError.value = ''
  formName.value = ch.name
  formType.value = ch.type
  formEnabled.value = ch.enabled
  formEvents.value = Array.isArray(ch.events) ? [...ch.events] : []
  resetConfigForType(ch.type, ch)
  editorOpen.value = true
}

function onChannelTypeChange(nextType: ChannelType) {
  stopQQBindPolling(true)
  formType.value = nextType
  resetConfigForType(nextType, editingChannel.value)
}

function closeEditor() {
  stopQQBindPolling(true)
  editorOpen.value = false
  formError.value = ''
}

function toggleEventInForm(evType: string) {
  if (formEvents.value.includes(evType)) {
    formEvents.value = formEvents.value.filter(e => e !== evType)
  } else {
    formEvents.value = [...formEvents.value, evType]
  }
}

function selectEventPreset(preset: 'all' | 'faults' | 'media' | 'clear') {
  if (preset === 'clear') {
    formEvents.value = []
  } else if (preset === 'all') {
    formEvents.value = eventTypes.value.map(e => e.type)
  } else if (preset === 'faults') {
    formEvents.value = eventTypes.value.filter(e => e.category === 'fault').map(e => e.type)
  } else {
    formEvents.value = eventTypes.value.filter(e => e.category === 'media' || e.category === 'relay').map(e => e.type)
  }
}

function addHeaderRow() {
  formHeaders.value = [...formHeaders.value, { key: '', value: '' }]
}

function removeHeaderRow(idx: number) {
  formHeaders.value = formHeaders.value.filter((_, i) => i !== idx)
}

function buildConfigPayload(): Record<string, any> {
  const chType = formType.value
  const isSameEdit = Boolean(editingChannel.value && editingChannel.value.type === chType)
  const payload: Record<string, any> = {}

  if (chType === 'qqbot') {
    payload.app_id = (formConfig.value.app_id || '').trim()
    payload.user_openid = (formConfig.value.user_openid || '').trim()
    const sec = (formConfig.value.app_secret || '').trim()
    if (sec) {
      payload.app_secret = sec
    } else if (isSameEdit && hasStoredSecret('app_secret')) {
      payload.app_secret = SECRET_PLACEHOLDER
    }
  } else if (chType === 'webhook') {
    payload.url = (formConfig.value.url || '').trim()
    const sec = (formConfig.value.secret || '').trim()
    if (formClearSecret.value) {
      payload.clear_secret = true
    } else if (sec) {
      payload.secret = sec
    } else if (isSameEdit && hasStoredSecret('secret')) {
      payload.secret = SECRET_PLACEHOLDER
    }
    const headers: Record<string, string> = {}
    for (const pair of formHeaders.value) {
      const k = pair.key.trim()
      if (k) headers[k] = pair.value.trim()
    }
    payload.headers = headers
  } else if (chType === 'telegram') {
    payload.chat_id = (formConfig.value.chat_id || '').trim()
    const apiBase = (formConfig.value.api_base || '').trim()
    if (apiBase) payload.api_base = apiBase
    const tok = (formConfig.value.bot_token || '').trim()
    if (tok) {
      payload.bot_token = tok
    } else if (isSameEdit && hasStoredSecret('bot_token')) {
      payload.bot_token = SECRET_PLACEHOLDER
    }
  } else if (chType === 'wecom') {
    const url = (formConfig.value.webhook_url || '').trim()
    if (url) {
      payload.webhook_url = url
    } else if (isSameEdit && hasStoredSecret('webhook_url')) {
      payload.webhook_url = SECRET_PLACEHOLDER
    }
  } else if (chType === 'feishu') {
    const url = (formConfig.value.webhook_url || '').trim()
    if (url) {
      payload.webhook_url = url
    } else if (isSameEdit && hasStoredSecret('webhook_url')) {
      payload.webhook_url = SECRET_PLACEHOLDER
    }
    const sec = (formConfig.value.secret || '').trim()
    if (formClearSecret.value) {
      payload.clear_secret = true
    } else if (sec) {
      payload.secret = sec
    } else if (isSameEdit && hasStoredSecret('secret')) {
      payload.secret = SECRET_PLACEHOLDER
    }
  } else {
    const url = (formConfig.value.push_url || '').trim()
    if (url) {
      payload.push_url = url
    } else if (isSameEdit && hasStoredSecret('push_url')) {
      payload.push_url = SECRET_PLACEHOLDER
    }
    if ((formConfig.value.group || '').trim()) payload.group = formConfig.value.group.trim()
    if ((formConfig.value.sound || '').trim()) payload.sound = formConfig.value.sound.trim()
    if ((formConfig.value.icon || '').trim()) payload.icon = formConfig.value.icon.trim()
  }

  return payload
}

async function submitChannel() {
  formError.value = ''
  const name = formName.value.trim()
  if (!name) {
    formError.value = t('notifyCenter.channelNamePlaceholder')
    return
  }
  savingChannel.value = true
  try {
    const body = {
      name,
      type: formType.value,
      enabled: formEnabled.value,
      config: buildConfigPayload(),
      events: formEvents.value,
    }
    if (editingChannel.value) {
      const { data } = await request.put(`/notifications/channels/${editingChannel.value.id}`, body)
      channels.value = channels.value.map(item => (item.id === editingChannel.value?.id ? data : item))
    } else {
      const { data } = await request.post('/notifications/channels', body)
      channels.value = [...channels.value, data]
    }
    editorOpen.value = false
    notifyToast(t('notifyCenter.savedSuccess'), 'success')
  } catch (err: any) {
    formError.value = err?.response?.data?.error || t('notifyCenter.saveFailed')
  } finally {
    savingChannel.value = false
  }
}

async function toggleChannel(ch: NotificationChannelItem) {
  if (togglingIds.value[ch.id]) return
  togglingIds.value = { ...togglingIds.value, [ch.id]: true }
  try {
    const { data } = await request.put(`/notifications/channels/${ch.id}`, { enabled: !ch.enabled })
    channels.value = channels.value.map(item => (item.id === ch.id ? data : item))
    notifyToast(t('notifyCenter.toggledSuccess'), 'success')
  } catch (err: any) {
    notifyToast(err?.response?.data?.error || t('notifyCenter.saveFailed'), 'error')
  } finally {
    const next = { ...togglingIds.value }
    delete next[ch.id]
    togglingIds.value = next
  }
}

async function testChannel(ch: NotificationChannelItem) {
  if (testingId.value !== null) return
  testingId.value = ch.id
  try {
    const { data } = await request.post(`/notifications/channels/${ch.id}/test`, {})
    testFeedback.value = { ...testFeedback.value, [ch.id]: data }
    if (data?.success) {
      notifyToast(`${t('notifyCenter.testOk')} (${data.latency_ms ?? 0}ms)`, 'success')
    } else {
      notifyToast(`${t('notifyCenter.testFail')}: ${data?.error || ''}`, 'error')
    }
  } catch (err: any) {
    const msg = err?.response?.data?.error || t('notifyCenter.testFail')
    testFeedback.value = {
      ...testFeedback.value,
      [ch.id]: {
        success: false,
        channel_id: ch.id,
        channel_name: ch.name,
        channel_type: ch.type,
        event_type: 'system.test',
        latency_ms: 0,
        error: msg,
      },
    }
    notifyToast(msg, 'error')
  } finally {
    testingId.value = null
  }
}

async function removeChannel(ch: NotificationChannelItem) {
  const ok = typeof confirm === 'function' ? confirm(t('notifyCenter.confirmDelete', { name: ch.name })) : true
  if (!ok) return
  try {
    await request.delete(`/notifications/channels/${ch.id}`)
    channels.value = channels.value.filter(item => item.id !== ch.id)
    notifyToast(t('notifyCenter.deletedSuccess'), 'success')
  } catch (err: any) {
    notifyToast(err?.response?.data?.error || t('notifyCenter.saveFailed'), 'error')
  }
}

const enabledCount = computed(() => channels.value.filter(ch => ch.enabled).length)

onMounted(() => {
  void loadAll()
})

onUnmounted(() => {
  stopQQBindPolling(true)
})
</script>

<template>
  <div class="space-y-5">
    <!-- 顶部概览与故障冷却去重窗口热配置 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-start gap-3">
          <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
            <BellRing :size="19" />
          </div>
          <div>
            <h3 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2 flex-wrap">
              <span>{{ t('notifyCenter.title') }}</span>
              <span class="v2-pill text-[10px] text-emerald-400 border-emerald-500/30 bg-emerald-500/10">
                {{ t('notifyCenter.hotReloadBadge') }}
              </span>
              <span class="v2-pill font-mono text-[10px]">
                {{ enabledCount }}/{{ channels.length }}
              </span>
            </h3>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('notifyCenter.subtitle') }}</p>
          </div>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button type="button" class="v2-btn v2-btn-sm" :disabled="loading" @click="loadAll">
            <RefreshCw :size="13" :class="{ 'animate-spin': loading }" />
            <span>{{ t('notifyCenter.drawer.refresh') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="openCreateModal">
            <Plus :size="14" />
            <span>{{ t('notifyCenter.addChannel') }}</span>
          </button>
        </div>
      </div>

      <!-- 静默故障冷却去重窗口设置 -->
      <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60 p-4 flex flex-col md:flex-row md:items-center justify-between gap-4">
        <div class="space-y-1 min-w-0">
          <div class="text-xs font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
            <Clock :size="14" class="text-[var(--v2-accent)] shrink-0" />
            <span>{{ t('notifyCenter.cooldownTitle') }}</span>
          </div>
          <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">{{ t('notifyCenter.cooldownDesc') }}</p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="flex flex-col">
            <label class="text-[10px] text-[var(--v2-ink-subtle)] mb-0.5">{{ t('notifyCenter.cooldownLabel') }}</label>
            <input
              v-model.number="cooldownSeconds"
              type="number"
              min="0"
              max="604800"
              step="60"
              class="input input-sm input-bordered w-28 font-mono text-xs bg-[var(--v2-surface)]"
            />
          </div>
          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm self-end"
            :disabled="savingCooldown"
            @click="saveCooldown"
          >
            <Check :size="13" />
            <span>{{ t('notifyCenter.saveCooldown') }}</span>
          </button>
        </div>
      </div>

      <div v-if="loadError" class="rounded-xl border border-red-500/30 bg-red-500/10 text-red-400 px-3.5 py-2.5 text-xs">
        {{ loadError }}
      </div>
    </div>

    <!-- 渠道卡片列表 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('notifyCenter.channelsTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('notifyCenter.channelsSubtitle') }}</p>
      </div>

      <div v-if="loading && channels.length === 0" class="flex justify-center py-12">
        <span class="loading loading-spinner loading-md text-[var(--v2-accent)]"></span>
      </div>

      <div
        v-else-if="channels.length === 0"
        class="rounded-xl border border-dashed border-[var(--v2-border-strong)] p-8 text-center space-y-3"
      >
        <div class="w-11 h-11 mx-auto rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center">
          <ShieldAlert :size="20" />
        </div>
        <div class="space-y-1">
          <p class="text-sm font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.emptyChannels') }}</p>
          <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto">{{ t('notifyCenter.emptyChannelsDesc') }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="openCreateModal">
          <Plus :size="14" />
          <span>{{ t('notifyCenter.addChannel') }}</span>
        </button>
      </div>

      <div v-else class="space-y-3">
        <div
          v-for="ch in channels"
          :key="ch.id"
          class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3 transition-colors"
        >
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="flex items-center gap-3 min-w-0">
              <button
                type="button"
                role="switch"
                :aria-checked="ch.enabled"
                :disabled="Boolean(togglingIds[ch.id])"
                class="relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors"
                :class="ch.enabled ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-border-strong)]'"
                @click="toggleChannel(ch)"
              >
                <span
                  class="inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform"
                  :class="ch.enabled ? 'translate-x-4.5' : 'translate-x-0.5'"
                />
              </button>
              <div class="min-w-0">
                <div class="flex items-center gap-2 flex-wrap">
                  <span class="text-sm font-bold text-[var(--v2-ink)] truncate">{{ ch.name }}</span>
                  <span class="v2-pill font-mono text-[10px]">{{ channelTypeLabel(ch.type) }}</span>
                  <span
                    class="text-[10px] font-semibold px-2 py-0.5 rounded-full"
                    :class="ch.enabled ? 'bg-emerald-500/15 text-emerald-400' : 'bg-zinc-500/15 text-zinc-400'"
                  >
                    {{ ch.enabled ? t('notifyCenter.enabled') : t('notifyCenter.disabled') }}
                  </span>
                </div>
                <div v-if="ch.endpoint_hint" class="text-[11px] font-mono text-[var(--v2-ink-subtle)] mt-0.5 truncate">
                  {{ ch.endpoint_hint }}
                </div>
              </div>
            </div>

            <div class="flex items-center gap-1.5 shrink-0 flex-wrap">
              <button
                type="button"
                class="v2-btn v2-btn-sm"
                :disabled="testingId !== null"
                @click="testChannel(ch)"
              >
                <Send :size="12" />
                <span>{{ testingId === ch.id ? t('notifyCenter.testing') : t('notifyCenter.testPush') }}</span>
              </button>
              <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="openEditModal(ch)">
                <Pencil :size="12" />
                <span>{{ t('notifyCenter.edit') }}</span>
              </button>
              <button
                type="button"
                class="v2-btn v2-btn-ghost v2-btn-sm text-red-400 hover:bg-red-500/10"
                @click="removeChannel(ch)"
              >
                <Trash2 :size="12" />
                <span>{{ t('notifyCenter.delete') }}</span>
              </button>
            </div>
          </div>

          <!-- 订阅事件白名单徽章 -->
          <div class="flex items-center gap-1.5 flex-wrap">
            <span
              v-for="ev in ch.events"
              :key="ev"
              class="text-[11px] px-2 py-0.5 rounded-md border"
              :class="ev.startsWith('fault.')
                ? 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface)] text-[var(--v2-ink-muted)]'"
            >
              {{ eventLabel(ev) }}
            </span>
          </div>

          <!-- 最近一次测试推送结果 -->
          <div
            v-if="testFeedback[ch.id]"
            class="rounded-lg px-3 py-2 text-xs flex items-center gap-2 border"
            :class="testFeedback[ch.id].success
              ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
              : 'border-red-500/30 bg-red-500/10 text-red-400'"
          >
            <CheckCircle2 v-if="testFeedback[ch.id].success" :size="14" class="shrink-0" />
            <XCircle v-else :size="14" class="shrink-0" />
            <span class="truncate">
              {{ testFeedback[ch.id].success
                ? `${t('notifyCenter.testOk')} (${testFeedback[ch.id].latency_ms}ms)`
                : `${t('notifyCenter.testFail')}: ${testFeedback[ch.id].error}` }}
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- 新增 / 编辑渠道弹窗 -->
    <Teleport to="body">
      <div v-if="editorOpen" class="fixed inset-0 z-[130] flex items-center justify-center p-4">
        <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="closeEditor"></div>
        <div
          role="dialog"
          aria-modal="true"
          class="relative z-10 w-full max-w-xl max-h-[90vh] overflow-y-auto v2-panel border border-[var(--v2-border-strong)] p-5 sm:p-6 space-y-4 shadow-2xl"
        >
          <div class="flex items-center justify-between gap-3">
            <h3 class="text-base font-bold text-[var(--v2-ink)]">
              {{ editingChannel ? t('notifyCenter.editChannel') : t('notifyCenter.addChannel') }}
            </h3>
            <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="closeEditor">
              <X :size="16" />
            </button>
          </div>

          <div v-if="formError" class="rounded-lg border border-red-500/30 bg-red-500/10 text-red-400 px-3 py-2 text-xs">
            {{ formError }}
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div class="space-y-1">
              <label class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.channelName') }}</label>
              <input
                v-model="formName"
                type="text"
                :placeholder="t('notifyCenter.channelNamePlaceholder')"
                class="input input-sm input-bordered w-full bg-[var(--v2-surface-2)]"
              />
            </div>

            <div class="space-y-1">
              <label class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.channelType') }}</label>
              <select
                :value="formType"
                class="select select-sm select-bordered w-full bg-[var(--v2-surface-2)]"
                @change="onChannelTypeChange(($event.target as HTMLSelectElement).value as ChannelType)"
              >
                <option v-for="ct in CHANNEL_TYPES" :key="ct" :value="ct">
                  {{ channelTypeLabel(ct) }}
                </option>
              </select>
            </div>
          </div>

          <!-- 渠道特定参数 -->
          <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3">
            <template v-if="formType === 'qqbot'">
              <div class="rounded-xl border border-sky-500/30 bg-sky-500/8 p-3.5 space-y-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="space-y-0.5">
                    <div class="text-xs font-bold text-[var(--v2-ink)] flex items-center gap-1.5">
                      <QrCode :size="14" class="text-sky-400" />
                      <span>{{ t('notifyCenter.qqBind.title') }}</span>
                    </div>
                    <p class="text-[11px] text-[var(--v2-ink-muted)]">
                      {{ t('notifyCenter.qqBind.hint') }}
                    </p>
                  </div>
                  <button
                    type="button"
                    class="v2-btn v2-btn-primary v2-btn-sm shrink-0"
                    :disabled="qqBindPhase === 'loading'"
                    @click="startQQBind"
                  >
                    <QrCode :size="13" />
                    <span>
                      {{
                        qqBindPhase === 'loading'
                          ? t('notifyCenter.qqBind.generating')
                          : (qqBindQrImage || qqBindPhase === 'expired' || qqBindPhase === 'error'
                            ? t('notifyCenter.qqBind.refreshQr')
                            : t('notifyCenter.qqBind.startBtn'))
                      }}
                    </span>
                  </button>
                </div>

                <div
                  v-if="qqBindQrImage && (qqBindPhase === 'waiting' || qqBindPhase === 'scanned')"
                  class="flex flex-col sm:flex-row items-center gap-4 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3"
                >
                  <img
                    :src="qqBindQrImage"
                    alt="QQ Bot QR Code"
                    class="w-40 h-40 rounded-lg bg-white p-1.5 shrink-0 shadow-sm"
                  />
                  <div class="space-y-1.5 text-center sm:text-left">
                    <div
                      class="inline-flex items-center gap-1.5 text-xs font-semibold px-2.5 py-1 rounded-full"
                      :class="qqBindPhase === 'scanned'
                        ? 'bg-emerald-500/15 text-emerald-400'
                        : 'bg-sky-500/15 text-sky-400'"
                    >
                      <span>
                        {{ qqBindPhase === 'scanned' ? t('notifyCenter.qqBind.scanned') : t('notifyCenter.qqBind.waiting') }}
                      </span>
                    </div>
                    <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">
                      {{ t('notifyCenter.qqBind.scanTip') }}
                    </p>
                  </div>
                </div>

                <div
                  v-else-if="qqBindPhase === 'bound'"
                  class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-400 px-3 py-2 text-xs flex items-center gap-2"
                >
                  <CheckCircle2 :size="14" class="shrink-0" />
                  <span>{{ qqBindMessage || t('notifyCenter.qqBind.boundSuccess') }}</span>
                </div>

                <div
                  v-else-if="qqBindPhase === 'expired' || qqBindPhase === 'error'"
                  class="rounded-lg border border-amber-500/30 bg-amber-500/10 text-amber-300 px-3 py-2 text-xs flex items-center gap-2"
                >
                  <XCircle :size="14" class="shrink-0" />
                  <span>{{ qqBindMessage }}</span>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.qqAppId') }}</label>
                  <input
                    v-model="formConfig.app_id"
                    type="text"
                    :placeholder="t('notifyCenter.fields.qqAppIdPlaceholder')"
                    class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                  />
                </div>
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.qqAppSecret') }}</label>
                  <input
                    v-model="formConfig.app_secret"
                    type="password"
                    :placeholder="hasStoredSecret('app_secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.qqAppSecretPlaceholder')"
                    class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                  />
                </div>
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.qqUserOpenId') }}</label>
                <input
                  v-model="formConfig.user_openid"
                  type="text"
                  :placeholder="t('notifyCenter.fields.qqUserOpenIdPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>

            <template v-else-if="formType === 'webhook'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.webhookUrl') }}</label>
                <input
                  v-model="formConfig.url"
                  type="url"
                  :placeholder="t('notifyCenter.fields.webhookUrlPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.webhookSecret') }}</label>
                <input
                  v-model="formConfig.secret"
                  type="password"
                  :placeholder="hasStoredSecret('secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.webhookSecretPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
                <label v-if="hasStoredSecret('secret')" class="flex items-center gap-2 text-[11px] text-[var(--v2-ink-muted)] pt-1 cursor-pointer">
                  <input v-model="formClearSecret" type="checkbox" class="checkbox checkbox-xs" />
                  <span>{{ t('notifyCenter.clearOptionalSecret') }}</span>
                </label>
              </div>
              <div class="space-y-2">
                <div class="flex items-center justify-between">
                  <span class="text-xs font-semibold">{{ t('notifyCenter.customHeaders') }}</span>
                  <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="addHeaderRow">
                    <Plus :size="12" />
                    <span>{{ t('notifyCenter.addHeader') }}</span>
                  </button>
                </div>
                <div v-for="(pair, idx) in formHeaders" :key="idx" class="flex items-center gap-2">
                  <input
                    v-model="pair.key"
                    type="text"
                    :placeholder="t('notifyCenter.headerKeyPlaceholder')"
                    class="input input-xs input-bordered flex-1 font-mono bg-[var(--v2-surface)]"
                  />
                  <input
                    v-model="pair.value"
                    type="text"
                    :placeholder="t('notifyCenter.headerValuePlaceholder')"
                    class="input input-xs input-bordered flex-1 font-mono bg-[var(--v2-surface)]"
                  />
                  <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-red-400" @click="removeHeaderRow(idx)">
                    <X :size="13" />
                  </button>
                </div>
              </div>
            </template>

            <template v-else-if="formType === 'telegram'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.tgBotToken') }}</label>
                <input
                  v-model="formConfig.bot_token"
                  type="password"
                  :placeholder="hasStoredSecret('bot_token') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.tgBotTokenPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.tgChatId') }}</label>
                <input
                  v-model="formConfig.chat_id"
                  type="text"
                  :placeholder="t('notifyCenter.fields.tgChatIdPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.tgApiBase') }}</label>
                <input
                  v-model="formConfig.api_base"
                  type="url"
                  :placeholder="t('notifyCenter.fields.tgApiBasePlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>

            <template v-else-if="formType === 'wecom'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.wecomWebhook') }}</label>
                <input
                  v-model="formConfig.webhook_url"
                  type="password"
                  :placeholder="hasStoredSecret('webhook_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.wecomWebhookPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>

            <template v-else-if="formType === 'feishu'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.feishuWebhook') }}</label>
                <input
                  v-model="formConfig.webhook_url"
                  type="password"
                  :placeholder="hasStoredSecret('webhook_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.feishuWebhookPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.feishuSecret') }}</label>
                <input
                  v-model="formConfig.secret"
                  type="password"
                  :placeholder="hasStoredSecret('secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.feishuSecretPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
                <label v-if="hasStoredSecret('secret')" class="flex items-center gap-2 text-[11px] text-[var(--v2-ink-muted)] pt-1 cursor-pointer">
                  <input v-model="formClearSecret" type="checkbox" class="checkbox checkbox-xs" />
                  <span>{{ t('notifyCenter.clearOptionalSecret') }}</span>
                </label>
              </div>
            </template>

            <template v-else>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkUrl') }}</label>
                <input
                  v-model="formConfig.push_url"
                  type="password"
                  :placeholder="hasStoredSecret('push_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.barkUrlPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkGroup') }}</label>
                  <input
                    v-model="formConfig.group"
                    type="text"
                    :placeholder="t('notifyCenter.fields.barkGroupPlaceholder')"
                    class="input input-sm input-bordered w-full text-xs bg-[var(--v2-surface)]"
                  />
                </div>
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkSound') }}</label>
                  <input
                    v-model="formConfig.sound"
                    type="text"
                    :placeholder="t('notifyCenter.fields.barkSoundPlaceholder')"
                    class="input input-sm input-bordered w-full text-xs bg-[var(--v2-surface)]"
                  />
                </div>
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkIcon') }}</label>
                <input
                  v-model="formConfig.icon"
                  type="url"
                  :placeholder="t('notifyCenter.fields.barkIconPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>
          </div>

          <!-- 订阅事件白名单 -->
          <div class="space-y-2">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.subscribedEvents') }}</div>
                <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ t('notifyCenter.subscribedEventsHint') }}</div>
              </div>
              <div class="flex items-center gap-1">
                <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="selectEventPreset('all')">{{ t('notifyCenter.selectAll') }}</button>
                <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="selectEventPreset('faults')">{{ t('notifyCenter.selectFaults') }}</button>
                <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="selectEventPreset('media')">{{ t('notifyCenter.selectMedia') }}</button>
                <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="selectEventPreset('clear')">{{ t('notifyCenter.clearAll') }}</button>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <label
                v-for="ev in eventTypes"
                :key="ev.type"
                class="flex items-center gap-2.5 p-2.5 rounded-lg border cursor-pointer transition-colors"
                :class="formEvents.includes(ev.type)
                  ? 'border-[var(--v2-accent)]/50 bg-[var(--v2-accent)]/8'
                  : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/40'"
              >
                <input
                  type="checkbox"
                  class="checkbox checkbox-xs checkbox-primary"
                  :checked="formEvents.includes(ev.type)"
                  @change="toggleEventInForm(ev.type)"
                />
                <div class="min-w-0">
                  <div class="text-xs font-medium text-[var(--v2-ink)] truncate">{{ eventLabel(ev.type) }}</div>
                  <div class="text-[10px] font-mono text-[var(--v2-ink-subtle)] truncate">{{ ev.type }}</div>
                </div>
              </label>
            </div>
          </div>

          <label class="flex items-center gap-2 text-xs font-medium text-[var(--v2-ink)] cursor-pointer">
            <input v-model="formEnabled" type="checkbox" class="checkbox checkbox-xs checkbox-primary" />
            <span>{{ t('notifyCenter.enableNow') }}</span>
          </label>

          <div class="flex items-center justify-end gap-2 pt-2 border-t border-[var(--v2-border)]">
            <button type="button" class="v2-btn v2-btn-ghost" @click="closeEditor">{{ t('notifyCenter.cancel') }}</button>
            <button type="button" class="v2-btn v2-btn-primary" :disabled="savingChannel" @click="submitChannel">
              <Check :size="14" />
              <span>{{ t('notifyCenter.save') }}</span>
            </button>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
