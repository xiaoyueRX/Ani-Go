import { onMounted, onUnmounted, ref, watch } from 'vue'
import request from '../utils/request'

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

export interface UseAlertCenterOptions {
  isOpen: () => boolean
  onClose: () => void
  onUnreadChange: (count: number) => void
  t: (key: string) => string
}

export function useAlertCenter(options: UseAlertCenterOptions) {
  const { isOpen, onClose, onUnreadChange, t } = options

  const loading = ref(false)
  const alerts = ref<NotificationAlertItem[]>([])
  const unreadCount = ref(0)
  const unreadOnly = ref(false)
  const markingAll = ref(false)
  let pollTimer: ReturnType<typeof setInterval> | null = null

  function hasAuthToken(): boolean {
    return typeof localStorage !== 'undefined' && Boolean(localStorage.getItem('token'))
  }

  function broadcastUnreadCount(count: number) {
    unreadCount.value = count
    onUnreadChange(count)
    if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
      window.dispatchEvent?.(new CustomEvent('anigo-alerts-unread-updated', { detail: count }))
    }
  }

  async function fetchUnreadCount() {
    if (!hasAuthToken()) {
      broadcastUnreadCount(0)
      return
    }
    try {
      const { data } = await request.get('/notifications/alerts/unread-count')
      broadcastUnreadCount(typeof data?.unread_count === 'number' ? data.unread_count : 0)
    } catch { /* 静默忽略未登录或临时网络抖动 */ }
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
    } catch { /* 忽略瞬时请求失败 */ } finally {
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
      broadcastUnreadCount(typeof data?.unread_count === 'number' ? data.unread_count : Math.max(0, unreadCount.value - 1))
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

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && isOpen()) onClose()
  }

  function syncAlertsState() {
    if (isOpen()) void fetchAlerts()
    else void fetchUnreadCount()
  }

  watch(isOpen, (openNow) => {
    if (openNow) void fetchAlerts()
  })

  onMounted(() => {
    void fetchUnreadCount()
    if (typeof window !== 'undefined') {
      window.addEventListener?.('keydown', onKeydown)
      window.addEventListener?.('focus', syncAlertsState)
      window.addEventListener?.('anigo-refresh-alerts', syncAlertsState)
    }
    pollTimer = setInterval(() => { void fetchUnreadCount() }, 60000)
  })

  onUnmounted(() => {
    if (typeof window !== 'undefined') {
      window.removeEventListener?.('keydown', onKeydown)
      window.removeEventListener?.('focus', syncAlertsState)
      window.removeEventListener?.('anigo-refresh-alerts', syncAlertsState)
    }
    if (pollTimer) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  })

  return {
    loading,
    alerts,
    unreadCount,
    unreadOnly,
    markingAll,
    hasAuthToken,
    broadcastUnreadCount,
    fetchUnreadCount,
    fetchAlerts,
    markRead,
    markAllRead,
    toggleUnreadFilter,
    syncAlertsState,
  }
}
