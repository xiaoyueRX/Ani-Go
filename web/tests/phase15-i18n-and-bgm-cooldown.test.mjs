import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = rel => readFileSync(new URL(rel, import.meta.url), 'utf8')

function findHardcodedChineseLines(source) {
  const hits = []
  const lines = source.split('\n')
  for (let i = 0; i < lines.length; i++) {
    const trimmed = lines[i].trim()
    if (
      trimmed.startsWith('//') ||
      trimmed.startsWith('/*') ||
      trimmed.startsWith('*') ||
      trimmed.startsWith('<!--')
    ) {
      continue
    }
    if (/[\u4e00-\u9fff]/.test(lines[i])) {
      hits.push(`L${i + 1}: ${trimmed}`)
    }
  }
  return hits
}

test('Phase 15: 4 target frontend files contain zero non-comment hardcoded Chinese', () => {
  const files = [
    '../src/components/search/SearchIdlePanel.vue',
    '../src/utils/subscriptionRules.ts',
    '../src/components/OnboardingModal.vue',
    '../src/views/Search.vue',
  ]
  for (const file of files) {
    const hits = findHardcodedChineseLines(read(file))
    assert.deepEqual(hits, [], `Unexpected hardcoded Chinese in ${file}:\n${hits.join('\n')}`)
  }
})

test('Phase 15: zh/en locales stay symmetric for new search and wizard keys', () => {
  const zh = read('../src/locales/zh.ts')
  const en = read('../src/locales/en.ts')
  const requiredKeys = [
    'frieren:',
    'oshiNoKo:',
    'dungeonMeshi:',
    'bocchi:',
    'demonSlayer:',
    'spyFamily:',
    'mushoku:',
    'res1080p:',
    'res4k:',
    'bilingual:',
    'networkErrors:',
    'rulePresets:',
    'includeChsJp:',
    'includeChsCht:',
    'excludeChtJp:',
    'excludeBatch:',
    'excludeEmbedded:',
    'subgroupSakurato:',
    'subgroupNekomoe:',
    'subgroupKitauji:',
    'subgroupSoreyuke:',
    'subgroupAirota:',
    'loadingState:',
    'loadFailed:',
    'emptyState:',
    'retryBtn:',
    'tvDirName:',
    'movieDirName:',
  ]
  for (const k of requiredKeys) {
    assert.ok(zh.includes(k), `zh.ts missing key ${k}`)
    assert.ok(en.includes(k), `en.ts missing key ${k}`)
  }
})

test('Phase 15: OnboardingModal provides loading, retry, and empty feedback', () => {
  const om = read('../src/components/OnboardingModal.vue')
  assert.ok(om.includes('data-testid="wizard-loading"'))
  assert.ok(om.includes('data-testid="wizard-init-error"'))
  assert.ok(om.includes('data-testid="wizard-retry-btn"'))
  assert.ok(om.includes('data-testid="wizard-empty"'))
})

test('Phase 15: Bangumi provider implements 401 auth cooldown suppression and auto-reset', () => {
  const bgm = read('../../internal/metadata/bangumi.go')
  assert.ok(bgm.includes('defaultBGMAuthCooldown'))
  assert.ok(bgm.includes('authCooldownUntil'))
  assert.ok(bgm.includes('authCooldownToken'))
  assert.ok(bgm.includes('recordAuthFailure'))
  assert.ok(bgm.includes('resetAuthCooldownForToken'))
  assert.ok(bgm.includes('ResetAuthCooldown'))
})
