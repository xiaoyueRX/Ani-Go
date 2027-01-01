<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

interface PanelAction {
  id: string
  label: string
  input?: { key: string; label: string; placeholder?: string; format?: string }
  result: 'message' | 'tasks'
}
interface TaskItem {
  info_hash: string
  file_id?: string
  name: string
  status: string
  progress: number
}
interface TaskPage {
  page: number
  page_count: number
  tasks: TaskItem[]
}
interface StrmExportItem {
  cloud_path: string
  strm_path?: string
  source_name?: string
  target_url?: string
  status: string
  error?: string
}

const props = defineProps<{
  actions: { action: PanelAction; result?: TaskPage }[]
  inputs: Record<string, string>
  busy: boolean
  activeActionId: string
  isCloud115: boolean
  official: boolean
  strmBusy: boolean
  strmNotice: string
  strmError: string
  strmExportResult: { items: StrmExportItem[] } | null
}>()

const emit = defineEmits<{
  (e: 'execute', action: PanelAction, page: number): void
  (e: 'updateInput', actionId: string, value: string): void
  (e: 'clearPage', actionId: string): void
  (e: 'exportStrm', task: TaskItem, dryRun: boolean): void
}>()

const { t, te } = useI18n()
const showAllStrmItems = ref(false)
watch(() => props.strmExportResult, () => {
  showAllStrmItems.value = false
})
const label = (value: string) => (props.official && te(value) ? t(value) : value)
const copy = (key: string) => t('settings.pluginPanel.' + key)
</script>

<template>
  <div class="space-y-3">
    <div v-for="{ action, result } in actions" :key="action.id" class="space-y-2 border-t border-[var(--v2-border)] pt-2">
      <form class="space-y-2" @submit.prevent="emit('execute', action, action.input ? 1 : result?.page ?? 1)">
        <label v-if="action.input" class="block">
          <span class="mb-1 block font-semibold">{{ label(action.input.label) }}</span>
          <input
            :value="inputs[action.id] ?? ''"
            type="text"
            :placeholder="action.input.placeholder && label(action.input.placeholder)"
            :name="action.input.key"
            :spellcheck="false"
            autocomplete="off"
            :disabled="busy"
            class="v2-input v2-input-sm w-full"
            @input="emit('updateInput', action.id, ($event.target as HTMLInputElement).value); emit('clearPage', action.id)"
          />
        </label>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h4 v-if="action.result === 'tasks'" class="font-semibold">{{ label(action.label) }}</h4>
          <button
            type="submit"
            class="v2-btn v2-btn-sm h-auto min-h-6 max-w-full whitespace-normal [overflow-wrap:anywhere]"
            :class="action.result === 'tasks' ? 'v2-btn' : 'v2-btn-primary'"
            :disabled="busy || (!!action.input && !inputs[action.id]?.trim())"
          >
            {{ action.result === 'tasks' ? t('common.refresh') : label(action.label) }}
          </button>
        </div>
      </form>

      <div v-if="busy && activeActionId === action.id" data-testid="plugin-panel-action-skeleton" class="v2-panel-muted animate-pulse space-y-2 p-2.5">
        <div v-for="i in 3" :key="i" class="h-4 w-full rounded bg-[var(--v2-surface-2)]"></div>
      </div>
      <template v-else-if="result">
        <ul v-if="result.tasks.length" class="divide-y divide-[var(--v2-border)]">
          <li v-for="task in result.tasks" :key="task.info_hash || task.file_id || task.name" class="flex flex-col sm:flex-row sm:items-center justify-between gap-1.5 sm:gap-2 py-1.5 min-w-0">
            <span class="min-w-0 flex-1 break-all [overflow-wrap:anywhere]">{{ task.name || task.info_hash }}</span>
            <div class="flex flex-wrap items-center justify-between sm:justify-end gap-2 w-full sm:w-auto shrink-0">
              <span class="whitespace-nowrap">{{ copy('status.' + task.status) }} · {{ task.progress }}%</span>
              <div v-if="isCloud115 && task.status === 'completed'" class="flex flex-wrap items-center gap-1.5">
                <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="strmBusy || busy" @click="emit('exportStrm', task, true)">
                  {{ t('settings.cloud115.strmPreviewBtn') }}
                </button>
                <button type="button" class="v2-btn v2-btn-sm" :disabled="strmBusy || busy" @click="emit('exportStrm', task, false)">
                  {{ t('settings.cloud115.strmExportBtn') }}
                </button>
              </div>
            </div>
          </li>
        </ul>
        <p v-else>{{ copy('empty') }}</p>
        <div v-if="result.page_count > 1" class="flex flex-wrap items-center justify-between gap-2">
          <button class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="busy || result.page <= 1" @click="emit('execute', action, result.page - 1)">{{ copy('previous') }}</button>
          <span class="whitespace-nowrap">{{ t('settings.pluginPanel.page', { page: result.page, count: result.page_count }) }}</span>
          <button class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="busy || result.page >= result.page_count" @click="emit('execute', action, result.page + 1)">{{ copy('next') }}</button>
        </div>
      </template>
    </div>

    <div v-if="isCloud115 && (strmNotice || strmError || strmExportResult)" class="space-y-1.5 border-t border-[var(--v2-border)] pt-2">
      <p v-if="strmNotice" role="status" class="text-emerald-400 break-words">{{ strmNotice }}</p>
      <p v-if="strmError" role="alert" class="text-red-400 break-words">{{ strmError }}</p>
      <ul v-if="strmExportResult && strmExportResult.items.length" class="space-y-1 rounded bg-[var(--v2-surface-2)]/60 p-2 font-mono text-[11px] max-h-60 overflow-y-auto">
        <li v-for="item in (showAllStrmItems ? strmExportResult.items : strmExportResult.items.slice(0, 10))" :key="item.cloud_path" class="break-all [overflow-wrap:anywhere]">
          <span class="font-semibold">[{{ item.status }}]</span> {{ item.strm_path || item.source_name }}
          <span v-if="item.target_url" class="block break-all [overflow-wrap:anywhere] text-[var(--v2-ink-muted)]">→ {{ item.target_url }}</span>
          <span v-if="item.error" class="block text-red-400 break-words">{{ item.error }}</span>
        </li>
        <li v-if="strmExportResult.items.length > 10" class="flex flex-wrap items-center justify-between gap-2 pt-1 text-[var(--v2-ink-muted)]">
          <span v-if="!showAllStrmItems">{{ t('settings.cloud115.strmMoreItems', { count: strmExportResult.items.length - 10 }) }}</span>
          <button
            type="button"
            data-testid="strm-toggle-all-btn"
            class="v2-btn v2-btn-ghost v2-btn-sm shrink-0 font-sans"
            @click="showAllStrmItems = !showAllStrmItems"
          >
            {{ showAllStrmItems ? t('settings.cloud115.strmCollapseItems') : t('settings.cloud115.strmExpandAll', { total: strmExportResult.items.length }) }}
          </button>
        </li>
      </ul>
    </div>
  </div>
</template>
