import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')

test('Phase 88A: downloadBackup surfaces JSON and plain-text blob errors and tracks downloadingBackup', () => {
  const src = read('src/composables/useSettingsIntegrations.ts')
  assert.ok(src.includes('const downloadingBackup = ref<string | null>(null)'), 'should define downloadingBackup ref')
  assert.ok(src.includes('downloadingBackup.value = name'), 'should set downloadingBackup while downloading')
  assert.ok(src.includes('downloadingBackup.value = null'), 'should clear downloadingBackup in finally')
  assert.ok(src.includes('JSON.parse(trimmed)'), 'should parse JSON blob error payload')
  assert.ok(src.includes("!trimmed.startsWith('<')"), 'should fall back to non-HTML plain-text blob error')
  assert.ok(src.includes('    downloadingBackup,\n'), 'should export downloadingBackup from composable')

  const tab = read('src/components/settings/SettingsBackupTab.vue')
  assert.ok(tab.includes(':disabled="ctx.downloadingBackup === b.name"'), 'download button should disable while downloading')
  assert.ok(tab.includes("ctx.downloadingBackup === b.name ? $t('settings.backup.downloading') : $t('settings.backup.download')"), 'download button should toggle downloading label')
  assert.ok(tab.includes('Loader2'), 'download button should show spinner icon while downloading')
})

test('Phase 88A: useSettingsCore handles BGMTV_USER_TOKEN clear/save status feedback and refreshes guard', () => {
  const src = read('src/composables/useSettingsCore.ts')
  assert.ok(src.includes("const { data } = await request.put('/settings', { settings: changed })"), 'should inspect PUT /settings response body')
  assert.ok(src.includes("changed.BGMTV_USER_TOKEN.trim() === ''"), 'should detect explicit Bangumi token clear')
  assert.ok(src.includes("t('settings.p10.bgmTokenCleared')"), 'should show bgmTokenCleared toast')
  assert.ok(src.includes("t('settings.p10.bgmTokenSaved')"), 'should show bgmTokenSaved toast')
  assert.ok(src.includes('bgmGuardRefreshTick.value++'), 'should trigger immediate Bangumi token guard refresh')
})

test('Phase 88A: zh/en locales stay symmetrical for backup downloading and Bangumi token status keys', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  for (const key of ['bgmTokenCleared:', 'bgmTokenSaved:', 'downloading:']) {
    assert.ok(zh.includes(key), `zh.ts missing ${key}`)
    assert.ok(en.includes(key), `en.ts missing ${key}`)
  }
})
