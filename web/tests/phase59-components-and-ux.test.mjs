import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const __dirname = dirname(fileURLToPath(import.meta.url))
const webRoot = join(__dirname, '..')
const read = (rel) => readFileSync(join(webRoot, rel), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length

test('Phase 59A: 5 大组件均拆分至 <160L 且保留核心子组件挂载', () => {
  const targets = [
    ['src/views/Schedule.vue', 'src/components/schedule/ScheduleWeekGrid.vue', '<ScheduleWeekGrid'],
    ['src/views/Search.vue', 'src/components/search/SearchEmptyErrorState.vue', '<SearchEmptyErrorState'],
    ['src/components/NotificationCenterPanel.vue', 'src/components/notification/NotificationCenterItem.vue', '<NotificationCenterItem'],
    ['src/components/PluginPanel.vue', 'src/components/PluginPanelCredentialCard.vue', '<PluginPanelCredentialCard'],
    ['src/components/AlertCenterDrawer.vue', 'src/components/notification/AlertCenterFilterBar.vue', '<AlertCenterFilterBar'],
  ]

  for (const [parentRel, childRel, tag] of targets) {
    assert.ok(existsSync(join(webRoot, childRel)), `缺少拆分后的子组件: ${childRel}`)
    const lines = lineCount(parentRel)
    assert.ok(lines < 160, `${parentRel} 应 <160L，当前 ${lines}L`)
    assert.ok(read(parentRel).includes(tag), `${parentRel} 应挂载 ${tag}`)
  }
})

test('Phase 59A: Top 5 DaisyUI 旧类业务组件彻底清零（含 PluginPanel）', () => {
  const legacyPattern = /(?<![:\w-])(btn-sm|btn-ghost|btn-primary|modal-open|modal-box|modal-backdrop|modal-action|badge-(?:neutral|primary|secondary|accent|ghost|info|success|warning|error|xs|sm|md|lg)|base-content|base-200)\b/
  const cleaned = [
    'src/components/settings/SettingsCustomRegexTab.vue',
    'src/components/subscription/SubscriptionDetailHero.vue',
    'src/components/settings/SettingsNotifyTab.vue',
    'src/components/SearchPluginDialog.vue',
    'src/components/PluginPanelActionList.vue',
    'src/components/PluginPanel.vue',
    'src/components/PluginPanelCredentialCard.vue',
  ]

  for (const rel of cleaned) {
    const src = read(rel)
    const match = src.match(legacyPattern)
    assert.equal(match, null, `${rel} 不应再残留 DaisyUI 旧类: ${match?.[0]}`)
  }
})

test('Phase 59A: 19 处图标按钮/密码显隐/开关按钮均补齐 :aria-label 且中英文 i18n 键对称', () => {
  const iconFiles = [
    'src/views/SubscriptionForm.vue',
    'src/components/QBLastCleanupBanner.vue',
    'src/components/QBOrphanCleanupModal.vue',
    'src/components/QBOrphanSection.vue',
    'src/components/downloads/DownloadAddDialog.vue',
    'src/components/downloads/DownloadDeleteDialog.vue',
    'src/components/downloads/DownloadsStateView.vue',
    'src/components/v2/RuleKeywordTagSection.vue',
    'src/components/subscription/SubscriptionDeleteModal.vue',
    'src/components/subscription/SubscriptionEditModal.vue',
    'src/components/subscription/SubscriptionsHeader.vue',
    'src/components/subscription/SubscriptionsTaskCenter.vue',
    'src/components/search/SearchGroupModal.vue',
    'src/components/search/SearchIdlePanel.vue',
    'src/components/RemoteRelayTransferForm.vue',
    'src/components/settings/SettingsGenericSections.vue',
  ]

  for (const rel of iconFiles) {
    assert.match(read(rel), /:aria-label="/, `${rel} 应包含 :aria-label`)
  }

  const toggleFiles = [
    'src/components/notification/NotificationChannelCard.vue',
    'src/components/settings/SettingsAccountTab.vue',
    'src/components/search/SearchSourceToggles.vue',
  ]

  for (const rel of toggleFiles) {
    const src = read(rel)
    assert.match(src, /:aria-label="/, `${rel} 开关按钮应包含 :aria-label`)
    assert.match(src, /:aria-checked="/, `${rel} 开关按钮应包含 :aria-checked`)
  }

  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  for (const key of ['clear:', 'remove:', 'togglePasswordVisibility:', 'toggleChannel:']) {
    assert.ok(zh.includes(key), `zh.ts 缺少对称键 ${key}`)
    assert.ok(en.includes(key), `en.ts 缺少对称键 ${key}`)
  }
})
