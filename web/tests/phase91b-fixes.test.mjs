import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const read = (p) => readFileSync(resolve(process.cwd(), p), 'utf8')

test('Phase 91B P1-2: runMediaSync emits bgm status update on both success and failure', () => {
  const src = read('src/composables/useMediaSyncCleanup.ts')
  const start = src.indexOf('async function runMediaSync()')
  assert.ok(start >= 0, 'runMediaSync not found')
  const end = src.indexOf('async function saveCleanupConfig()', start)
  assert.ok(end > start, 'runMediaSync end boundary not found')
  const body = src.slice(start, end)

  // Success branch updates bgmStatus and emits event
  assert.match(body, /if \(data\?\.bgm_token_status\)[\s\S]*bgmStatus\.value = \{ \.\.\.bgmStatus\.value, status: data\.bgm_token_status \}[\s\S]*emitBgmStatusUpdated\(data\.bgm_token_status, bgmStatus\.value\)/)

  // Catch branch handles report.bgm_token_status (or direct bgm_token_status) and emits event
  assert.match(body, /err\?\.response\?\.data\?\.report\?\.bgm_token_status \|\| err\?\.response\?\.data\?\.bgm_token_status/)
  assert.match(body, /bgmStatus\.value = \{ \.\.\.bgmStatus\.value, status: errBgmStatus \}[\s\S]*emitBgmStatusUpdated\(errBgmStatus, bgmStatus\.value\)/)
})

test('Phase 91B P2-6: fetchBackupList clears error on start/success and shows error toast on failure', () => {
  const src = read('src/composables/useSettingsIntegrations.ts')
  const start = src.indexOf('async function fetchBackupList()')
  assert.ok(start >= 0, 'fetchBackupList not found')
  const end = src.indexOf('async function createBackup()', start)
  assert.ok(end > start, 'fetchBackupList end boundary not found')
  const body = src.slice(start, end)

  assert.match(body, /backupLoading\.value = true\s+error\.value = ''/)
  assert.match(body, /backupList\.value = data \|\| \[\]\s+error\.value = ''/)
  assert.match(body, /const msg = e\.response\?\.data\?\.error \|\| t\('settings\.p10\.fetchBackupsFailed'\)/)
  assert.match(body, /error\.value = msg\s+window\.showToast\?\.\(msg, 'error'\)/)
})
