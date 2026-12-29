<script setup lang="ts">
import { ref, onMounted, watch, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ThemeAppearancePanel from '../components/v2/ThemeAppearancePanel.vue'
import NotificationCenterPanel from '../components/NotificationCenterPanel.vue'
import AutoWashPanel from '../components/AutoWashPanel.vue'
import MediaSyncCleanupPanel from '../components/MediaSyncCleanupPanel.vue'
import RemoteRelayPanel from '../components/RemoteRelayPanel.vue'
import CacheStatsCard from '../components/v2/CacheStatsCard.vue'
import SettingsTabNav from '../components/settings/SettingsTabNav.vue'
import SettingsGenericSections from '../components/settings/SettingsGenericSections.vue'
import SettingsMirrorsTab from '../components/settings/SettingsMirrorsTab.vue'
import SettingsAiTab from '../components/settings/SettingsAiTab.vue'
import SettingsCustomRegexTab from '../components/settings/SettingsCustomRegexTab.vue'
import SettingsNotifyTab from '../components/settings/SettingsNotifyTab.vue'
import SettingsPluginsTab from '../components/settings/SettingsPluginsTab.vue'
import SettingsBackupTab from '../components/settings/SettingsBackupTab.vue'
import SettingsLogsTab from '../components/settings/SettingsLogsTab.vue'
import SettingsAccountTab from '../components/settings/SettingsAccountTab.vue'
import { Check, AlertCircle, X } from 'lucide-vue-next'
import { useSettingsCore } from '../composables/useSettingsCore'
import { useSettingsIntegrations } from '../composables/useSettingsIntegrations'
import { useSettingsPageState } from '../composables/useSettingsPageState'

const { t } = useI18n()
const router = useRouter()
const route = useRoute()

const settings = ref<Record<string, string>>({})
const activeTab = ref(route.query.tab ? String(route.query.tab) : 'paths')
const defaultMediaPaths = {
  anime: { placeholder: './TV/Media/番剧' }.placeholder,
  movie: { placeholder: './TV/Media/剧场版' }.placeholder,
}

watch(() => route.query.tab, (nextTab) => {
  if (typeof nextTab === 'string' && nextTab) activeTab.value = nextTab
})

let isPluginActiveRef: (id: string) => boolean = () => false
const core = useSettingsCore({
  t, router, settings, activeTab, isPluginActive: (id: string) => isPluginActiveRef(id), defaultMediaPaths,
})
const integrations = useSettingsIntegrations({
  t, settings, activeTab, error: core.error, saved: core.saved, getVal: core.getVal, setVal: core.setVal,
})
isPluginActiveRef = integrations.isPluginActive

const {
  savingSettings, settingsReady, loading, error, saved, bgmGuardRefreshTick, currentVersion,
  fetchSettings, saveAll, avatarError, avatarSuccess, clearAvatar, getVal, setVal,
  handleAvatarFileChange, testDownloader, testingDownloaderKey, customRegexList, customRegexLoading,
  customRegexSaved, fetchCustomRegex, saveCustomRegex,
} = core
const {
  fetchPlugins, pollLogsIfVisible, stopLogPolling, pluginList, pluginListError, pluginSourceFilter,
  visiblePlugins, togglePlugin, deletePlugin, isPluginActive, pluginRunning, showPluginModal,
  pluginModalTab, pluginForm, pluginJsonText, pluginJsonError, openAddPluginModal, submitPluginForm, exportPluginsJSON,
  handlePluginFileImport, notifyLogs, notifyLogsLoading, notifyLogsTotal, notifyLogsPage, notifyFilterChannel,
  notifyFilterStatus, fetchNotifyLogs, fetchNotifyStats, reloadPlugins,
} = integrations

const {
  tabGroups, allFlatTabs, tabSwitching, clearTabSwitchTimer,
  handleGlobalKeydown, loadTabResources, settingsCtx,
} = useSettingsPageState({ t, settings, activeTab, core, integrations })

onMounted(() => {
  fetchSettings()
  fetchPlugins()
  loadTabResources(activeTab.value)
  window.addEventListener('keydown', handleGlobalKeydown)
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', pollLogsIfVisible)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleGlobalKeydown)
  if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', pollLogsIfVisible)
  clearTabSwitchTimer()
  stopLogPolling()
})

defineExpose({
  avatarError, avatarSuccess, clearAvatar, getVal, setVal, handleAvatarFileChange,
  testDownloader, testingDownloaderKey, customRegexList, customRegexSaved,
  fetchCustomRegex, saveCustomRegex, pluginList, pluginListError, pluginSourceFilter,
  visiblePlugins, togglePlugin, deletePlugin, isPluginActive, pluginRunning, showPluginModal,
  pluginModalTab, pluginForm, pluginJsonText, pluginJsonError, openAddPluginModal,
  submitPluginForm, exportPluginsJSON, handlePluginFileImport, notifyLogs, notifyLogsLoading,
  notifyLogsTotal, notifyLogsPage, notifyFilterChannel, notifyFilterStatus, fetchNotifyLogs,
  fetchNotifyStats, reloadPlugins,
})
</script>

<template>
  <div class="space-y-5 pb-16">
    <section class="v2-panel p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div class="flex items-center gap-3 min-w-0">
        <div>
          <div class="flex items-center gap-2.5 flex-wrap">
            <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('settings.title') }}</h1>
            <span v-if="currentVersion" class="v2-pill font-mono text-[11px]">{{ currentVersion }}</span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.subtitle') }}</p>
        </div>
      </div>

      <button type="button" @click="saveAll" class="v2-btn v2-btn-primary shrink-0" :disabled="loading || !settingsReady || savingSettings || customRegexLoading">
        <Check :size="15" />
        <span>{{ $t('settings.saveAll') }}</span>
        <kbd class="hidden md:inline-block font-mono text-[10px] px-1.5 py-0.5 rounded bg-black/20">{{ $t('settings.ctrlS') }}</kbd>
      </button>
    </section>

    <div v-if="saved" class="v2-panel border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
      <span>{{ $t('settings.updateSuccess') }} — {{ $t('settings.updateSuccessDesc') }}</span>
      <button type="button" :aria-label="$t('common.close')" @click="saved = false"><X :size="14" /></button>
    </div>

    <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
      <span>{{ error }}</span>
      <button type="button" :aria-label="$t('common.close')" @click="error = ''"><X :size="14" /></button>
    </div>

    <div v-if="loading" data-testid="settings-loading-skeleton" class="flex flex-col lg:flex-row gap-6 items-start animate-pulse">
      <div class="hidden lg:block w-60 shrink-0 v2-panel p-3 space-y-3">
        <div class="h-3 w-16 rounded bg-[var(--v2-surface-2)]"></div>
        <div v-for="i in 6" :key="`nav-${i}`" class="h-8 rounded-lg bg-[var(--v2-surface-2)]"></div>
      </div>
      <div class="flex-1 min-w-0 w-full space-y-4">
        <div class="v2-panel p-5 sm:p-6 space-y-4">
          <div class="h-4 w-40 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3 w-64 rounded bg-[var(--v2-surface-2)]"></div>
          <div v-for="i in 3" :key="`field-${i}`" class="h-10 rounded-lg bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>
    </div>

    <div v-else class="flex flex-col lg:flex-row gap-6 items-start">
      <SettingsTabNav :active-tab="activeTab" :all-flat-tabs="allFlatTabs" :tab-groups="tabGroups" @select="activeTab = $event" />

      <div class="flex-1 min-w-0 w-full space-y-5">
        <div v-if="tabSwitching" data-testid="settings-tab-skeleton" class="v2-panel p-5 sm:p-6 space-y-3 animate-pulse">
          <div class="h-4 w-36 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3 w-56 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-10 rounded-lg bg-[var(--v2-surface-2)]"></div>
        </div>
        <div :class="{ 'opacity-60 pointer-events-none transition-opacity': tabSwitching }" class="space-y-5">
          <ThemeAppearancePanel v-if="activeTab === 'appearance'" />
          <NotificationCenterPanel v-if="activeTab === 'notifications'" />
          <RemoteRelayPanel v-if="activeTab === 'relay'" />
          <SettingsMirrorsTab :ctx="settingsCtx" />
          <MediaSyncCleanupPanel v-if="activeTab === 'bangumi'" :bgm-refresh-tick="bgmGuardRefreshTick" />

          <div v-if="activeTab === 'ai'" class="v2-panel border-amber-500/35 bg-amber-500/8 p-5 space-y-2.5">
            <div class="flex items-center gap-2 font-bold text-sm text-amber-400">
              <AlertCircle :size="17" />
              <span>{{ $t('settings.ai.warningTitle') }}</span>
            </div>
            <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.ai.warningDesc') }}</p>
            <div class="flex flex-wrap items-center gap-2 pt-1">
              <span class="v2-pill !h-auto !whitespace-normal max-w-full py-1 leading-snug font-mono text-[11px] border-amber-500/30 text-amber-400">{{ $t('settings.ai.badgeRecommend') }}: DeepSeek-V3 / Gemini 2.0 Flash / Ollama</span>
              <span class="v2-pill !h-auto !whitespace-normal max-w-full py-1 leading-snug font-mono text-[11px] border-amber-500/30 text-amber-400">{{ $t('settings.ai.badgeProtection') }}</span>
            </div>
          </div>

          <SettingsGenericSections :ctx="settingsCtx" />
          <SettingsAiTab :ctx="settingsCtx" />
          <AutoWashPanel v-if="activeTab === 'wash'" />
          <SettingsCustomRegexTab :ctx="settingsCtx" />
          <SettingsNotifyTab :ctx="settingsCtx" />
          <SettingsPluginsTab :ctx="settingsCtx" />
          <SettingsBackupTab :ctx="settingsCtx" />
          <CacheStatsCard v-if="activeTab === 'logs'" />
          <SettingsLogsTab :ctx="settingsCtx" />
          <SettingsAccountTab :ctx="settingsCtx" />
        </div>
      </div>
    </div>
  </div>
</template>
