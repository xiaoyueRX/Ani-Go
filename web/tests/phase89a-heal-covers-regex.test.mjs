import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const read = (p) => readFileSync(resolve(process.cwd(), p), 'utf8')

test('Phase 89A: useSubscriptionsActions integrates GET /subscriptions/heal-covers/status', () => {
  const src = read('src/composables/useSubscriptionsActions.ts')
  assert.match(src, /export interface CoverHealStatus/)
  assert.match(src, /\/subscriptions\/heal-covers\/status/)
  assert.match(src, /fetchCoverHealStatus/)
  assert.match(src, /coverHealStatus\.value\.total_needs_heal/)
  assert.match(src, /await fetchCoverHealStatus\(\)/)
})

test('Phase 89A: Subscriptions page and header wire cover heal status badge', () => {
  const view = read('src/views/Subscriptions.vue')
  assert.match(view, /fetchCoverHealStatus/)
  assert.match(view, /:cover-heal-status="coverHealStatus"/)

  const hdr = read('src/components/subscription/SubscriptionsHeader.vue')
  assert.match(hdr, /coverHealStatus\?: CoverHealStatus \| null/)

  const bar = read('src/components/subscription/SubscriptionsActionBar.vue')
  assert.match(bar, /data-testid="heal-covers-btn"/)
  assert.match(bar, /data-testid="heal-covers-badge"/)
  assert.match(bar, /subs\.healCovers\.tooltipCount/)
})

test('Phase 89A: zh and en locales define healCovers.tooltipCount symmetrically', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  assert.match(zh, /tooltipCount:.*\{total\}.*\{missing\}.*\{mikan\}/)
  assert.match(en, /tooltipCount:.*\{total\}.*\{missing\}.*\{mikan\}/)
})

test('Phase 89A: SettingsRegexTestSandbox renders parsed cleaned title', () => {
  const sandbox = read('src/components/settings/SettingsRegexTestSandbox.vue')
  assert.match(sandbox, /data-testid="regex-test-result"/)
  assert.match(sandbox, /ctx\.regexTestResult\.title/)
  assert.match(sandbox, /settings\.customRegexTab\.animeTitle/)
})
