import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')

test('SettingsPage splits 8 independent tab components under src/components/settings/', () => {
  const expected = [
    'SettingsMirrorsTab.vue',
    'SettingsAiTab.vue',
    'SettingsCustomRegexTab.vue',
    'SettingsNotifyTab.vue',
    'SettingsPluginsTab.vue',
    'SettingsBackupTab.vue',
    'SettingsLogsTab.vue',
    'SettingsAccountTab.vue',
  ]
  const settingsPage = read('src/views/SettingsPage.vue')
  for (const name of expected) {
    assert.ok(
      fs.existsSync(path.join(webRoot, 'src/components/settings', name)),
      `missing split component: ${name}`
    )
    assert.ok(settingsPage.includes(name), `SettingsPage.vue should import ${name}`)
  }
})

test('Mobile 375px UX: tab strip fade masks, modal scroll limit, and MCP one-click copy button', () => {
  const settingsPage = read('src/views/SettingsPage.vue') + '\n' + read('src/components/settings/SettingsTabNav.vue')
  assert.match(settingsPage, /bg-gradient-to-r/, 'missing left gradient fade mask on mobile tab strip')
  assert.match(settingsPage, /bg-gradient-to-l/, 'missing right gradient fade mask on mobile tab strip')

  const aiTab = read('src/components/settings/SettingsAiTab.vue')
  assert.match(aiTab, /copyRawMcpJson/, 'SettingsAiTab missing copyRawMcpJson handler')
  assert.match(aiTab, /rawMcpCopied/, 'SettingsAiTab missing copied feedback state')
  assert.match(aiTab, /settings\.p4\.copyRawMcp/, 'SettingsAiTab missing i18n copy label')

  const backupTab = read('src/components/settings/SettingsBackupTab.vue') + '\n' + read('src/components/settings/SettingsMigrateModal.vue')
  assert.match(backupTab, /max-h-\[90d?vh\]\s+overflow-y-auto/, 'migration modal missing max-h scroll cap')
  assert.match(backupTab, /grid-cols-1\s+sm:grid-cols-3/, 'migration result stats grid not mobile-responsive')

  const pluginsTab = read('src/components/settings/SettingsPluginsTab.vue') + '\n' + read('src/components/settings/PluginImportModal.vue')
  assert.match(pluginsTab, /max-h-\[90d?vh\]\s+overflow-y-auto/, 'plugin modal missing max-h scroll cap')
})

test('i18n symmetry guard for zh.ts and en.ts settings.p4 keys', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  const extractP4Keys = (src) => {
    const start = src.indexOf('    p4: {')
    assert.ok(start !== -1, 'p4 block missing under settings')
    const end = src.indexOf('    },', start)
    const block = src.slice(start, end)
    return [...block.matchAll(/^\s+([a-zA-Z0-9_]+):/gm)].map((m) => m[1]).sort()
  }
  const zhKeys = extractP4Keys(zh)
  const enKeys = extractP4Keys(en)
  assert.ok(zhKeys.length >= 25, `expected >=25 p4 keys, got ${zhKeys.length}`)
  assert.deepEqual(zhKeys, enKeys, 'zh.ts and en.ts settings.p4 keys must be identical')
})
