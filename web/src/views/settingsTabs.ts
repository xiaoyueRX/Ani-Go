import type { Component } from 'vue'
import {
  Antenna,
  Bell,
  BellRing,
  CloudDownload,
  Cpu,
  Database,
  Download,
  FileText,
  Folder,
  Globe,
  Lock,
  Palette,
  SlidersHorizontal,
  Sparkles,
  Timer,
} from 'lucide-vue-next'

export interface SettingsTabItem {
  key: string
  label: string
  icon: Component
  pluginRequired?: string
}

export interface SettingsTabGroup {
  name: string
  tabs: SettingsTabItem[]
}

export type TranslateFn = (key: string) => string
export type PluginActiveFn = (id: string) => boolean

/**
 * 构建设置页左侧/移动端分组标签列表，并按插件启用状态过滤可选标签。
 */
export function buildSettingsTabGroups(
  t: TranslateFn,
  isPluginActive: PluginActiveFn,
): SettingsTabGroup[] {
  const rawGroups: SettingsTabGroup[] = [
    {
      name: t('settings.groups.core'),
      tabs: [
        { key: 'appearance', label: t('settings.p10.tabAppearance'), icon: Palette },
        { key: 'paths', label: t('settings.tabs.paths'), icon: Folder },
        { key: 'downloader', label: t('settings.tabs.downloader'), icon: Download },
        { key: 'relay', label: t('settings.tabs.relay'), icon: CloudDownload },
      ],
    },
    {
      name: t('settings.groups.sources'),
      tabs: [
        { key: 'sources', label: t('settings.tabs.sources'), icon: Globe },
        { key: 'mikan', label: t('settings.tabs.mikan'), icon: Antenna },
        { key: 'bangumi', label: t('settings.tabs.bangumi'), icon: Antenna },
      ],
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
      ],
    },
    {
      name: t('settings.groups.system'),
      tabs: [
        { key: 'scheduler', label: t('settings.tabs.scheduler'), icon: Timer },
        { key: 'backup', label: t('settings.tabs.backup'), icon: Database },
        { key: 'logs', label: t('settings.tabs.logs'), icon: FileText },
        { key: 'account', label: t('settings.tabs.account'), icon: Lock },
      ],
    },
  ]

  return rawGroups.map((group) => ({
    ...group,
    tabs: group.tabs.filter((tab) => !tab.pluginRequired || isPluginActive(tab.pluginRequired)),
  }))
}
