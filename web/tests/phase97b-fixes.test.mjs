import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

const read = (rel) => readFileSync(new URL(`../${rel}`, import.meta.url), 'utf8')

test('Phase 97B P1-3: backup tab shows credential warning hint with zh/en i18n parity', () => {
  const tab = read('src/components/settings/SettingsBackupTab.vue')
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')

  assert.match(tab, /data-testid="backup-sensitive-hint"/)
  assert.match(tab, /settings\.backup\.sensitiveHint/)
  assert.match(zh, /sensitiveHint:\s*'.+凭据/)
  assert.match(en, /sensitiveHint:\s*'.+credentials/i)
})

test('Phase 97B P2-3: disabling extended-notifiers does not force-redirect notify tab to plugins', () => {
  const core = read('src/composables/useSettingsCore.ts')
  const notifyTab = read('src/components/settings/SettingsNotifyTab.vue')

  assert.doesNotMatch(core, /watch\(\(\)\s*=>\s*isPluginActive\('extended-notifiers'\)/)
  assert.match(notifyTab, /!ctx\.isPluginActive\('extended-notifiers'\)/)
  assert.match(notifyTab, /ctx\.enableNotifyPlugin/)
  assert.match(notifyTab, /settings\.p10\.enablePluginNow/)
})
