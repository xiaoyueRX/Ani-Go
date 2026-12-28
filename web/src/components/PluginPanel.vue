<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAxiosError } from 'axios'
import request from '../utils/request'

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
interface StrmAutoStatus {
  last_run_at?: string
  last_success_at?: string
  last_error?: string
  last_scanned: number
  last_exported: number
  last_refreshed: boolean
  last_refresh_at?: string
  last_refresh_error?: string
  total_exported: number
  exported_tasks: number
  failed_tasks: number
  retry_exhausted: number
}
interface StrmConfig {
  enabled: boolean
  preset: 'local_mount' | 'openlist' | 'custom'
  base_prefix: string
  url_template: string
  strip_prefix: string
  output_dir: string
  url_encode: boolean
  overwrite: boolean
  auto_export: boolean
  auto_export_interval_minutes: number
  refresh_media_library: boolean
  auto_status?: StrmAutoStatus
}
interface StrmItemResult {
  source_name: string
  cloud_path: string
  strm_path?: string
  target_url?: string
  status: string
  error?: string
}
interface StrmExportResult {
  dry_run: boolean
  task_name?: string
  total: number
  generated: number
  skipped: number
  failed: number
  media_library_refreshed?: boolean
  media_library_error?: string
  items: StrmItemResult[]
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

// 115 .strm 输出配置与导出状态（仅在展开或导出时按需请求，不干扰通用面板挂载行为）
const strmOpen = ref(false)
const strmLoaded = ref(false)
const strmBusy = ref(false)
const strmNotice = ref('')
const strmError = ref('')
const strmConfig = ref<StrmConfig>({
  enabled: false,
  preset: 'openlist',
  base_prefix: '',
  url_template: '',
  strip_prefix: '',
  output_dir: '',
  url_encode: true,
  overwrite: true,
  auto_export: false,
  auto_export_interval_minutes: 15,
  refresh_media_library: false,
})
const strmAutoStatus = ref<StrmAutoStatus | null>(null)
const strmExportResult = ref<StrmExportResult | null>(null)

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

async function toggleStrmPanel() {
  if (!isCloud115.value) return
  strmOpen.value = !strmOpen.value
  if (strmOpen.value && !strmLoaded.value) {
    await loadStrmConfig()
  }
}

async function loadStrmConfig() {
  if (!isCloud115.value || strmBusy.value) return
  strmBusy.value = true
  strmNotice.value = ''
  strmError.value = ''
  try {
    const { data } = await request.get<Partial<StrmConfig>>('/plugins/cloud-115/strm/config')
    strmConfig.value = {
      enabled: Boolean(data.enabled),
      preset: (data.preset === 'local_mount' || data.preset === 'custom' ? data.preset : 'openlist'),
      base_prefix: data.base_prefix ?? '',
      url_template: data.url_template ?? '',
      strip_prefix: data.strip_prefix ?? '',
      output_dir: data.output_dir ?? '',
      url_encode: data.url_encode !== undefined ? Boolean(data.url_encode) : true,
      overwrite: data.overwrite !== undefined ? Boolean(data.overwrite) : true,
      auto_export: Boolean(data.auto_export),
      auto_export_interval_minutes: data.auto_export_interval_minutes && data.auto_export_interval_minutes >= 5 ? data.auto_export_interval_minutes : 15,
      refresh_media_library: Boolean(data.refresh_media_library),
    }
    strmAutoStatus.value = data.auto_status ?? null
    strmLoaded.value = true
  } catch {
    strmError.value = t('settings.cloud115.strmLoadFailed')
  } finally {
    strmBusy.value = false
  }
}

async function saveStrmConfig() {
  if (!isCloud115.value || strmBusy.value) return
  strmBusy.value = true
  strmNotice.value = ''
  strmError.value = ''
  try {
    const { data } = await request.put<StrmConfig>('/plugins/cloud-115/strm/config', strmConfig.value)
    const { auto_status, ...rest } = data
    strmConfig.value = { ...strmConfig.value, ...rest }
    if (auto_status) strmAutoStatus.value = auto_status
    strmLoaded.value = true
    strmNotice.value = t('settings.cloud115.strmSaved')
  } catch (cause) {
    const msg = isAxiosError(cause) ? (cause.response?.data as { error?: string } | undefined)?.error : undefined
    strmError.value = msg || t('settings.cloud115.strmSaveFailed')
  } finally {
    strmBusy.value = false
  }
}

async function exportTaskStrm(task: { info_hash: string; name: string }, dryRun: boolean) {
  if (!isCloud115.value || strmBusy.value || busy.value) return
  strmBusy.value = true
  strmNotice.value = ''
  strmError.value = ''
  strmExportResult.value = null
  try {
    const { data } = await request.post<StrmExportResult>('/plugins/cloud-115/strm/export', {
      info_hash: task.info_hash,
      task_name: task.name,
      dry_run: dryRun,
    })
    strmExportResult.value = data
    if (data.total === 0) {
      strmNotice.value = t('settings.cloud115.strmEmptyVideos')
    } else if (dryRun) {
      strmNotice.value = t('settings.cloud115.strmPreviewDone', { count: data.generated })
    } else {
      strmNotice.value = t('settings.cloud115.strmExportDone', {
        generated: data.generated,
        skipped: data.skipped,
        failed: data.failed,
      }) + (data.media_library_refreshed ? t('settings.cloud115.strmExportRefreshed') : '')
      if (data.media_library_error) {
        strmError.value = t('settings.cloud115.strmAutoRefreshError', { error: data.media_library_error })
      }
    }
  } catch (cause) {
    const msg = isAxiosError(cause) ? (cause.response?.data as { error?: string } | undefined)?.error : undefined
    strmError.value = msg || t('settings.cloud115.strmExportFailed')
  } finally {
    strmBusy.value = false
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
      <div v-if="isCloud115" class="space-y-2 border-t border-[var(--v2-border)] pt-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h4 class="font-semibold">{{ t('settings.cloud115.strmTitle') }}</h4>
          <button type="button" class="btn btn-outline btn-xs" :disabled="strmBusy" @click="toggleStrmPanel">
            {{ t('settings.cloud115.strmToggle') }}
          </button>
        </div>
        <form v-if="strmOpen" class="space-y-2 rounded-lg border border-[var(--v2-border)] p-3" @submit.prevent="saveStrmConfig">
          <label class="flex items-center gap-2 cursor-pointer">
            <input v-model="strmConfig.enabled" type="checkbox" class="checkbox checkbox-xs" :disabled="strmBusy" />
            <span class="font-semibold">{{ t('settings.cloud115.strmEnable') }}</span>
          </label>
          <label class="block">
            <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmPreset') }}</span>
            <select v-model="strmConfig.preset" class="select select-bordered select-sm w-full" :disabled="strmBusy">
              <option value="local_mount">{{ t('settings.cloud115.strmPresetLocal') }}</option>
              <option value="openlist">{{ t('settings.cloud115.strmPresetOpenList') }}</option>
              <option value="custom">{{ t('settings.cloud115.strmPresetCustom') }}</option>
            </select>
          </label>
          <label v-if="strmConfig.preset !== 'custom'" class="block">
            <span class="mb-1 block font-semibold">
              {{ strmConfig.preset === 'local_mount' ? t('settings.cloud115.strmBasePrefixLocal') : t('settings.cloud115.strmBasePrefixOpenList') }}
            </span>
            <input v-model="strmConfig.base_prefix" type="text"
              :placeholder="strmConfig.preset === 'local_mount' ? '/mnt/115' : 'http://127.0.0.1:5244/d/115'"
              :spellcheck="false" autocomplete="off" :disabled="strmBusy" class="input input-bordered input-sm w-full" />
          </label>
          <label v-else class="block">
            <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmTemplateLabel') }}</span>
            <input v-model="strmConfig.url_template" type="text"
              placeholder="http://127.0.0.1:8095/redirect?pick_code={pick_code}"
              :spellcheck="false" autocomplete="off" :disabled="strmBusy" class="input input-bordered input-sm w-full" />
            <span class="mt-1 block text-[11px] text-[var(--v2-ink-muted)]">{{ t('settings.cloud115.strmTemplateHint') }}</span>
          </label>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <label class="block">
              <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmStripPrefix') }}</span>
              <input v-model="strmConfig.strip_prefix" type="text" :placeholder="t('settings.cloud115.strmStripPrefixPlaceholder')"
                :spellcheck="false" autocomplete="off" :disabled="strmBusy" class="input input-bordered input-sm w-full" />
            </label>
            <label class="block">
              <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmOutputDir') }}</span>
              <input v-model="strmConfig.output_dir" type="text" placeholder=""
                :spellcheck="false" autocomplete="off" :disabled="strmBusy" class="input input-bordered input-sm w-full" />
            </label>
          </div>
          <div class="flex flex-wrap gap-4">
            <label v-if="strmConfig.preset === 'openlist'" class="flex items-center gap-1.5 cursor-pointer">
              <input v-model="strmConfig.url_encode" type="checkbox" class="checkbox checkbox-xs" :disabled="strmBusy" />
              <span>{{ t('settings.cloud115.strmUrlEncode') }}</span>
            </label>
            <label class="flex items-center gap-1.5 cursor-pointer">
              <input v-model="strmConfig.overwrite" type="checkbox" class="checkbox checkbox-xs" :disabled="strmBusy" />
              <span>{{ t('settings.cloud115.strmOverwrite') }}</span>
            </label>
          </div>
          <div class="space-y-2 border-t border-[var(--v2-border)] pt-2">
            <label class="flex items-center gap-1.5 cursor-pointer">
              <input v-model="strmConfig.auto_export" type="checkbox" class="checkbox checkbox-xs" :disabled="strmBusy || !strmConfig.enabled" />
              <span>{{ t('settings.cloud115.strmAutoExport') }}</span>
            </label>
            <label v-if="strmConfig.auto_export" class="block max-w-xs">
              <span class="mb-1 block font-semibold">{{ t('settings.cloud115.strmAutoExportInterval') }}</span>
              <input v-model.number="strmConfig.auto_export_interval_minutes" type="number" min="5" step="1"
                :disabled="strmBusy" class="input input-bordered input-sm w-full" />
            </label>
            <label class="flex items-center gap-1.5 cursor-pointer">
              <input v-model="strmConfig.refresh_media_library" type="checkbox" class="checkbox checkbox-xs" :disabled="strmBusy || !strmConfig.enabled" />
              <span>{{ t('settings.cloud115.strmRefreshMediaLibrary') }}</span>
            </label>
          </div>
          <div v-if="strmAutoStatus && (strmAutoStatus.last_run_at || strmAutoStatus.exported_tasks > 0 || strmAutoStatus.failed_tasks > 0)"
            class="space-y-0.5 rounded bg-base-200/60 p-2 text-[11px] text-[var(--v2-ink-muted)]">
            <div class="font-semibold text-[var(--v2-ink)]">{{ t('settings.cloud115.strmAutoStatusTitle') }}</div>
            <div v-if="strmAutoStatus.last_run_at">{{ t('settings.cloud115.strmAutoLastRun', { time: strmAutoStatus.last_run_at }) }}</div>
            <div>
              {{ t('settings.cloud115.strmAutoExportedCount', { tasks: strmAutoStatus.exported_tasks, total: strmAutoStatus.total_exported }) }}
              <span v-if="strmAutoStatus.failed_tasks > 0"> · {{ t('settings.cloud115.strmAutoFailedCount', { count: strmAutoStatus.failed_tasks }) }}</span>
            </div>
            <div v-if="strmAutoStatus.last_refreshed" class="text-success">{{ t('settings.cloud115.strmAutoRefreshed') }}</div>
            <div v-if="strmAutoStatus.last_refresh_error" class="text-error">{{ t('settings.cloud115.strmAutoRefreshError', { error: strmAutoStatus.last_refresh_error }) }}</div>
            <div v-if="strmAutoStatus.last_error" class="text-error break-all">{{ strmAutoStatus.last_error }}</div>
          </div>
          <div>
            <button type="submit" class="btn btn-primary btn-xs" :disabled="strmBusy">{{ t('settings.cloud115.strmSave') }}</button>
          </div>
        </form>
      </div>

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
            <li v-for="task in result.tasks" :key="task.info_hash" class="flex flex-wrap items-center justify-between gap-2 py-1.5">
              <span class="min-w-0 flex-1 break-all">{{ task.name || task.info_hash }}</span>
              <div class="flex flex-wrap items-center gap-2">
                <span class="whitespace-nowrap">{{ copy('status.' + task.status) }} · {{ task.progress }}%</span>
                <template v-if="isCloud115 && task.status === 'completed'">
                  <button type="button" class="btn btn-ghost btn-xs" :disabled="strmBusy || busy" @click="exportTaskStrm(task, true)">
                    {{ t('settings.cloud115.strmPreviewBtn') }}
                  </button>
                  <button type="button" class="btn btn-outline btn-xs" :disabled="strmBusy || busy" @click="exportTaskStrm(task, false)">
                    {{ t('settings.cloud115.strmExportBtn') }}
                  </button>
                </template>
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
            <span v-if="item.target_url" class="block text-[var(--v2-ink-muted)]">→ {{ item.target_url }}</span>
            <span v-if="item.error" class="block text-error">{{ item.error }}</span>
          </li>
        </ul>
      </div>
    </template>
    <p v-if="notice" role="status" class="text-success">{{ noticeFromAction ? label(notice) : copy(notice) }}</p>
    <p v-if="error" role="alert" class="text-error">{{ copy(error) }}</p>
  </section>
</template>
