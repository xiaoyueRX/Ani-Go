<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAxiosError } from 'axios'
import request from '../utils/request'
import Cloud115StrmConfigCard from './Cloud115StrmConfigCard.vue'
import PluginPanelActionList from './PluginPanelActionList.vue'
import { useCloud115Strm } from '../composables/useCloud115Strm'

interface PanelAction {
  id: string
  label: string
  input?: { key: string; label: string; placeholder?: string; format?: string }
  result: 'message' | 'tasks'
}
interface PanelPlugin {
  id: string
  is_builtin?: boolean
  origin?: string
  url?: string
  panel: { credential?: { label: string; required?: boolean }; actions: PanelAction[] }
}
interface Credential { configured: boolean; source: 'environment' | 'stored' | 'none' }
interface TaskPage {
  page: number
  page_count: number
  tasks: { info_hash: string; name: string; status: string; progress: number }[]
}

const props = defineProps<{ plugin: PanelPlugin }>()
const { t, te } = useI18n()
const endpoint = computed(() => '/plugins/' + encodeURIComponent(props.plugin.id) + '/panel')
const official = computed(() => props.plugin.is_builtin === true && props.plugin.origin === 'official')
const isCloud115 = computed(() => official.value && props.plugin.id === 'cloud-115')
const config = ref<Credential | null>(null)
const available = computed(() => !props.plugin.panel.credential?.required || config.value?.configured)
const tokenInput = ref('')
const inputs = ref<Record<string, string>>(Object.create(null))
const pages = ref<Record<string, TaskPage>>(Object.create(null))
const actions = computed(() => props.plugin.panel.actions.map(action => ({ action, result: pages.value[action.id] })))
const busy = ref(false)
const activeActionId = ref('')
const notice = ref('')
const noticeFromAction = ref(false)
const error = ref('')

const {
  strmOpen, strmLoaded, strmBusy, strmNotice, strmError, strmConfig,
  strmAutoStatus, strmExportResult, toggleStrmPanel, loadStrmConfig, saveStrmConfig, exportTaskStrm,
} = useCloud115Strm({ isCloud115, busy, t })

const label = (value: string) => (official.value && te(value) ? t(value) : value)
const copy = (key: string) => t('settings.pluginPanel.' + key)
const resetFeedback = () => { notice.value = ''; error.value = ''; noticeFromAction.value = false }

async function loadConfig() {
  if (!props.plugin.panel.credential || busy.value) return
  busy.value = true; resetFeedback()
  try {
    const { data } = await request.get<Credential>(endpoint.value + '/credential')
    config.value = { configured: data.configured, source: data.source }
  } catch { error.value = 'configReadFailed' }
  finally { busy.value = false }
}

async function updateToken(action: 'save' | 'clear') {
  if (busy.value || !config.value || config.value.source === 'environment') return
  const token = tokenInput.value.trim()
  if ((action === 'save' && !token) || (action === 'clear' && config.value.source !== 'stored')) return
  busy.value = true; resetFeedback()
  try {
    const url = endpoint.value + '/credential'
    const { data } = action === 'save'
      ? await request.put<Credential>(url, { access_token: token, expected_url: props.plugin.url ?? '' })
      : await request.delete<Credential>(url)
    tokenInput.value = ''; inputs.value = Object.create(null); pages.value = Object.create(null)
    strmExportResult.value = null
    config.value = { configured: data.configured, source: data.source }
    notice.value = action === 'save' ? 'tokenSaved' : 'tokenCleared'
  } catch { error.value = 'configWriteFailed' }
  finally { busy.value = false }
}

async function execute(action: PanelAction, page = 1) {
  if (busy.value || !available.value) return
  resetFeedback()
  const payload: { input?: string; page?: number } = {}
  if (action.input) {
    payload.input = (inputs.value[action.id] ?? '').trim()
    if (!payload.input) return
    if (action.input.format === 'magnet' && !/^magnet:\?/i.test(payload.input)) { error.value = 'invalidMagnet'; return }
  }
  if (action.result === 'tasks') payload.page = page
  busy.value = true; activeActionId.value = action.id
  try {
    const { data } = await request.post<Partial<TaskPage> & { message?: string }>(
      endpoint.value + '/actions/' + encodeURIComponent(action.id), payload,
    )
    if (action.result === 'tasks') {
      if (!Array.isArray(data.tasks) || data.page === undefined || data.page_count === undefined) { error.value = 'loadFailed'; return }
      pages.value[action.id] = { tasks: data.tasks, page: data.page, page_count: data.page_count }
    } else {
      if (typeof data?.message !== 'string' || !data.message.trim()) { error.value = 'submitFailed'; return }
      if (action.input) inputs.value[action.id] = ''
      noticeFromAction.value = true; notice.value = data.message
    }
  } catch (cause) {
    const status = isAxiosError(cause) ? cause.response?.status : undefined
    if (status === 400 && action.input?.format === 'magnet') error.value = 'invalidMagnet'
    else if (status === 422) error.value = 'authorizationFailed'
    else if (status === 429) error.value = 'rateLimited'
    else error.value = action.result === 'tasks' ? 'loadFailed' : 'submitFailed'
  } finally { busy.value = false; activeActionId.value = '' }
}

onMounted(loadConfig)
</script>

<template>
  <section class="space-y-3 border-t border-[var(--v2-border)] pt-3 text-xs" :aria-busy="busy || strmBusy">
    <template v-if="plugin.panel.credential">
      <p v-if="plugin.url" class="break-all [overflow-wrap:anywhere] text-[var(--v2-ink-muted)] font-mono">
        {{ t('settings.pluginPanel.credentialTarget', { url: plugin.url }) }}
      </p>
      <p v-if="config" class="text-[var(--v2-ink-muted)]">{{ copy('source.' + config.source) }}</p>
      <div v-else-if="busy" data-testid="plugin-panel-skeleton" class="v2-panel-muted animate-pulse space-y-2 p-3">
        <div class="h-3 w-36 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-8 w-full rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-6 w-24 rounded bg-[var(--v2-surface-2)]"></div>
      </div>
      <button v-else type="button" class="btn btn-outline btn-xs" :disabled="busy" @click="loadConfig">
        {{ copy('retryConfig') }}
      </button>
      <form v-if="config && config.source !== 'environment'" class="space-y-2" @submit.prevent="updateToken('save')">
        <label class="block">
          <span class="mb-1 block font-semibold">
            {{ label(plugin.panel.credential.label) }}
            <span v-if="!plugin.panel.credential.required" class="font-normal">{{ t('settings.pluginPanel.optional') }}</span>
          </span>
          <input v-model="tokenInput" type="password" autocomplete="new-password" :spellcheck="false" :disabled="busy"
            class="input input-bordered input-sm w-full" />
        </label>
        <div class="flex flex-wrap gap-2">
          <button type="submit" class="btn btn-primary btn-xs" :disabled="busy || !tokenInput.trim()">{{ copy('saveToken') }}</button>
          <button v-if="config.source === 'stored'" type="button" class="btn btn-outline btn-xs" :disabled="busy" @click="updateToken('clear')">
            {{ copy('clearToken') }}
          </button>
        </div>
      </form>
    </template>

    <template v-if="available">
      <Cloud115StrmConfigCard
        v-if="isCloud115"
        :open="strmOpen" :loaded="strmLoaded" :busy="strmBusy" :error="strmError"
        :config="strmConfig" :auto-status="strmAutoStatus"
        :placeholder="t('settings.cloud115.strmStripPrefixPlaceholder')"
        @toggle="toggleStrmPanel" @retry="loadStrmConfig" @save="saveStrmConfig" @update:config="strmConfig = $event"
      />
      <PluginPanelActionList
        :actions="actions" :inputs="inputs" :busy="busy" :active-action-id="activeActionId"
        :is-cloud115="isCloud115" :official="official" :strm-busy="strmBusy"
        :strm-notice="strmNotice" :strm-error="strmError" :strm-export-result="strmExportResult"
        @execute="(action, page) => execute(action, page)"
        @update-input="(id, val) => (inputs[id] = val)"
        @clear-page="id => delete pages[id]"
        @export-strm="(task, dryRun) => exportTaskStrm(task, dryRun)"
      />
    </template>
    <p v-if="notice" role="status" class="text-success break-words">{{ noticeFromAction ? label(notice) : copy(notice) }}</p>
    <p v-if="error" role="alert" class="text-error break-words">{{ copy(error) }}</p>
  </section>
</template>
