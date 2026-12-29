import { ref, computed, type Ref } from 'vue'

export type ThemeName = 'anigo-dark' | 'anigo-light'

export interface Toast {
  id: number
  message: string
  type: 'success' | 'error' | 'info'
}

export function emitWindowEvent(name: string, detail?: any) {
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent(name, detail === undefined ? undefined : { detail }))
  }
}

export function isValidAvatarUrl(raw?: string): boolean {
  const v = (raw || '').trim()
  return Boolean(v) && /^(?:\/|https?:\/\/|data:image\/)/i.test(v)
}

export function proxyImage(url: string | undefined): string {
  const trimmed = (url || '').trim()
  if (!trimmed) return ''
  if (trimmed.startsWith('/api/') || trimmed.startsWith('data:image/') || trimmed.includes('api/proxy/image')) return trimmed
  return `/api/proxy/image?url=${encodeURIComponent(trimmed.startsWith('//') ? 'https:' + trimmed : trimmed)}`
}

export interface UseLayoutShellOptions {
  username: Ref<string>
  userAvatar: Ref<string>
  avatarBroken: Ref<boolean>
  bgmTokenExpired: Ref<boolean>
  dismissBgmTokenAlert: Ref<boolean>
  bgmCooldownRemainingSec?: Ref<number>
  bgmAuthCooldownStep?: Ref<number>
  unreadAlertCount: Ref<number>
}

export function useLayoutShell(opts: UseLayoutShellOptions) {
  const currentTheme = ref<ThemeName>(
    typeof localStorage !== 'undefined' && localStorage.getItem('ani-go-theme') === 'anigo-light'
      ? 'anigo-light'
      : 'anigo-dark'
  )

  function applyTheme(next: ThemeName) {
    currentTheme.value = next
    if (typeof document !== 'undefined') {
      document.documentElement?.setAttribute('data-theme', next)
      document.querySelector?.('meta[name="theme-color"]')?.setAttribute('content', next === 'anigo-light' ? '#f5f3ee' : '#09090b')
    }
    if (typeof localStorage !== 'undefined') localStorage.setItem('ani-go-theme', next)
  }

  function toggleTheme() {
    const before = typeof document !== 'undefined' ? document.documentElement?.getAttribute('data-theme') : null
    emitWindowEvent('anigo-toggle-theme-mode')
    const after = typeof document !== 'undefined' ? document.documentElement?.getAttribute('data-theme') : null
    if (!after || after === before) applyTheme(currentTheme.value === 'anigo-dark' ? 'anigo-light' : 'anigo-dark')
  }

  function onThemeChanged(event: Event) {
    const mode = (event as CustomEvent).detail?.mode
    if (mode === 'anigo-light' || mode === 'anigo-dark') currentTheme.value = mode
  }

  const toasts = ref<Toast[]>([])
  let toastId = 0
  const toastTimers = new Set<number>()

  function showToast(message: string, type: 'success' | 'error' | 'info' = 'success') {
    const id = ++toastId
    toasts.value.push({ id, message, type })
    const timerId = window.setTimeout(() => {
      toastTimers.delete(timerId)
      toasts.value = toasts.value.filter(item => item.id !== id)
    }, 3000)
    toastTimers.add(timerId)
  }

  if (typeof window !== 'undefined') {
    window.showToast = showToast
  }

  const resolvedAvatarSrc = computed(() => (
    opts.avatarBroken.value || !isValidAvatarUrl(opts.userAvatar.value) ? '' : proxyImage(opts.userAvatar.value)
  ))
  const userInitial = computed(() => (opts.username.value?.trim().slice(0, 1).toUpperCase() || 'A'))

  function onBgmTokenStatusUpdated(event: Event) {
    const detail = (event as CustomEvent).detail
    const st = detail?.status
    opts.bgmTokenExpired.value = st === 'expired'
    if (st === 'expired') {
      opts.dismissBgmTokenAlert.value = false
      if (opts.bgmCooldownRemainingSec) opts.bgmCooldownRemainingSec.value = Number(detail?.cooldownRemainingSec) || 0
      if (opts.bgmAuthCooldownStep) opts.bgmAuthCooldownStep.value = Number(detail?.authCooldownStep) || 0
    } else if (st === 'valid' || st === 'unconfigured') {
      opts.dismissBgmTokenAlert.value = false
      if (opts.bgmCooldownRemainingSec) opts.bgmCooldownRemainingSec.value = 0
      if (opts.bgmAuthCooldownStep) opts.bgmAuthCooldownStep.value = 0
    }
  }

  function onAlertsUnreadUpdated(event: Event) {
    const count = Number((event as CustomEvent).detail)
    if (!Number.isNaN(count) && count >= 0) opts.unreadAlertCount.value = count
  }

  function updateAvatar(event: Event) {
    const url = (event as CustomEvent).detail
    if (typeof url === 'string') {
      opts.userAvatar.value = url
      opts.avatarBroken.value = false
    }
  }

  function clearToastTimers() {
    for (const timerId of toastTimers) window.clearTimeout(timerId)
    toastTimers.clear()
  }

  function bindShellListeners() {
    window.addEventListener('avatar-updated', updateAvatar)
    window.addEventListener('anigo-theme-changed', onThemeChanged)
    window.addEventListener('anigo-alerts-unread-updated', onAlertsUnreadUpdated)
    window.addEventListener('anigo-bgm-token-status-updated', onBgmTokenStatusUpdated)
  }

  function unbindShellListeners() {
    clearToastTimers()
    window.removeEventListener?.('avatar-updated', updateAvatar)
    window.removeEventListener?.('anigo-theme-changed', onThemeChanged)
    window.removeEventListener?.('anigo-alerts-unread-updated', onAlertsUnreadUpdated)
    window.removeEventListener?.('anigo-bgm-token-status-updated', onBgmTokenStatusUpdated)
  }

  return {
    currentTheme,
    emitWindowEvent,
    applyTheme,
    toggleTheme,
    onThemeChanged,
    toasts,
    toastTimers,
    showToast,
    clearToastTimers,
    isValidAvatarUrl,
    proxyImage,
    resolvedAvatarSrc,
    userInitial,
    onBgmTokenStatusUpdated,
    onAlertsUnreadUpdated,
    updateAvatar,
    bindShellListeners,
    unbindShellListeners,
  }
}
