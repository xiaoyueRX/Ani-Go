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
import SettingsHeaderBanners from '../components/settings/SettingsHeaderBanners.vue'
import SettingsTabNav from '../components/settings/SettingsTabNav.vue'
import SettingsGenericSections from '../components/settings/SettingsGenericSections.vue'
import SettingsMirrorsTab from '../components/settings/SettingsMirrorsTab.vue'
import SettingsAiTab from '../components/settings/SettingsAiTab.vue'
import SettingsMcpPolicyCard from '../components/settings/SettingsMcpPolicyCard.vue'
import SettingsCustomRegexTab from '../components/settings/SettingsCustomRegexTab.vue'
import SettingsNotifyTab from '../components/settings/SettingsNotifyTab.vue'
import SettingsPluginsTab from '../components/settings/SettingsPluginsTab.vue'
import SettingsBackupTab from '../components/settings/SettingsBackupTab.vue'
import SettingsLogsTab from '../components/settings/SettingsLogsTab.vue'
import SettingsAccountTab from '../components/settings/SettingsAccountTab.vue'
import { AlertCircle } from 'lucide-vue-next'
import { useSettingsCore } from '../composables/useSettingsCore'
import { useSettingsIntegrations } from '../composables/useSettingsIntegrations'
import { useSettingsPageState } from '../composables/useSettingsPageState'

const { t, locale } = useI18n()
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
  t, locale, settings, activeTab, error: core.error, saved: core.saved, getVal: core.getVal, setVal: core.setVal,
  fetchSettings: core.fetchSettings, fetchCustomRegex: core.fetchCustomRegex,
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
  <div class="space-y-5">
    <SettingsHeaderBanners
      :current-version="currentVersion"
      :loading="loading"
      :settings-ready="settingsReady"
      :saving-settings="savingSettings"
      :custom-regex-loading="customRegexLoading"
      :saved="saved"
      :error="error"
      @save-all="saveAll"
      @dismiss-saved="saved = false"
      @dismiss-error="error = ''"
    />

    <div v-if="!loading" class="flex flex-col lg:flex-row gap-6 items-start">
      <SettingsTabNav :active-tab="activeTab" :all-flat-tabs="allFlatTabs" :tab-groups="tabGroups" @select="activeTab = $event" />

      <div class="flex-1 min-w-0 w-full space-y-5">
        <div v-if="tabSwitching" data-testid="settings-tab-skeleton" class="v2-panel p-5 sm:p-6 space-y-4 animate-pulse">
          <div class="space-y-2 border-b border-[var(--v2-border)] pb-3">
            <div class="h-4 w-36 rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-56 max-w-full rounded bg-[var(--v2-surface-2)]"></div>
          </div>
          <div class="grid gap-3">
            <div class="h-10 rounded-lg bg-[var(--v2-surface-2)]"></div>
            <div class="h-10 rounded-lg bg-[var(--v2-surface-2)]"></div>
          </div>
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
              <span class="v2-pill !h-auto !whitespace-normal max-w-full py-1 leading-snug text-[11px] border-amber-500/30 text-amber-400">{{ $t('settings.ai.badgeRecommend') }}: DeepSeek-V3 / Gemini 2.0 Flash / Ollama</span>
              <span class="v2-pill !h-auto !whitespace-normal max-w-full py-1 leading-snug text-[11px] border-amber-500/30 text-amber-400">{{ $t('settings.ai.badgeProtection') }}</span>
            </div>
          </div>

          <SettingsGenericSections :ctx="settingsCtx" />
          <SettingsAiTab :ctx="settingsCtx" />
          <SettingsMcpPolicyCard v-if="activeTab === 'ai'" />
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
