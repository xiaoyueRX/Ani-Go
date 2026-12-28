<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import {
  AlertOctagon,
  AlertTriangle,
  Bell,
  Check,
  CheckCheck,
  Info,
  RefreshCw,
  Settings,
  X,
} from 'lucide-vue-next'

export interface NotificationAlertItem {
  id: number
  event_type: string
  severity: 'info' | 'warning' | 'error' | string
  title: string
  message: string
  metadata?: Record<string, any>
  is_read: boolean
  read_at?: string | null
  created_at: string
}

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'unread-change', count: number): void
}>()

const router = useRouter()
const { t, te } = useI18n()

const loading = ref(false)
const alerts = ref<NotificationAlertItem[]>([])
const unreadCount = ref(0)
const unreadOnly = ref(false)
const markingAll = ref(false)
let pollTimer: ReturnType<typeof setInterval> | null = null

function hasAuthToken(): boolean {
  if (typeof localStorage === 'undefined') return false
  return Boolean(localStorage.getItem('token'))
}

function broadcastUnreadCount(count: number) {
  unreadCount.value = count
  emit('unread-change', count)
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent('anigo-alerts-unread-updated', { detail: count }))
  }
}

function eventLabel(evType: string): string {
  const key = `notifyCenter.events.${evType}`
  if (te && te(key)) return t(key)
  return evType
}

function severityLabel(sev: string): string {
  const normalized = sev === 'error' || sev === 'warning' ? sev : 'info'
  const key = `notifyCenter.drawer.severity.${normalized}`
  if (te && te(key)) return t(key)
  return normalized
}

function formatTime(iso: string): string {
  if (!iso) return ''
  try {
    return new Date(iso).toLocaleString()
  } catch {
    return iso
  }
}

async function fetchUnreadCount() {
  if (!hasAuthToken()) {
    broadcastUnreadCount(0)
    return
  }
  try {
    const { data } = await request.get('/notifications/alerts/unread-count')
    const count = typeof data?.unread_count === 'number' ? data.unread_count : 0
    broadcastUnreadCount(count)
  } catch {
    // 静默忽略未登录或临时网络抖动
  }
}

async function fetchAlerts() {
  if (!hasAuthToken()) return
  loading.value = true
  try {
    const query = unreadOnly.value ? 'limit=200&unread_only=true' : 'limit=200'
    const { data } = await request.get(`/notifications/alerts?${query}`)
    alerts.value = Array.isArray(data?.alerts) ? data.alerts : []
    if (typeof data?.unread_count === 'number') {
      broadcastUnreadCount(data.unread_count)
    }
  } catch {
    // 忽略瞬时请求失败
  } finally {
    loading.value = false
  }
}

async function markRead(alert: NotificationAlertItem) {
  if (alert.is_read) return
  try {
    const { data } = await request.post(`/notifications/alerts/${alert.id}/read`)
    alerts.value = alerts.value.map(item =>
      item.id === alert.id ? { ...item, is_read: true, read_at: new Date().toISOString() } : item
    )
    if (unreadOnly.value) {
      alerts.value = alerts.value.filter(item => !item.is_read)
    }
    if (typeof data?.unread_count === 'number') {
      broadcastUnreadCount(data.unread_count)
    } else {
      broadcastUnreadCount(Math.max(0, unreadCount.value - 1))
    }
  } catch {
    if (typeof window !== 'undefined' && typeof window.showToast === 'function') {
      window.showToast(t('notifyCenter.saveFailed'), 'error')
    }
  }
}

async function markAllRead() {
  if (markingAll.value || unreadCount.value === 0) return
  markingAll.value = true
  try {
    await request.post('/notifications/alerts/read-all')
    if (unreadOnly.value) {
      alerts.value = []
    } else {
      const now = new Date().toISOString()
      alerts.value = alerts.value.map(item => ({ ...item, is_read: true, read_at: item.read_at || now }))
    }
    broadcastUnreadCount(0)
    if (typeof window !== 'undefined' && typeof window.showToast === 'function') {
      window.showToast(t('notifyCenter.drawer.markedAllRead'), 'success')
    }
  } catch {
    if (typeof window !== 'undefined' && typeof window.showToast === 'function') {
      window.showToast(t('notifyCenter.saveFailed'), 'error')
    }
  } finally {
    markingAll.value = false
  }
}

function toggleUnreadFilter(onlyUnread: boolean) {
  if (unreadOnly.value === onlyUnread) return
  unreadOnly.value = onlyUnread
  void fetchAlerts()
}

function goNotificationSettings() {
  emit('close')
  router.push('/settings?tab=notifications')
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open) {
    emit('close')
  }
}

function onWindowFocus() {
  if (props.open) {
    void fetchAlerts()
  } else {
    void fetchUnreadCount()
  }
}

function onRefreshEvent() {
  if (props.open) {
    void fetchAlerts()
  } else {
    void fetchUnreadCount()
  }
}

watch(() => props.open, (isOpen) => {
  if (isOpen) {
    void fetchAlerts()
  }
})

onMounted(() => {
  void fetchUnreadCount()
  if (typeof window !== 'undefined') {
    window.addEventListener?.('keydown', onKeydown)
    window.addEventListener?.('focus', onWindowFocus)
    window.addEventListener?.('anigo-refresh-alerts', onRefreshEvent)
  }
  pollTimer = setInterval(() => {
    void fetchUnreadCount()
  }, 60000)
})

onUnmounted(() => {
  if (typeof window !== 'undefined') {
    window.removeEventListener?.('keydown', onKeydown)
    window.removeEventListener?.('focus', onWindowFocus)
    window.removeEventListener?.('anigo-refresh-alerts', onRefreshEvent)
  }
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="open" class="fixed inset-0 z-[126] flex justify-end">
        <div class="fixed inset-0 bg-black/60 backdrop-blur-xs" @click="emit('close')"></div>

        <aside
          role="dialog"
          aria-modal="true"
          :aria-label="t('notifyCenter.drawer.title')"
          class="relative z-10 w-full max-w-md h-full bg-[var(--v2-surface)] border-l border-[var(--v2-border-strong)] shadow-2xl flex flex-col"
        >
          <!-- 抽屉头部 -->
          <div class="px-5 py-4 border-b border-[var(--v2-border)] flex items-center justify-between gap-3 shrink-0">
            <div class="flex items-center gap-2.5 min-w-0">
              <div class="w-9 h-9 rounded-xl bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Bell :size="18" />
              </div>
              <div class="min-w-0">
                <h2 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2">
                  <span class="truncate">{{ t('notifyCenter.drawer.title') }}</span>
                  <span
                    v-if="unreadCount > 0"
                    class="px-1.5 py-0.5 rounded-full bg-red-500 text-white text-[10px] font-bold leading-none"
                  >
                    {{ unreadCount > 99 ? '99+' : unreadCount }}
                  </span>
                </h2>
                <p class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ t('notifyCenter.drawer.subtitle') }}</p>
              </div>
            </div>

            <div class="flex items-center gap-1 shrink-0">
              <button
                type="button"
                class="w-8 h-8 rounded-lg border border-[var(--v2-border)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] cursor-pointer"
                :title="t('notifyCenter.drawer.refresh')"
                @click="fetchAlerts"
              >
                <RefreshCw :size="14" :class="{ 'animate-spin': loading }" />
              </button>
              <button
                type="button"
                class="w-8 h-8 rounded-lg border border-[var(--v2-border)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] cursor-pointer"
                :aria-label="t('common.close')"
                @click="emit('close')"
              >
                <X :size="15" />
              </button>
            </div>
          </div>

          <!-- 筛选与批量已读工具栏 -->
          <div class="px-5 py-2.5 border-b border-[var(--v2-border)] flex flex-wrap items-center justify-between gap-2 shrink-0 bg-[var(--v2-surface-2)]/40">
            <div class="flex items-center gap-1">
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg text-xs font-semibold transition-colors cursor-pointer"
                :class="!unreadOnly ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
                @click="toggleUnreadFilter(false)"
              >
                {{ t('notifyCenter.drawer.all') }}
              </button>
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg text-xs font-semibold transition-colors cursor-pointer"
                :class="unreadOnly ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
                @click="toggleUnreadFilter(true)"
              >
                {{ t('notifyCenter.drawer.unreadOnly') }}
              </button>
            </div>

            <div class="flex items-center gap-1.5">
              <button
                type="button"
                class="v2-btn v2-btn-ghost v2-btn-sm text-xs"
                :disabled="markingAll || unreadCount === 0"
                @click="markAllRead"
              >
                <CheckCheck :size="13" />
                <span>{{ t('notifyCenter.drawer.markAllRead') }}</span>
              </button>
              <button
                type="button"
                class="v2-btn v2-btn-ghost v2-btn-sm text-xs"
                @click="goNotificationSettings"
              >
                <Settings :size="13" />
                <span>{{ t('notifyCenter.drawer.manageChannels') }}</span>
              </button>
            </div>
          </div>

          <!-- 告警列表 -->
          <div class="flex-1 overflow-y-auto p-4 space-y-2.5">
            <div v-if="loading && alerts.length === 0" class="space-y-2.5" aria-busy="true">
              <div
                v-for="idx in 3"
                :key="idx"
                class="v2-panel-muted animate-pulse rounded-xl border border-[var(--v2-border)] p-3.5 space-y-2.5"
              >
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-2 flex-1 min-w-0">
                    <div class="w-4 h-4 rounded-full bg-[var(--v2-surface-3)] shrink-0"></div>
                    <div class="h-3.5 w-2/3 rounded bg-[var(--v2-surface-3)]"></div>
                  </div>
                  <div class="h-3 w-12 rounded bg-[var(--v2-surface-3)] shrink-0"></div>
                </div>
                <div class="h-3 w-full rounded bg-[var(--v2-surface-3)]/80"></div>
                <div class="flex items-center justify-between gap-2 pt-0.5">
                  <div class="h-4 w-24 rounded bg-[var(--v2-surface-3)]/70"></div>
                  <div class="h-3 w-20 rounded bg-[var(--v2-surface-3)]/70"></div>
                </div>
              </div>
            </div>

            <div v-else-if="alerts.length === 0" class="py-16 text-center space-y-2">
              <Bell :size="28" class="mx-auto text-[var(--v2-ink-subtle)] opacity-60" />
              <p class="text-xs text-[var(--v2-ink-muted)]">
                {{ unreadOnly ? t('notifyCenter.drawer.emptyUnread') : t('notifyCenter.drawer.empty') }}
              </p>
            </div>

            <div
              v-for="alert in alerts"
              :key="alert.id"
              class="rounded-xl border p-3.5 space-y-1.5 transition-colors"
              :class="alert.is_read
                ? 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/30 opacity-80'
                : 'border-[var(--v2-accent)]/40 bg-[var(--v2-surface-2)]/80'"
            >
              <div class="flex items-start justify-between gap-2">
                <div class="flex items-center gap-2 min-w-0">
                  <AlertOctagon v-if="alert.severity === 'error'" :size="15" class="text-red-400 shrink-0" />
                  <AlertTriangle v-else-if="alert.severity === 'warning'" :size="15" class="text-amber-400 shrink-0" />
                  <Info v-else :size="15" class="text-sky-400 shrink-0" />
                  <span class="text-xs font-bold text-[var(--v2-ink)] truncate">{{ alert.title }}</span>
                  <span v-if="!alert.is_read" class="w-2 h-2 rounded-full bg-red-500 shrink-0"></span>
                </div>

                <button
                  v-if="!alert.is_read"
                  type="button"
                  class="shrink-0 text-[11px] font-medium text-[var(--v2-accent)] hover:underline flex items-center gap-0.5 cursor-pointer"
                  @click="markRead(alert)"
                >
                  <Check :size="12" />
                  <span>{{ t('notifyCenter.drawer.markRead') }}</span>
                </button>
              </div>

              <p v-if="alert.message" class="text-xs text-[var(--v2-ink-muted)] leading-relaxed break-words">
                {{ alert.message }}
              </p>

              <div class="flex items-center justify-between gap-2 pt-1 text-[10px] text-[var(--v2-ink-subtle)]">
                <div class="flex items-center gap-1.5 flex-wrap">
                  <span
                    class="px-1.5 py-0.5 rounded font-semibold"
                    :class="{
                      'bg-red-500/15 text-red-400': alert.severity === 'error',
                      'bg-amber-500/15 text-amber-400': alert.severity === 'warning',
                      'bg-sky-500/15 text-sky-400': alert.severity !== 'error' && alert.severity !== 'warning',
                    }"
                  >
                    {{ severityLabel(alert.severity) }}
                  </span>
                  <span class="v2-pill font-mono text-[10px]">{{ eventLabel(alert.event_type) }}</span>
                </div>
                <span class="font-mono shrink-0">{{ formatTime(alert.created_at) }}</span>
              </div>
            </div>
          </div>
        </aside>
      </div>
    </Transition>
  </Teleport>
</template>
