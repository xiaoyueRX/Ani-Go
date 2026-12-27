<script setup lang="ts">
import { ref, onMounted, computed, watch, onUnmounted, reactive } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ThemeAppearancePanel from '../components/v2/ThemeAppearancePanel.vue'
import NotificationCenterPanel from '../components/NotificationCenterPanel.vue'
import AutoWashPanel from '../components/AutoWashPanel.vue'
import MediaSyncCleanupPanel from '../components/MediaSyncCleanupPanel.vue'
import RemoteRelayPanel from '../components/RemoteRelayPanel.vue'
import CacheStatsCard from '../components/v2/CacheStatsCard.vue'
import SettingsMirrorsTab from '../components/settings/SettingsMirrorsTab.vue'
import SettingsAiTab from '../components/settings/SettingsAiTab.vue'
import SettingsCustomRegexTab from '../components/settings/SettingsCustomRegexTab.vue'
import SettingsNotifyTab from '../components/settings/SettingsNotifyTab.vue'
import SettingsPluginsTab from '../components/settings/SettingsPluginsTab.vue'
import SettingsBackupTab from '../components/settings/SettingsBackupTab.vue'
import SettingsLogsTab from '../components/settings/SettingsLogsTab.vue'
import SettingsAccountTab from '../components/settings/SettingsAccountTab.vue'
import {
  Check, Antenna, Download,
  Folder, Bell, BellRing, Cpu,
  Timer, Lock, FileText,
  Eye, EyeOff, RefreshCw,
  Database, Sparkles, Palette,
  Play, AlertCircle, Globe, X,
  CloudDownload, SlidersHorizontal
} from 'lucide-vue-next'
import { useSettingsCore } from '../composables/useSettingsCore'
import { useSettingsIntegrations } from '../composables/useSettingsIntegrations'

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
  if (typeof nextTab === 'string' && nextTab) {
    activeTab.value = nextTab
  }
})

let isPluginActiveRef: (id: string) => boolean = () => false

const {
  savedSettings, savingSettings, settingsRead, settingsReady, loading, error, saved, showPasswords,
  mirrorTesting, mirrorResults, selectedMirror, bgmGuardRefreshTick,
  avatarUploading, avatarFileInput, avatarError, avatarSuccess,
  oldPassword, newPassword, confirmPassword, changingPassword, passwordMsg, passwordError,
  latestVersion, hasNewVersion, updating, triggerUpdate, canSelfUpdate, currentVersion,
  checkingUpdate, manualCheckMsg, manualCheckMsgType, manualCheckResult,
  sectionsByTab, allFields, currentTabSections,
  getVal, setVal, isConfigured, isSwitchEnabled, toggleSwitch, togglePassword, inputType, selectValue,
  customRegexList, savedRegex, regexRead, customRegexCompiled, customRegexLoading, customRegexSaved,
  regexTestTitle, regexTestResult, regexTesting,
  rssInspectUrl, rssInspectResult, rssInspectLoading, rssInspectError,
  fetchCustomRegex, changedRegexSettings, rememberSavedRegex, saveCustomRegex,
  runRegexTest, runRSSInspect, fillMikanRSS,
  fetchSettings, saveAll, testMirrors, selectMirror, testingDownloaderKey, testDownloader,
  triggerAvatarSelect, isValidAvatarUrl, handleAvatarFileChange, saveAvatarUrl, clearAvatar,
  changePassword, triggerManualCheckUpdate, toggleAutoCheckUpdate,
} = useSettingsCore({
  t,
  router,
  settings,
  activeTab,
  isPluginActive: (id: string) => isPluginActiveRef(id),
  defaultMediaPaths,
})

const {
  modelLoading, modelOptions,
  backupLoading, backupList, creatingBackup, restoringBackup, deletingBackup, showBackupEpisodes,
  pluginLoading, pluginList, pluginListError, customPlugins, pluginListRequest,
  pendingPlugins, pluginSourceFilter, visiblePlugins,
  showPluginModal, pluginModalTab, pluginForm, pluginJsonText, pluginJsonError,
  pluginSaving, pluginFileReading, pluginFileRequest, availablePluginEvents,
  logs, logLoading, logFilter, autoRefreshLogs, autoScrollBottom, logContainerRef,
  logTimer, logLevels, currentLogLevel,
  pluginRunning, isPluginActive, pluginIconComponent, enableNotifyPlugin,
  showMcpToken, generatedMcpToken, mcpConfigured, mcpGeneratingToken,
  mcpEndpointUrl, mcpClaudeConfigJson, generateMCPToken, copyText, copyClaudeConfig, copyCursorConfig,
  notifyLogs, notifyLogsLoading, notifyRead, notifyLogsTotal, notifyLogsPage, notifyLogsPageSize,
  notifyFilterChannel, notifyFilterStatus, notifyStats, clearingLogs,
  fetchNotifyStats, fetchNotifyLogs, clearNotifyLogs, sendTestNotify,
  fetchAIModels, connectBangumi,
  fetchPlugins, reloadPlugins, togglePlugin, deletePlugin,
  openAddPluginModal, newCustomPluginID, submitPluginForm, exportPluginsJSON, handlePluginFileImport,
  showMigrateModal, migrateMode, migrateFile, migratePath, migrating, migrateResult, migrateError,
  openMigrateModal, onMigrateFileSelect, executeMigration,
  fetchBackupList, createBackup, restoreBackup, deleteBackup, downloadBackup,
  formatBackupSize, formatBackupTime,
  fetchLogs, copyAllLogs, pollLogsIfVisible, stopLogPolling,
} = useSettingsIntegrations({
  t,
  settings,
  activeTab,
  error,
  saved,
  getVal,
  setVal,
})

isPluginActiveRef = isPluginActive

const filteredLogs = computed(() => {
  let list = Array.isArray(logs.value) ? logs.value : []
  if (currentLogLevel.value === 'error') {
    list = list.filter(l => typeof l === 'string' && (l.includes('❌') || l.includes('ERROR') || l.includes('error') || l.includes('failed')))
  } else if (currentLogLevel.value === 'warn') {
    list = list.filter(l => typeof l === 'string' && (l.includes('⚠️') || l.includes('WARN') || l.includes('warn')))
  } else if (currentLogLevel.value === 'info') {
    list = list.filter(l => typeof l === 'string' && (l.includes('✅') || l.includes('ℹ️') || l.includes('SUCCESS') || l.includes('success')))
  } else if (currentLogLevel.value === 'plugin') {
    list = list.filter(l => typeof l === 'string' && (l.includes('🔗') || l.includes('🚀') || l.includes('插件') || l.includes('plugin')))
  }
  if (!logFilter.value.trim()) return list
  const q = logFilter.value.toLowerCase()
  return list.filter(l => typeof l === 'string' && l.toLowerCase().includes(q))
})



const tabGroups = computed(() => {
  const rawGroups = [
    {
      name: t('settings.groups.core'),
      tabs: [
        { key: 'appearance', label: t('settings.p10.tabAppearance'), icon: Palette },
        { key: 'paths', label: t('settings.tabs.paths'), icon: Folder },
        { key: 'downloader', label: t('settings.tabs.downloader'), icon: Download },
        { key: 'relay', label: t('settings.tabs.relay'), icon: CloudDownload },
      ]
    },
    {
      name: t('settings.groups.sources'),
      tabs: [
        { key: 'sources', label: t('settings.tabs.sources'), icon: Globe },
        { key: 'mikan', label: t('settings.tabs.mikan'), icon: Antenna },
        { key: 'bangumi', label: t('settings.tabs.bangumi'), icon: Antenna },
      ]
    },
    {
      name: t('settings.groups.extensions'),
      tabs: [
        { key: 'plugins', label: t('settings.tabs.plugins'), icon: Sparkles },
        { key: 'ai', label: t('settings.tabs.ai'), icon: Cpu },
        { key: 'customRegex', label: t('settings.sections.customRegex'), icon: FileText },
        { key: 'notifications', label: t('settings.tabs.notifications'), icon: BellRing },
        { key: 'wash', label: t('settings.tabs.wash'), icon: SlidersHorizontal },
        { key: 'notify', label: t('settings.tabs.notify'), icon: Bell, pluginRequired: 'extended-notifiers' },
      ]
    },
    {
      name: t('settings.groups.system'),
      tabs: [
        { key: 'scheduler', label: t('settings.tabs.scheduler'), icon: Timer },
        { key: 'backup', label: t('settings.tabs.backup'), icon: Database },
        { key: 'logs', label: t('settings.tabs.logs'), icon: FileText },
        { key: 'account', label: t('settings.tabs.account'), icon: Lock },
      ]
    }
  ]

  return rawGroups.map(g => ({
    ...g,
    tabs: g.tabs.filter((tab: any) => !tab.pluginRequired || isPluginActive(tab.pluginRequired))
  }))
})

const allFlatTabs = computed(() => tabGroups.value.flatMap(g => g.tabs))



function handleGlobalKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    saveAll()
  }
}

function loadTabResources(tab: string) {
  if (tab === 'logs') fetchLogs()
  else if (tab === 'customRegex') fetchCustomRegex()
  else if (tab === 'backup') fetchBackupList()
  else if (tab === 'notify') {
    fetchNotifyLogs()
    fetchNotifyStats()
  }
}

watch(activeTab, (newTab) => {
  loadTabResources(newTab)
})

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
  stopLogPolling()
})

const settingsCtx = reactive({
  canSelfUpdate,
  triggerUpdate,
  updating,
  hasNewVersion,
  latestVersion,
  currentVersion,
  triggerManualCheckUpdate,
  handleAvatarFileChange,
  handlePluginFileImport,
  availablePluginEvents,
  toggleAutoCheckUpdate,
  changedRegexSettings,
  testingDownloaderKey,
  customRegexCompiled,
  handleGlobalKeydown,
  onMigrateFileSelect,
  mcpClaudeConfigJson,
  triggerAvatarSelect,
  notifyFilterChannel,
  pluginIconComponent,
  bgmGuardRefreshTick,
  rememberSavedRegex,
  enableNotifyPlugin,
  customRegexLoading,
  notifyFilterStatus,
  openAddPluginModal,
  manualCheckMsgType,
  currentTabSections,
  mcpGeneratingToken,
  pluginSourceFilter,
  showBackupEpisodes,
  notifyLogsPageSize,
  notifyLogsLoading,
  rssInspectLoading,
  pollLogsIfVisible,
  exportPluginsJSON,
  generatedMcpToken,
  manualCheckResult,
  newCustomPluginID,
  pluginFileReading,
  pluginListRequest,
  pluginFileRequest,
  submitPluginForm,
  copyCursorConfig,
  fetchCustomRegex,
  executeMigration,
  customRegexSaved,
  isValidAvatarUrl,
  showMigrateModal,
  fetchNotifyStats,
  copyClaudeConfig,
  loadTabResources,
  generateMCPToken,
  openMigrateModal,
  formatBackupTime,
  formatBackupSize,
  rssInspectResult,
  changingPassword,
  autoScrollBottom,
  isSwitchEnabled,
  pluginJsonError,
  fetchBackupList,
  showPluginModal,
  avatarUploading,
  confirmPassword,
  saveCustomRegex,
  fetchNotifyLogs,
  restoringBackup,
  clearNotifyLogs,
  pluginListError,
  notifyLogsTotal,
  currentLogLevel,
  regexTestResult,
  customRegexList,
  rssInspectError,
  avatarFileInput,
  autoRefreshLogs,
  logContainerRef,
  isPluginActive,
  regexTestTitle,
  sendTestNotify,
  downloadBackup,
  testDownloader,
  connectBangumi,
  pluginModalTab,
  pendingPlugins,
  changePassword,
  mcpEndpointUrl,
  checkingUpdate,
  savingSettings,
  pluginJsonText,
  selectedMirror,
  deletingBackup,
  visiblePlugins,
  creatingBackup,
  notifyLogsPage,
  manualCheckMsg,
  togglePassword,
  migrateResult,
  showPasswords,
  restoreBackup,
  mirrorResults,
  mirrorTesting,
  passwordError,
  settingsReady,
  sectionsByTab,
  reloadPlugins,
  mcpConfigured,
  saveAvatarUrl,
  rssInspectUrl,
  avatarSuccess,
  fetchAIModels,
  customPlugins,
  pluginRunning,
  pluginLoading,
  fetchSettings,
  runRSSInspect,
  savedSettings,
  backupLoading,
  runRegexTest,
  toggleSwitch,
  deletePlugin,
  regexTesting,
  createBackup,
  fetchPlugins,
  pluginSaving,
  deleteBackup,
  settingsRead,
  filteredLogs,
  fillMikanRSS,
  showMcpToken,
  selectMirror,
  migrateError,
  clearingLogs,
  isConfigured,
  togglePlugin,
  modelLoading,
  modelOptions,
  allFlatTabs,
  migratePath,
  newPassword,
  testMirrors,
  passwordMsg,
  avatarError,
  copyAllLogs,
  migrateFile,
  migrateMode,
  selectValue,
  notifyStats,
  oldPassword,
  clearAvatar,
  logLoading,
  pluginForm,
  savedRegex,
  notifyLogs,
  notifyRead,
  backupList,
  pluginList,
  fetchLogs,
  logFilter,
  regexRead,
  activeTab,
  logLevels,
  inputType,
  migrating,
  allFields,
  tabGroups,
  settings,
  logTimer,
  copyText,
  loading,
  saveAll,
  getVal,
  setVal,
  error,
  saved,
  logs
})
</script>



<template>
  <div class="space-y-5 pb-16">
    <!-- 顶部 Preferences 操作栏 -->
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

      <button
        type="button"
        @click="saveAll"
        class="v2-btn v2-btn-primary shrink-0"
        :disabled="loading || !settingsReady || savingSettings || customRegexLoading"
      >
        <Check :size="15" />
        <span>{{ $t('settings.saveAll') }}</span>
        <kbd class="hidden md:inline-block font-mono text-[10px] px-1.5 py-0.5 rounded bg-black/20">{{ $t('settings.ctrlS') }}</kbd>
      </button>
    </section>

    <div v-if="saved" class="v2-panel border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
      <span>{{ $t('settings.updateSuccess') }} — {{ $t('settings.updateSuccessDesc') }}</span>
      <button type="button" @click="saved = false"><X :size="14" /></button>
    </div>

    <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
      <span>{{ error }}</span>
      <button type="button" @click="error = ''"><X :size="14" /></button>
    </div>

    <div v-if="loading" class="flex justify-center py-24">
      <span class="loading loading-spinner loading-lg text-[var(--v2-accent)]"></span>
    </div>

    <!-- Linear 风格双栏 Preferences -->
    <div v-else class="flex flex-col lg:flex-row gap-6 items-start">
      <!-- 移动端横向标签条（带左右渐变遮罩提示可横滑） -->
      <div class="lg:hidden w-full relative sticky top-14 z-20">
        <div class="pointer-events-none absolute inset-y-0 left-0 w-5 rounded-l-xl bg-gradient-to-r from-[var(--v2-surface)] to-transparent z-10"></div>
        <div class="pointer-events-none absolute inset-y-0 right-0 w-5 rounded-r-xl bg-gradient-to-l from-[var(--v2-surface)] to-transparent z-10"></div>
        <div class="w-full overflow-x-auto no-scrollbar flex items-center gap-1.5 v2-panel p-1.5 px-3">
          <button
            v-for="tab in allFlatTabs"
            :key="tab.key"
            type="button"
            @click="activeTab = tab.key"
            class="px-3 py-1.5 rounded-lg text-xs font-semibold whitespace-nowrap flex items-center gap-1.5 shrink-0 transition-colors cursor-pointer"
            :class="activeTab === tab.key ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)]'"
          >
            <component :is="tab.icon" :size="13" />
            <span>{{ tab.label }}</span>
          </button>
        </div>
      </div>

      <!-- 桌面端左侧粘性分类栏 -->
      <aside class="hidden lg:block w-60 shrink-0 lg:sticky lg:top-20 v2-panel p-3 space-y-4">
        <div v-for="group in tabGroups" :key="group.name" class="space-y-1">
          <div class="px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)]">
            {{ group.name }}
          </div>
          <button
            v-for="tab in group.tabs"
            :key="tab.key"
            type="button"
            @click="activeTab = tab.key"
            class="w-full flex items-center justify-between px-2.5 py-2 rounded-lg text-[13px] transition-colors cursor-pointer"
            :class="activeTab === tab.key
              ? 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] font-semibold'
              : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)] font-medium'"
          >
            <div class="flex items-center gap-2 min-w-0">
              <component :is="tab.icon" :size="15" class="shrink-0" />
              <span class="truncate">{{ tab.label }}</span>
            </div>
            <span v-if="activeTab === tab.key" class="w-1.5 h-1.5 rounded-full bg-[var(--v2-accent)] shrink-0"></span>
          </button>
        </div>
      </aside>

      <!-- 右侧内容区 -->
      <div class="flex-1 min-w-0 w-full space-y-5">
        <!-- 外观与多套主题工坊 -->
        <ThemeAppearancePanel v-if="activeTab === 'appearance'" />

        <!-- 统一事件推送与多渠道热切换配置面板 -->
        <NotificationCenterPanel v-if="activeTab === 'notifications'" />

        <!-- 远程中转下载热配置面板 -->
        <RemoteRelayPanel v-if="activeTab === 'relay'" />

        <SettingsMirrorsTab :ctx="settingsCtx" />
        <!-- Bangumi 同步与清旧种（热切换卡片） -->
        <MediaSyncCleanupPanel v-if="activeTab === 'bangumi'" :bgm-refresh-tick="bgmGuardRefreshTick" />

        <!-- AI 预算警示横幅 -->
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

        <!-- 通用配置分组渲染（paths, downloader, sources, mikan, bangumi, ai, notify, scheduler, backup） -->
        <template v-if="currentTabSections.length > 0">
          <div v-for="section in currentTabSections" :key="section.title" class="v2-panel p-5 sm:p-6 space-y-5">
            <div class="border-b border-[var(--v2-border)] pb-3">
              <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ section.title }}</h3>
              <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ section.desc }}</p>
            </div>

            <div class="grid gap-4">
              <div v-for="field in section.fields" :key="field.key" class="space-y-1.5">
                <!-- 布尔 Switch 行 -->
                <div v-if="field.type === 'switch'" class="v2-panel-muted p-3.5 flex items-center justify-between gap-4">
                  <div class="min-w-0">
                    <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ field.label }}</div>
                    <p v-if="field.hint" class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ field.hint }}</p>
                    <p class="text-[10px] font-mono text-[var(--v2-ink-subtle)] mt-0.5">
                      {{ field.key }} = {{ isSwitchEnabled(field.key) ? 'true' : 'false' }}
                    </p>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    class="v2-switch"
                    :aria-checked="isSwitchEnabled(field.key)"
                    :aria-label="field.label"
                    @click="toggleSwitch(field.key)"
                  >
                    <span class="v2-switch-thumb"></span>
                  </button>
                </div>

                <!-- 常规控件 -->
                <template v-else>
                  <div class="flex items-center justify-between gap-2">
                    <label class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1.5">
                      <span>{{ field.label }}</span>
                      <span v-if="isConfigured(field.key)" class="w-1.5 h-1.5 rounded-full bg-emerald-400"></span>
                    </label>
                    <button
                      v-if="field.testChannel"
                      type="button"
                      class="text-xs font-semibold text-[var(--v2-accent)] hover:underline cursor-pointer bg-transparent border-0 p-0"
                      @click="sendTestNotify(field.testChannel)"
                    >
                      {{ $t('settings.notify.sendTest') }}
                    </button>
                    <button
                      v-if="field.testDownloader"
                      type="button"
                      class="text-xs font-semibold text-[var(--v2-accent)] hover:underline flex items-center gap-1 cursor-pointer bg-transparent border-0 p-0"
                      :disabled="testingDownloaderKey === field.testDownloader"
                      @click="testDownloader(field.testDownloader)"
                    >
                      <Play :size="11" />
                      <span>{{ testingDownloaderKey === field.testDownloader ? $t('settings.testing') : $t('settings.testNow') }}</span>
                    </button>
                  </div>

                  <select
                    v-if="field.type === 'select'"
                    :value="selectValue(field)"
                    @change="(e: Event) => setVal(field.key, (e.target as HTMLSelectElement).value)"
                    class="v2-input cursor-pointer"
                  >
                    <option v-for="opt in field.selectOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                  </select>

                  <!-- AI 模型专用输入 + 拉取组合 -->
                  <div v-else-if="field.key === 'AI_MODEL'" class="space-y-2">
                    <div class="flex gap-2">
                      <input
                        type="text"
                        :value="getVal(field.key)"
                        @input="(e: Event) => setVal(field.key, (e.target as HTMLInputElement).value)"
                        :placeholder="field.placeholder"
                        class="v2-input font-mono text-xs flex-1"
                      />
                      <button
                        type="button"
                        @click="fetchAIModels"
                        :disabled="modelLoading || !getVal('AI_ENDPOINT')"
                        class="v2-btn shrink-0"
                        :title="$t('settings.ai.fetchTooltip')"
                      >
                        <RefreshCw :size="13" :class="{ 'animate-spin': modelLoading }" />
                        <span>{{ modelLoading ? $t('settings.ai.loadingModels') : $t('settings.ai.fetchModels') }}</span>
                      </button>
                    </div>
                    <select
                      v-if="modelOptions.length"
                      :value="getVal('AI_MODEL')"
                      @change="(e: Event) => setVal('AI_MODEL', (e.target as HTMLSelectElement).value)"
                      class="v2-input font-mono text-xs cursor-pointer"
                    >
                      <option v-for="opt in modelOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                    </select>
                  </div>

                  <div v-else class="relative">
                    <input
                      :type="inputType(field)"
                      :value="getVal(field.key)"
                      @input="(e: Event) => setVal(field.key, (e.target as HTMLInputElement).value)"
                      :placeholder="field.placeholder"
                      autocomplete="off"
                      class="v2-input font-mono text-xs pr-9"
                    />
                    <button
                      v-if="field.type === 'password'"
                      type="button"
                      @click="togglePassword(field.key)"
                      class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
                    >
                      <EyeOff v-if="showPasswords.has(field.key)" :size="14" />
                      <Eye v-else :size="14" />
                    </button>
                  </div>
                </template>
              </div>
            </div>
          </div>
        </template>

        <SettingsAiTab :ctx="settingsCtx" />
        <!-- 自动洗版热切换配置 -->
        <AutoWashPanel v-if="activeTab === 'wash'" />

        <SettingsCustomRegexTab :ctx="settingsCtx" />
        <SettingsNotifyTab :ctx="settingsCtx" />
        <SettingsPluginsTab :ctx="settingsCtx" />
        <SettingsBackupTab :ctx="settingsCtx" />
        <!-- 实时运行日志控制台 -->
        <CacheStatsCard v-if="activeTab === 'logs'" />
        <SettingsLogsTab :ctx="settingsCtx" />
        <SettingsAccountTab :ctx="settingsCtx" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.no-scrollbar {
  -ms-overflow-style: none;
  scrollbar-width: none;
}
.no-scrollbar::-webkit-scrollbar {
  display: none;
}
</style>
