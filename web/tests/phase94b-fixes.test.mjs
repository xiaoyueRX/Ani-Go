import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const read = (p) => readFileSync(resolve(process.cwd(), p), 'utf8')

test('Phase 94B P2-2: all 5 missing i18n keys exist symmetrically in zh.ts and en.ts', () => {
  for (const localeFile of ['src/locales/zh.ts', 'src/locales/en.ts']) {
    const src = read(localeFile)
    const syncStart = src.indexOf('syncCleanup: {')
    assert.ok(syncStart >= 0, `${localeFile}: syncCleanup block missing`)
    const syncSlice = src.slice(syncStart, syncStart + 500)
    assert.match(syncSlice, /toggleTokenVisibility:\s*['"][^'"]+['"]/, `${localeFile}: syncCleanup.toggleTokenVisibility missing`)

    const subsStart = src.indexOf('subs: {')
    assert.ok(subsStart >= 0, `${localeFile}: subs block missing`)
    const subsSlice = src.slice(subsStart, subsStart + 900)
    assert.match(subsSlice, /supplementTriggered:\s*['"][^'"]+['"]/, `${localeFile}: subs.supplementTriggered missing`)
    assert.match(subsSlice, /supplementAllTriggered:\s*['"][^'"]+['"]/, `${localeFile}: subs.supplementAllTriggered missing`)
    assert.match(subsSlice, /mergeCollectionsDesc:\s*['"][^'"]+['"]/, `${localeFile}: subs.mergeCollectionsDesc missing`)

    const dlStart = src.indexOf('downloads: {')
    assert.ok(dlStart >= 0, `${localeFile}: downloads block missing`)
    const dlSlice = src.slice(dlStart, dlStart + 500)
    assert.match(dlSlice, /empty:\s*\{[\s\S]*?all:\s*['"][^'"]+['"]/, `${localeFile}: downloads.empty.all missing`)
  }
})

test('Phase 94B P2-2: copyText uses settings.p10.copiedClipboard without always-truthy settings.copied', () => {
  const src = read('src/composables/useSettingsIntegrations.ts')
  assert.doesNotMatch(src, /t\(['"]settings\.copied['"]\)/)
  assert.match(src, /window\.showToast\?\.\(t\('settings\.p10\.copiedClipboard'\), 'success'\)/)
})

test('Phase 94B P2-2: SettingsHeaderBanners imports CheckCircle2 and AlertCircle', () => {
  const src = read('src/components/settings/SettingsHeaderBanners.vue')
  assert.match(src, /import\s*\{[^}]*\bCheckCircle2\b[^}]*\bAlertCircle\b[^}]*\}\s*from\s*'lucide-vue-next'/)
})

test('Phase 94B P1-4 & P2-2: 4 notify secrets use type password, configuredSensitiveKeys tracked, changePassword uses useAuth().setToken(null)', () => {
  const src = read('src/composables/useSettingsCore.ts')
  for (const key of ['DINGTALK_WEBHOOK', 'WECOM_WEBHOOK', 'FEISHU_WEBHOOK', 'BARK_DEVICE_KEY']) {
    const re = new RegExp(`key:\\s*'${key}'[^\\n]*type:\\s*'password'`)
    assert.match(src, re, `${key} must declare type: 'password'`)
  }
  assert.match(src, /configuredSensitiveKeys\.value\.has\(key\)/)

  const cpStart = src.indexOf('async function changePassword()')
  assert.ok(cpStart >= 0, 'changePassword not found')
  const cpSlice = src.slice(cpStart, cpStart + 900)
  assert.match(cpSlice, /useAuth\(\)\.setToken\(null\)/)
  assert.doesNotMatch(cpSlice, /localStorage\.removeItem\('token'\)/)
})

test('Phase 94B P1-2: restoreBackup refreshes settings and custom regex', () => {
  const integrations = read('src/composables/useSettingsIntegrations.ts')
  const start = integrations.indexOf('async function restoreBackup(')
  assert.ok(start >= 0, 'restoreBackup not found')
  const body = integrations.slice(start, start + 700)
  assert.match(body, /fetchSettings\?\.\(true\)/)
  assert.match(body, /fetchCustomRegex\?\.\(\)/)

  const page = read('src/views/SettingsPage.vue')
  assert.match(page, /fetchSettings:\s*core\.fetchSettings/)
  assert.match(page, /fetchCustomRegex:\s*core\.fetchCustomRegex/)
})
