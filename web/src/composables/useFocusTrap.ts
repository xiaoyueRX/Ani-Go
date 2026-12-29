import { nextTick, onUnmounted, watch, type Ref } from 'vue'

const FOCUSABLE_SELECTOR = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(', ')

export function getFocusableElements(container: HTMLElement | null | undefined): HTMLElement[] {
  if (!container || typeof container.querySelectorAll !== 'function') return []
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(el => {
    if (el.hasAttribute('disabled')) return false
    if (el.getAttribute('aria-hidden') === 'true') return false
    return true
  })
}

export interface UseFocusTrapOptions {
  active: () => boolean
  onEscape?: () => void
  initialFocus?: () => HTMLElement | null | undefined
  restoreFocus?: boolean
}

export function useFocusTrap(
  containerRef: Ref<HTMLElement | null>,
  options: UseFocusTrapOptions,
) {
  let previousFocused: HTMLElement | null = null
  let listening = false

  function handleKeydown(e: KeyboardEvent) {
    if (!options.active()) return

    if (e.key === 'Escape') {
      if (options.onEscape) {
        e.preventDefault()
        options.onEscape()
      }
      return
    }

    if (e.key !== 'Tab') return
    const container = containerRef.value
    if (!container) return

    const focusables = getFocusableElements(container)
    if (focusables.length === 0) {
      e.preventDefault()
      container.focus?.()
      return
    }

    const first = focusables[0]!
    const last = focusables[focusables.length - 1]!
    const activeEl = typeof document !== 'undefined' ? (document.activeElement as HTMLElement | null) : null

    if (e.shiftKey) {
      if (!activeEl || activeEl === first || !container.contains(activeEl)) {
        e.preventDefault()
        last.focus()
      }
    } else if (!activeEl || activeEl === last || !container.contains(activeEl)) {
      e.preventDefault()
      first.focus()
    }
  }

  function activate() {
    if (typeof window === 'undefined' || typeof document === 'undefined') return
    previousFocused = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (!listening) {
      window.addEventListener('keydown', handleKeydown)
      listening = true
    }
    void nextTick(() => {
      if (!options.active()) return
      const target = options.initialFocus?.() ?? getFocusableElements(containerRef.value)[0] ?? containerRef.value
      target?.focus?.()
    })
  }

  function deactivate() {
    if (typeof window !== 'undefined' && listening) {
      window.removeEventListener('keydown', handleKeydown)
      listening = false
    }
    if (options.restoreFocus !== false && previousFocused && typeof previousFocused.focus === 'function') {
      const toRestore = previousFocused
      previousFocused = null
      toRestore.focus()
    } else {
      previousFocused = null
    }
  }

  watch(options.active, (isActive) => {
    if (isActive) activate()
    else deactivate()
  }, { immediate: true })

  onUnmounted(() => {
    deactivate()
  })

  return { activate, deactivate }
}
