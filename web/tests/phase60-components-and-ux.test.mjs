import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))
const webRoot = join(__dirname, '..')
const read = (rel) => readFileSync(join(webRoot, rel), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length

function collectLeafKeys(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...collectLeafKeys(v, p))
    else out.push(p)
  }
  return out.sort()
}

test('Phase 60A: Top 5 大组件均拆分至 <155L 且完整保留 CacheStatsCard 7 个 data-testid', () => {
  const targets = [
    ['src/components/v2/CacheStatsCard.vue', 'src/components/v2/CacheStatsHeader.vue', '<CacheStatsHeader'],
    ['src/components/RemoteRelayPanel.vue', 'src/components/RemoteRelayHeader.vue', '<RemoteRelayHeader'],
    ['src/components/downloads/DownloadTaskList.vue', 'src/components/downloads/DownloadTaskRow.vue', '<DownloadTaskRow'],
    ['src/components/v2/ThemeAppearancePanel.vue', 'src/components/v2/ThemeRemoveConfirmModal.vue', '<ThemeRemoveConfirmModal'],
    ['src/components/settings/SettingsBackupTab.vue', 'src/components/settings/SettingsMigrateModal.vue', '<SettingsMigrateModal'],
  ]

  for (const [parentRel, childRel, tag] of targets) {
    assert.ok(existsSync(join(webRoot, childRel)), `缺少拆分后的子组件: ${childRel}`)
    const lines = lineCount(parentRel)
    assert.ok(lines < 155, `${parentRel} 应 <155L，当前 ${lines}L`)
    assert.ok(read(parentRel).includes(tag), `${parentRel} 应挂载 ${tag}`)
  }

  const cacheCombined = read('src/components/v2/CacheStatsCard.vue') + '\n' + read('src/components/v2/CacheStatsHeader.vue')
  const requiredTestIds = [
    'data-testid="cache-stats-card"',
    'data-testid="cache-stats-uptime"',
    'data-testid="cache-stats-updated"',
    'data-testid="cache-stats-refresh"',
    'data-testid="cache-stats-error"',
    'data-testid="cache-stats-skeleton"',
    'data-testid="cache-stats-empty"',
  ]
  for (const id of requiredTestIds) {
    assert.ok(cacheCombined.includes(id), `CacheStatsCard 必须保留 ${id}`)
  }

  assert.ok(
    read('src/components/RemoteRelayPanel.vue').includes('data-testid="remote-relay-skeleton"'),
    'RemoteRelayPanel 必须保留 remote-relay-skeleton'
  )
})

test('Phase 60A: 6 个目标业务文件（含拆分产物）彻底清零 DaisyUI 旧类', () => {
  const legacyClassToken = /^(btn(?:-(?:xs|sm|md|lg|ghost|primary|secondary|accent|outline|error|warning|info|success))?|modal(?:-(?:open|box|backdrop|action))?|badge(?:-(?:neutral|primary|secondary|accent|ghost|info|success|warning|error|xs|sm|md|lg))?|checkbox(?:-(?:xs|sm|md|lg|primary|secondary|accent|error))?|toggle(?:-(?:xs|sm|md|lg|primary|secondary|accent))?|loading-spinner|base-content|base-200)$/
  const cleaned = [
    'src/components/subscription/SubscriptionBulkToolbar.vue',
    'src/components/settings/SettingsBackupTab.vue',
    'src/components/settings/SettingsMigrateModal.vue',
    'src/components/notification/NotificationEditorModal.vue',
    'src/components/settings/SettingsPluginsTab.vue',
    'src/components/settings/PluginImportModal.vue',
    'src/components/subscription/SubscriptionsActionBar.vue',
    'src/components/AutoWashWeightsCard.vue',
    'src/components/QBOrphanCleanupModal.vue',
    'src/components/subscription/SubscriptionDeleteDialog.vue',
    'src/components/subscription/SubscriptionsBatchDeleteModal.vue',
    'src/components/subscription/SubscriptionDeleteModal.vue',
    'src/components/schedule/ScheduleSubgroupPromptDialog.vue',
    'src/components/Cloud115StrmConfigCard.vue',
    'src/components/ChangelogModal.vue',
  ]

  for (const rel of cleaned) {
    const src = read(rel)
    for (const m of src.matchAll(/\bclass="([^"]*)"/g)) {
      const bad = m[1].split(/\s+/).filter(Boolean).find((tok) => legacyClassToken.test(tok))
      assert.equal(bad, undefined, `${rel} 不应再残留 DaisyUI 旧类: ${bad}`)
    }
  }
})

test('Phase 60A: 9 处高优先级非按钮 @click 语义化与键盘可访问性守护', () => {
  const nativeButtons = [
    ['src/components/downloads/DownloadAnimeGroupList.vue', /emit\('toggle-group'/],
    ['src/components/subscription/SubscriptionEpisodeTable.vue', /toggleGroup\(groupName, gIdx\)/],
    ['src/components/subscription/SubscriptionsTaskCenter.vue', /emit\('toggle-minimize'\)/],
    ['src/components/settings/SettingsAccountTab.vue', /ctx\.triggerAvatarSelect/],
    ['src/components/search/SearchIdlePanel.vue', /emit\('quick-search', hist\)/],
  ]

  for (const [rel, actionRe] of nativeButtons) {
    const src = read(rel)
    assert.match(src, /<button[\s\S]*?type="button"/, `${rel} 应使用原生 <button type="button">`)
    assert.match(src, actionRe, `${rel} 应保留原有交互事件`)
    const bareDivClicks = src.match(/<div\b[^>]*@click(?:\.\w+)*="[^"]*"/g) || []
    assert.equal(bareDivClicks.length, 0, `${rel} 不应残留裸 <div @click>: ${bareDivClicks.join(', ')}`)
  }

  const keyboardContainers = [
    ['src/components/SubscriptionCard.vue', 1],
    ['src/components/subscription/SubscriptionsListView.vue', 1],
    ['src/components/schedule/ScheduleGridItem.vue', 1],
  ]

  for (const [rel, expectedCount] of keyboardContainers) {
    const src = read(rel)
    assert.equal((src.match(/role="button"/g) || []).length, expectedCount, `${rel} 应包含 ${expectedCount} 处 role="button"`)
    assert.ok((src.match(/@keydown\.enter\.prevent=/g) || []).length >= expectedCount, `${rel} 应包含 ${expectedCount} 处 @keydown.enter.prevent`)
    assert.ok((src.match(/@keydown\.space\.prevent=/g) || []).length >= expectedCount, `${rel} 应包含 ${expectedCount} 处 @keydown.space.prevent`)
    assert.ok((src.match(/:?tabindex="/g) || []).length >= expectedCount, `${rel} 应包含 ${expectedCount} 处 tabindex`)
  }
})

test('Phase 60A: 375px 窄屏防溢出与 zh/en i18n 100% 键对称守护', () => {
  const responsiveFiles = [
    'src/components/v2/CacheStatsHeader.vue',
    'src/components/RemoteRelayHeader.vue',
    'src/components/downloads/DownloadTaskRow.vue',
    'src/components/v2/ThemeRemoveConfirmModal.vue',
    'src/components/settings/SettingsMigrateModal.vue',
  ]
  for (const rel of responsiveFiles) {
    const src = read(rel)
    assert.doesNotMatch(src, /\bw-\[(?:4\d\d|5\d\d|6\d\d|7\d\d|8\d\d)px\]/, `${rel} 不应使用超宽固定像素宽度`)
  }
  assert.ok(read('src/components/RemoteRelayHeader.vue').includes('w-full sm:w-auto'), 'RemoteRelayHeader 按钮组需适配 375px')
  assert.ok(read('src/components/settings/SettingsMigrateModal.vue').includes('max-h-[90dvh] overflow-y-auto'), 'SettingsMigrateModal 需支持窄屏纵向滚动')

  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en), 'zh.ts 与 en.ts 必须 100% 键对称')
})
