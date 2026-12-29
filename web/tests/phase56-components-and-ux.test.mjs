import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'

const webRoot = path.resolve(import.meta.dirname, '..')
const srcRoot = path.join(webRoot, 'src')

function read(rel) {
  return fs.readFileSync(path.join(webRoot, rel), 'utf8')
}

function lineCount(rel) {
  return read(rel).trimEnd().split(/\r?\n/).length
}

function walkFiles(dir, out = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) walkFiles(full, out)
    else out.push(full)
  }
  return out
}

test('Phase 56: split components stay <= 160 lines and preserve anchors', () => {
  const targets = [
    'src/components/search/SearchSourceBar.vue',
    'src/components/search/SearchSourceToggles.vue',
    'src/components/schedule/ScheduleSubgroupModals.vue',
    'src/components/schedule/ScheduleSubgroupPickerDialog.vue',
    'src/components/schedule/ScheduleBatchResultDialog.vue',
    'src/components/schedule/ScheduleSubgroupPromptDialog.vue',
    'src/components/settings/SettingsCustomRegexTab.vue',
    'src/components/settings/SettingsRegexTestSandbox.vue',
  ]
  for (const rel of targets) {
    assert.ok(lineCount(rel) <= 160, `${rel} should be <= 160 lines, got ${lineCount(rel)}`)
  }

  const subgroupModals = read('src/components/schedule/ScheduleSubgroupModals.vue')
  assert.match(subgroupModals, /default-subgroup-picker-modal/)
  assert.match(subgroupModals, /single-subgroup-picker-modal/)
  assert.match(read('src/components/schedule/ScheduleBatchResultDialog.vue'), /data-testid="schedule-batch-result-modal"/)
  assert.match(read('src/components/schedule/ScheduleSubgroupPromptDialog.vue'), /data-testid="schedule-subgroup-prompt-modal"/)

  const regexSandbox = read('src/components/settings/SettingsRegexTestSandbox.vue')
  for (const id of ['regex-test-sandbox', 'regex-test-input', 'regex-test-btn', 'regex-test-result']) {
    assert.match(regexSandbox, new RegExp(`data-testid="${id}"`))
  }
})

test('Phase 56: zero input-bordered / select-bordered / btn-outline residue in web/src', () => {
  const offenders = []
  for (const file of walkFiles(srcRoot)) {
    if (!/\.(vue|css|ts|js)$/.test(file)) continue
    const text = fs.readFileSync(file, 'utf8')
    if (/\b(input-bordered|select-bordered|btn-outline)\b/.test(text)) {
      offenders.push(path.relative(webRoot, file))
    }
  }
  assert.deepEqual(offenders, [], `Found DaisyUI residue in: ${offenders.join(', ')}`)
})

test('Phase 56: ScheduleDetailModal a11y labels and narrow tablet width', () => {
  const src = read('src/components/schedule/ScheduleDetailModal.vue') + '\n' + read('src/components/schedule/ScheduleDetailFooter.vue') + '\n' + read('src/components/schedule/ScheduleDetailPoster.vue')
  assert.match(src, /:aria-label="\$t\('schedule\.modal\.customRules'\)"/)
  assert.match(src, /:aria-label="\$t\('schedule\.modal\.searchAndSub'\)"/)
  assert.match(src, /md:w-\[220px\] lg:w-\[290px\]/)
})

test('Phase 56: BGM 401 cooldown guidance and 115 retry_exhausted rendering', () => {
  const banners = read('src/components/v2/LayoutAlertBanners.vue')
  assert.match(banners, /cooldownRemainingSec/)
  assert.match(banners, /authCooldownStep/)
  assert.match(banners, /settings\.syncCleanup\.bgmAuthCooldownActive/)

  const header = read('src/components/MediaSyncBgmHeader.vue')
  assert.match(header, /settings\.syncCleanup\.bgmAuthCooldownActive/)
  assert.match(header, /data-testid="bgm-header-cooldown-hint"/)

  const shell = read('src/composables/useLayoutShell.ts')
  assert.match(shell, /st === 'valid' \|\| st === 'unconfigured'/)
  assert.match(shell, /opts\.dismissBgmTokenAlert\.value = false/)

  const autoExport = read('src/components/cloud115/Cloud115StrmAutoExportSection.vue')
  assert.match(autoExport, /retry_exhausted/)
  assert.match(autoExport, /settings\.cloud115\.strmAutoRetryExhausted/)
  assert.match(autoExport, /data-testid="strm-auto-retry-exhausted"/)
  assert.doesNotMatch(autoExport, /last_error.*break-all/)
  assert.match(autoExport, /last_error.*break-words/)

  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  for (const key of ['bgmAuthCooldownActive', 'strmAutoRetryExhausted']) {
    assert.match(zh, new RegExp(`${key}:`))
    assert.match(en, new RegExp(`${key}:`))
  }
})
