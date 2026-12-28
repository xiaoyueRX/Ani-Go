import { ref, watch } from 'vue'

export const DOWNLOADER_UNAVAILABLE_CODES = new Set([
  'DOWNLOADER_UNCONFIGURED',
  'DOWNLOADER_UNREACHABLE',
  'ECONNREFUSED',
  'ERR_NETWORK',
])

const LEGACY_ZH_UNAVAILABLE_TERMS = [
  '\u767b\u5f55', // 登录
  '\u672a\u914d\u7f6e', // 未配置
  '\u4e0b\u8f7d\u5668', // 下载器
  '\u65e0\u6cd5\u53d6\u5f97', // 无法取得
]

/**
 * Classifies whether a download API error indicates the downloader is unconfigured or unreachable.
 * Prefers structured HTTP status codes and backend error codes, with a minimal legacy message fallback.
 */
export function isDownloaderUnavailableError(
  errorMessage: string,
  errorStatus: number | null,
  errorCode: string,
): boolean {
  if (!errorMessage && errorStatus === null && !errorCode) return false
  if (errorStatus === 502 || errorStatus === 503) return true
  if (errorCode && DOWNLOADER_UNAVAILABLE_CODES.has(errorCode.toUpperCase())) return true
  const msg = (errorMessage || '').toLowerCase()
  if (
    msg.includes('connection refused') ||
    msg.includes('connect') ||
    msg.includes('unconfigured') ||
    msg.includes('downloader')
  ) {
    return true
  }
  return LEGACY_ZH_UNAVAILABLE_TERMS.some(term => msg.includes(term))
}

export interface UseDownloadsPollingOptions {
  onPoll: () => void
  isBusy: () => boolean
  intervalMs?: number
  initialAutoRefresh?: boolean
}

export function useDownloadsPolling(options: UseDownloadsPollingOptions) {
  const {
    onPoll,
    isBusy,
    intervalMs = 4000,
    initialAutoRefresh = true,
  } = options

  const autoRefresh = ref(initialAutoRefresh)
  let timer: ReturnType<typeof setInterval> | null = null
  let listenerAttached = false

  function stopTimer() {
    if (timer !== null) {
      clearInterval(timer)
      timer = null
    }
  }

  function startTimer() {
    stopTimer()
    if (autoRefresh.value) {
      timer = setInterval(pollDownloads, intervalMs)
    }
  }

  function pollDownloads() {
    if (autoRefresh.value && !isBusy() && !document.hidden) {
      onPoll()
    }
  }

  watch(autoRefresh, (val) => {
    if (val) startTimer()
    else stopTimer()
  })

  function mountPolling() {
    if (!listenerAttached && typeof document !== 'undefined' && typeof document.addEventListener === 'function') {
      document.addEventListener('visibilitychange', pollDownloads)
      listenerAttached = true
    }
    startTimer()
  }

  function unmountPolling() {
    if (listenerAttached && typeof document !== 'undefined' && typeof document.removeEventListener === 'function') {
      document.removeEventListener('visibilitychange', pollDownloads)
      listenerAttached = false
    }
    stopTimer()
  }

  return {
    autoRefresh,
    pollDownloads,
    mountPolling,
    unmountPolling,
    startTimer,
    stopTimer,
  }
}
