<script setup lang="ts">
import Cloud115StrmConfigCard from './Cloud115StrmConfigCard.vue'
import PluginPanelActionList from './PluginPanelActionList.vue'
import PluginPanelCredentialCard from './PluginPanelCredentialCard.vue'
import { usePluginPanel, type PanelPlugin } from '../composables/usePluginPanel'

const props = defineProps<{ plugin: PanelPlugin }>()

const {
  t, official, isCloud115, config, available, tokenInput, inputs, pages, actions,
  busy, activeActionId, notice, noticeFromAction, error, errorFromAction,
  strmOpen, strmLoaded, strmBusy, strmNotice, strmError, strmConflictHint, strmConfig,
  strmAutoStatus, strmExportResult, toggleStrmPanel, loadStrmConfig, saveStrmConfig, exportTaskStrm,
  label, copy, loadConfig, updateToken, execute,
} = usePluginPanel(() => props.plugin)
</script>

<template>
  <section class="space-y-3 border-t border-[var(--v2-border)] pt-3 text-xs" :aria-busy="busy || strmBusy">
    <template v-if="plugin.panel.credential">
      <div v-if="!config && busy" data-testid="plugin-panel-skeleton" class="v2-panel-muted animate-pulse space-y-2 p-3">
        <div class="h-3 w-36 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-8 w-full rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-6 w-24 rounded bg-[var(--v2-surface-2)]"></div>
      </div>
      <PluginPanelCredentialCard
        v-else
        v-model:token-input="tokenInput"
        :plugin-url="plugin.url"
        :credential-label="plugin.panel.credential.label"
        :credential-required="plugin.panel.credential.required"
        :config="config"
        :busy="busy"
        :official="official"
        @retry-config="loadConfig"
        @save-token="updateToken('save')"
        @clear-token="updateToken('clear')"
      />
    </template>

    <template v-if="available">
      <Cloud115StrmConfigCard
        v-if="isCloud115"
        :open="strmOpen"
        :loaded="strmLoaded"
        :busy="strmBusy"
        :notice="strmNotice"
        :error="strmError"
        :conflict-hint="strmConflictHint"
        :config="strmConfig"
        :auto-status="strmAutoStatus"
        :placeholder="t('settings.cloud115.strmStripPrefixPlaceholder')"
        @toggle="toggleStrmPanel"
        @retry="loadStrmConfig"
        @save="saveStrmConfig"
        @update:config="strmConfig = $event"
      />
      <PluginPanelActionList
        :actions="actions"
        :inputs="inputs"
        :busy="busy"
        :active-action-id="activeActionId"
        :is-cloud115="isCloud115"
        :official="official"
        :strm-busy="strmBusy"
        :strm-notice="strmNotice"
        :strm-error="strmError"
        :strm-export-result="strmExportResult"
        @execute="(action, page) => execute(action, page)"
        @update-input="(id, val) => (inputs[id] = val)"
        @clear-page="id => delete pages[id]"
        @export-strm="(task, dryRun) => exportTaskStrm(task, dryRun)"
      />
    </template>
    <p v-if="notice" role="status" class="text-success break-words">{{ noticeFromAction ? label(notice) : copy(notice) }}</p>
    <p v-if="error" role="alert" class="text-error break-words">{{ errorFromAction ? error : copy(error) }}</p>
  </section>
</template>
