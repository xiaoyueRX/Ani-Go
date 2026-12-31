import { ref, computed, watch, reactive, type Ref } from 'vue'
import { buildSettingsTabGroups } from '../views/settingsTabs'

export interface UseSettingsPageStateOptions {
  t: (key: string) => string
  settings: Ref<Record<string, string>>
  activeTab: Ref<string>
  core: Record<string, any>
  integrations: Record<string, any>
}

export function useSettingsPageState(opts: UseSettingsPageStateOptions) {
  const { t, settings, activeTab, core, integrations } = opts
  const { logs, currentLogLevel, logFilter, isPluginActive, fetchLogs, fetchBackupList, fetchNotifyLogs, fetchNotifyStats } = integrations
  const { fetchCustomRegex, saveAll } = core

  const filteredLogs = computed(() => {
    let list = Array.isArray(logs.value) ? logs.value : []
    if (currentLogLevel.value === 'error') {
      list = list.filter((l: unknown) => typeof l === 'string' && (l.includes('❌') || l.includes('ERROR') || l.includes('error') || l.includes('failed')))
    } else if (currentLogLevel.value === 'warn') {
      list = list.filter((l: unknown) => typeof l === 'string' && (l.includes('⚠️') || l.includes('WARN') || l.includes('warn')))
    } else if (currentLogLevel.value === 'info') {
      list = list.filter((l: unknown) => typeof l === 'string' && (l.includes('✅') || l.includes('ℹ️') || l.includes('SUCCESS') || l.includes('success')))
    } else if (currentLogLevel.value === 'plugin') {
      list = list.filter((l: unknown) => typeof l === 'string' && (l.includes('🔗') || l.includes('🚀') || l.includes('插件') || l.includes('plugin')))
    }
    if (!logFilter.value.trim()) return list
    const q = logFilter.value.toLowerCase()
    return list.filter((l: unknown) => typeof l === 'string' && l.toLowerCase().includes(q))
  })

  const tabGroups = computed(() => buildSettingsTabGroups(t, isPluginActive))
  const allFlatTabs = computed(() => tabGroups.value.flatMap(g => g.tabs))
  const tabSwitching = ref(false)
  let tabSwitchTimer: ReturnType<typeof setTimeout> | null = null

  function clearTabSwitchTimer() {
    if (tabSwitchTimer !== null) {
      clearTimeout(tabSwitchTimer)
      tabSwitchTimer = null
    }
  }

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
    else if (tab === 'mikan' || tab === 'bangumi') {
      core.syncSelectedMirror?.(tab)
    } else if (tab === 'notify') {
      fetchNotifyLogs()
      fetchNotifyStats()
    }
  }

  watch(activeTab, (newTab) => {
    tabSwitching.value = true
    clearTabSwitchTimer()
    tabSwitchTimer = setTimeout(() => {
      tabSwitching.value = false
      tabSwitchTimer = null
    }, 120)
    loadTabResources(newTab)
  })

  const settingsCtx = reactive({
    ...core,
    ...integrations,
    settings,
    activeTab,
    filteredLogs,
    tabGroups,
    allFlatTabs,
    handleGlobalKeydown,
    loadTabResources,
  })

  return {
    filteredLogs,
    tabGroups,
    allFlatTabs,
    tabSwitching,
    clearTabSwitchTimer,
    handleGlobalKeydown,
    loadTabResources,
    settingsCtx,
  }
}
