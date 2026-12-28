<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAxiosError } from 'axios'
import request from '../utils/request'
import Cloud115StrmConfigCard from './Cloud115StrmConfigCard.vue'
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
interface Credential {
  configured: boolean
  source: 'environment' | 'stored' | 'none'
}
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
const notice = ref('')
const noticeFromAction = ref(false)
const error = ref('')

const {
  strmOpen,
  strmLoaded,
  strmBusy,
  strmNotice,
  strmError,
  strmConfig,
  strmAutoStatus,
  strmExportResult,
  toggleStrmPanel,
  loadStrmConfig,
  saveStrmConfig,
  exportTaskStrm,
} = useCloud115Strm({ isCloud115, busy, t })

function label(value: string) {
  return official.value && te(value) ? t(value) : value
}

function copy(key: string) {
  return t('settings.pluginPanel.' + key)
}

function resetFeedback() {
  notice.value = ''
  error.value = ''
  noticeFromAction.value = false
}

async function readConfig() {
  const { data } = await request.get<Credential>(endpoint.value + '/credential')
  config.value = { configured: data.configured, source: data.source }
}

async function loadConfig() {
  if (!props.plugin.panel.credential || busy.value) return
  busy.value = true
  resetFeedback()
  try {
    await readConfig()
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
      ? await request.put<Credential>(url, { access_token: token, expected_url: props.plugin.url ?? '' })
      : await request.delete<Credential>(url)
    tokenInput.value = ''
    inputs.value = Object.create(null)
    pages.value = Object.create(null)
    strmExportResult.value = null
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
  try {
    const { data } = await request.post<Partial<TaskPage> & { message?: string }>(
      endpoint.value + '/actions/' + encodeURIComponent(action.id), payload,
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
    else error.value = action.result === 'tasks' ? 'loadFailed' : 'submitFailed'
  } finally {
    busy.value = false
  }
}

onMounted(loadConfig)
</script>

<template>
  <section class="space-y-3 border-t border-[var(--v2-border)] pt-3 text-xs" :aria-busy="busy || strmBusy">
    <template v-if="plugin.panel.credential">
      <p v-if="plugin.url" class="break-all text-[var(--v2-ink-muted)] font-mono">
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
        :open="strmOpen"
        :loaded="strmLoaded"
        :busy="strmBusy"
        :error="strmError"
        :config="strmConfig"
        :auto-status="strmAutoStatus"
        :placeholder="t('settings.cloud115.strmStripPrefixPlaceholder')"
        @toggle="toggleStrmPanel"
        @retry="loadStrmConfig"
        @save="saveStrmConfig"
        @update:config="strmConfig = $event"
      />

      <div v-for="{ action, result } in actions" :key="action.id" class="space-y-2 border-t border-[var(--v2-border)] pt-2">
        <form class="space-y-2" @submit.prevent="execute(action, action.input ? 1 : result?.page ?? 1)">
          <label v-if="action.input" class="block">
            <span class="mb-1 block font-semibold">{{ label(action.input.label) }}</span>
            <input v-model="inputs[action.id]" type="text" :placeholder="action.input.placeholder && label(action.input.placeholder)"
              @input="delete pages[action.id]"
              :name="action.input.key" :spellcheck="false" autocomplete="off" :disabled="busy" class="input input-bordered input-sm w-full" />
          </label>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h4 v-if="action.result === 'tasks'" class="font-semibold">{{ label(action.label) }}</h4>
            <button type="submit" class="btn btn-xs h-auto min-h-6 max-w-full whitespace-normal [overflow-wrap:anywhere]" :class="action.result === 'tasks' ? 'btn-outline' : 'btn-primary'"
              :disabled="busy || (!!action.input && !inputs[action.id]?.trim())">
              {{ action.result === 'tasks' ? t('common.refresh') : label(action.label) }}
            </button>
          </div>
        </form>
        <template v-if="result">
          <ul v-if="result.tasks.length" class="divide-y divide-base-content/10">
            <li v-for="task in result.tasks" :key="task.info_hash" class="flex flex-col sm:flex-row sm:items-center justify-between gap-2 py-1.5">
              <span class="min-w-0 flex-1 break-all">{{ task.name || task.info_hash }}</span>
              <div class="flex flex-wrap items-center justify-between sm:justify-end gap-2 w-full sm:w-auto">
                <span class="whitespace-nowrap">{{ copy('status.' + task.status) }} · {{ task.progress }}%</span>
                <div v-if="isCloud115 && task.status === 'completed'" class="flex flex-wrap items-center gap-1.5">
                  <button type="button" class="btn btn-ghost btn-xs" :disabled="strmBusy || busy" @click="exportTaskStrm(task, true)">
                    {{ t('settings.cloud115.strmPreviewBtn') }}
                  </button>
                  <button type="button" class="btn btn-outline btn-xs" :disabled="strmBusy || busy" @click="exportTaskStrm(task, false)">
                    {{ t('settings.cloud115.strmExportBtn') }}
                  </button>
                </div>
              </div>
            </li>
          </ul>
          <p v-else>{{ copy('empty') }}</p>
          <div v-if="result.page_count > 1" class="flex flex-wrap items-center justify-between gap-2">
            <button class="btn btn-ghost btn-xs" :disabled="busy || result.page <= 1" @click="execute(action, result.page - 1)">{{ copy('previous') }}</button>
            <span>{{ t('settings.pluginPanel.page', { page: result.page, count: result.page_count }) }}</span>
            <button class="btn btn-ghost btn-xs" :disabled="busy || result.page >= result.page_count" @click="execute(action, result.page + 1)">{{ copy('next') }}</button>
          </div>
        </template>
      </div>

      <div v-if="isCloud115 && (strmNotice || strmError || strmExportResult)" class="space-y-1.5 border-t border-[var(--v2-border)] pt-2">
        <p v-if="strmNotice" role="status" class="text-success">{{ strmNotice }}</p>
        <p v-if="strmError" role="alert" class="text-error">{{ strmError }}</p>
        <ul v-if="strmExportResult && strmExportResult.items.length" class="space-y-1 rounded bg-base-200/60 p-2 font-mono text-[11px]">
          <li v-for="item in strmExportResult.items.slice(0, 10)" :key="item.cloud_path" class="break-all">
            <span class="font-semibold">[{{ item.status }}]</span> {{ item.strm_path || item.source_name }}
            <span v-if="item.target_url" class="block break-all text-[var(--v2-ink-muted)]">→ {{ item.target_url }}</span>
            <span v-if="item.error" class="block text-error">{{ item.error }}</span>
          </li>
          <li v-if="strmExportResult.items.length > 10" class="text-[var(--v2-ink-muted)]">
            {{ t('settings.cloud115.strmMoreItems', { count: strmExportResult.items.length - 10 }) }}
          </li>
        </ul>
      </div>
    </template>
    <p v-if="notice" role="status" class="text-success">{{ noticeFromAction ? label(notice) : copy(notice) }}</p>
    <p v-if="error" role="alert" class="text-error">{{ copy(error) }}</p>
  </section>
</template>
