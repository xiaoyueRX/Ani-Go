import { ref } from 'vue'

export interface SubscriptionTaskLog {
  id: number
  title: string
  message: string
}

export interface SubscriptionTaskCenter {
  active: boolean
  total: number
  completed: number
  logs: SubscriptionTaskLog[]
  minimized: boolean
}

export interface UseSubscriptionEventStreamOptions {
  t: (key: string, params?: Record<string, unknown>) => string
  onRefresh: () => void
  isClosed?: () => boolean
  reconnectDelayMs?: number
  resetDelayMs?: number
}

const ADDED_STAGES = new Set(['added', 'download_added'])
const FETCHED_STAGES = new Set(['fetched', 'candidates_fetched'])

export function useSubscriptionEventStream(options: UseSubscriptionEventStreamOptions) {
  const {
    t,
    onRefresh,
    isClosed = () => false,
    reconnectDelayMs = 5000,
    resetDelayMs = 10000,
  } = options

  const taskCenter = ref<SubscriptionTaskCenter>({
    active: false,
    total: 0,
    completed: 0,
    logs: [],
    minimized: false,
  })

  let eventSource: EventSource | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | undefined
  let taskResetTimer: ReturnType<typeof setTimeout> | undefined
  let closed = false
  let consecutiveFailures = 0

  function addLog(title: string, message: string) {
    taskCenter.value.logs.unshift({ id: Date.now() + Math.random(), title, message })
    if (taskCenter.value.logs.length > 50) taskCenter.value.logs.pop()
  }

  function clearReconnectTimer() {
    if (reconnectTimer !== undefined) {
      clearTimeout(reconnectTimer)
      reconnectTimer = undefined
    }
  }

  function closeEventStream(markClosed = false) {
    if (markClosed) {
      closed = true
      consecutiveFailures = 0
    }
    clearReconnectTimer()
    if (markClosed && taskResetTimer !== undefined) {
      clearTimeout(taskResetTimer)
      taskResetTimer = undefined
    }
    if (eventSource) {
      eventSource.onopen = null
      eventSource.onerror = null
      eventSource.onmessage = null
      eventSource.close()
      eventSource = null
    }
  }

  function isStreamClosed(): boolean {
    return closed || isClosed()
  }

  function handleMessage(rawData: string) {
    let ev: any
    try {
      ev = JSON.parse(rawData)
    } catch {
      console.warn('Ignored malformed SSE event payload')
      return
    }
    if (!ev || typeof ev !== 'object') return

    const payload = ev.Payload || {}

    if (ev.Type === 'supplement.triggered') {
      taskCenter.value.active = true
      taskCenter.value.total++
      addLog(payload.title, t('subsP10.supplementStart'))
      return
    }

    if (ev.Type === 'supplement.completed') {
      taskCenter.value.completed++
      if (payload.error) {
        addLog(payload.title, t('subsP10.supplementError', { error: payload.error }))
      } else if (!payload.new_count) {
        addLog(payload.title, t('subsP10.supplementDoneNoNew'))
      } else {
        addLog(payload.title, t('subsP10.supplementDoneAdded', { count: payload.new_count }))
      }
      if (payload.new_count > 0 && !document.hidden) onRefresh()
      if (taskResetTimer !== undefined) clearTimeout(taskResetTimer)
      taskResetTimer = setTimeout(() => {
        if (taskCenter.value.completed >= taskCenter.value.total) {
          taskCenter.value.active = false
          taskCenter.value.total = 0
          taskCenter.value.completed = 0
        }
      }, resetDelayMs)
      return
    }

    if (ev.Type === 'supplement.progress') {
      const stage = String(payload.stage || payload.action || payload.kind || '').toLowerCase()
      const isAdded = ADDED_STAGES.has(stage)
      const isFetched = FETCHED_STAGES.has(stage)
      if (payload.message && (isAdded || isFetched)) {
        addLog(payload.title, payload.message)
      }
      if (isAdded && !document.hidden) onRefresh()
    }
  }

  function setupEventStream() {
    if (isStreamClosed()) return
    closeEventStream(false)
    const token = localStorage.getItem('token')
    const apiPath = window.location.origin + '/api/events/stream' + (token ? '?token=' + encodeURIComponent(token) : '')
    eventSource = new EventSource(apiPath)

    eventSource.onopen = () => {
      consecutiveFailures = 0
    }

    eventSource.onerror = () => {
      closeEventStream(false)
      if (isStreamClosed()) return
      const delay = Math.min(reconnectDelayMs * 2 ** consecutiveFailures, 30_000)
      consecutiveFailures++
      reconnectTimer = setTimeout(setupEventStream, delay)
    }

    eventSource.onmessage = (event) => {
      consecutiveFailures = 0
      if (isStreamClosed()) return
      handleMessage(event.data)
    }
  }

  return {
    taskCenter,
    addLog,
    setupEventStream,
    closeEventStream: () => closeEventStream(true),
  }
}
