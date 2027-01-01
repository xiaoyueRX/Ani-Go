import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAxiosError } from 'axios'
import request from '../utils/request'
import { useCloud115Strm } from './useCloud115Strm'

export interface PanelAction {
  id: string
  label: string
  input?: { key: string; label: string; placeholder?: string; format?: string }
  result: 'message' | 'tasks'
}

export interface PanelPlugin {
  id: string
  is_builtin?: boolean
  origin?: string
  url?: string
  panel: { credential?: { label: string; required?: boolean }; actions: PanelAction[] }
}

export interface Credential {
  configured: boolean
  source: 'environment' | 'stored' | 'none'
}

export interface TaskPage {
  page: number
  page_count: number
  tasks: { info_hash: string; file_id?: string; name: string; status: string; progress: number }[]
}

export function usePluginPanel(pluginGetter: () => PanelPlugin) {
  const { t, te } = useI18n()
  const endpoint = computed(() => '/plugins/' + encodeURIComponent(pluginGetter().id) + '/panel')
  const official = computed(() => pluginGetter().is_builtin === true && pluginGetter().origin === 'official')
  const isCloud115 = computed(() => official.value && pluginGetter().id === 'cloud-115')
  const config = ref<Credential | null>(null)
  const available = computed(() => !pluginGetter().panel.credential?.required || config.value?.configured)
  const tokenInput = ref('')
  const inputs = ref<Record<string, string>>(Object.create(null))
  const pages = ref<Record<string, TaskPage>>(Object.create(null))
  const actions = computed(() => pluginGetter().panel.actions.map(action => ({ action, result: pages.value[action.id] })))
  const busy = ref(false)
  const activeActionId = ref('')
  const notice = ref('')
  const noticeFromAction = ref(false)
  const error = ref('')
  const errorFromAction = ref(false)

  const strm = useCloud115Strm({ isCloud115, busy, t })

  const label = (value: string) => (official.value && te(value) ? t(value) : value)
  const copy = (key: string) => t('settings.pluginPanel.' + key)
  const redactServerError = (raw: string): string => {
    if (/(?:private[-_\s]?upstream[-_\s]?secret|\bsecret\b|\bapi[-_]?key\b)/i.test(raw)) return ''
    return raw
      .replace(/(:\/\/[^/\s:@]+:)[^/\s@]+@/g, '$1***@')
      .replace(/\b(sid|cookie|set-cookie|password|passwd|token|authorization)=([^;\s&]+)/gi, '$1=***')
      .replace(/\b(?:read|write|dial)\s+tcp\d?\s+(?:[^\s]+->[^\s]+|[^\s:]+:\d+:)/gi, '<redacted-conn>')
  }
  const extractPluginErrorMessage = (cause: unknown): string => {
    if (!isAxiosError(cause)) return ''
    const raw = (cause.response?.data as { error?: unknown } | undefined)?.error
    if (typeof raw !== 'string') return ''
    const trimmed = raw.trim()
    if (!trimmed) return ''
    return redactServerError(trimmed)
  }
  const resetFeedback = () => {
    notice.value = ''
    error.value = ''
    noticeFromAction.value = false
    errorFromAction.value = false
  }

  async function loadConfig() {
    if (!pluginGetter().panel.credential || busy.value) return
    busy.value = true
    resetFeedback()
    try {
      const { data } = await request.get<Credential>(endpoint.value + '/credential')
      config.value = { configured: data.configured, source: data.source }
    } catch {
      error.value = 'configReadFailed'
    } finally {
      busy.value = false
    }
  }

  async function updateToken(action: 'save' | 'clear') {
    if (busy.value || !config.value || config.value.source === 'environment') return
    const token = tokenInput.value.trim()
    if ((action === 'save' && !token) || (action === 'clear' && config.value.source !== 'stored')) return
    busy.value = true
    resetFeedback()
    try {
      const url = endpoint.value + '/credential'
      const { data } = action === 'save'
        ? await request.put<Credential>(url, { access_token: token, expected_url: pluginGetter().url ?? '' })
        : await request.delete<Credential>(url)
      tokenInput.value = ''
      inputs.value = Object.create(null)
      pages.value = Object.create(null)
      strm.strmExportResult.value = null
      config.value = { configured: data.configured, source: data.source }
      notice.value = action === 'save' ? 'tokenSaved' : 'tokenCleared'
    } catch {
      error.value = 'configWriteFailed'
    } finally {
      busy.value = false
    }
  }

  async function execute(action: PanelAction, page = 1) {
    if (busy.value || !available.value) return
    resetFeedback()
    const payload: { input?: string; page?: number } = {}
    if (action.input) {
      payload.input = (inputs.value[action.id] ?? '').trim()
      if (!payload.input) return
      if (action.input.format === 'magnet' && !/^magnet:\?/i.test(payload.input)) {
        error.value = 'invalidMagnet'
        return
      }
    }
    if (action.result === 'tasks') payload.page = page
    busy.value = true
    activeActionId.value = action.id
    try {
      const { data } = await request.post<Partial<TaskPage> & { message?: string }>(
        endpoint.value + '/actions/' + encodeURIComponent(action.id),
        payload,
      )
      if (action.result === 'tasks') {
        if (!Array.isArray(data.tasks) || data.page === undefined || data.page_count === undefined) {
          error.value = 'loadFailed'
          return
        }
        pages.value[action.id] = { tasks: data.tasks, page: data.page, page_count: data.page_count }
      } else {
        if (typeof data?.message !== 'string' || !data.message.trim()) {
          error.value = 'submitFailed'
          return
        }
        if (action.input) inputs.value[action.id] = ''
        noticeFromAction.value = true
        notice.value = data.message
      }
    } catch (cause) {
      const status = isAxiosError(cause) ? cause.response?.status : undefined
      if (status === 400 && action.input?.format === 'magnet') error.value = 'invalidMagnet'
      else if (status === 422) error.value = 'authorizationFailed'
      else if (status === 429) error.value = 'rateLimited'
      else {
        const serverError = extractPluginErrorMessage(cause)
        if (serverError) {
          errorFromAction.value = true
          error.value = serverError
        } else {
          error.value = action.result === 'tasks' ? 'loadFailed' : 'submitFailed'
        }
      }
    } finally {
      busy.value = false
      activeActionId.value = ''
    }
  }

  onMounted(loadConfig)

  return {
    t,
    official,
    isCloud115,
    config,
    available,
    tokenInput,
    inputs,
    pages,
    actions,
    busy,
    activeActionId,
    notice,
    noticeFromAction,
    error,
    errorFromAction,
    ...strm,
    label,
    copy,
    loadConfig,
    updateToken,
    execute,
  }
}
