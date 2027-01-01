import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const read = (p) => readFileSync(resolve(process.cwd(), p), 'utf8')

test('Phase 90B P1-1: cover heal all-failed branch and CoverHealResult alignment', () => {
  const banner = read('src/components/subscription/SubscriptionsStatusBanners.vue')
  assert.match(banner, /import type \{ CoverHealResult \} from '\.\.\/\.\.\/composables\/useSubscriptionsActions'/)
  assert.match(banner, /coverHealResult: CoverHealResult \| null/)
  assert.match(banner, /coverHealResult\.healed === 0 && coverHealResult\.failed > 0/)
  assert.match(banner, /subs\.healCovers\.allFailed/)
  assert.match(banner, /data-testid="cover-heal-banner"/)

  const actions = read('src/composables/useSubscriptionsActions.ts')
  assert.match(actions, /else if \(failed > 0\)/)
  assert.match(actions, /t\('subs\.healCovers\.allFailed'/)
})

test('Phase 90B P1-2: regex sandbox clears stale results on input/rule changes', () => {
  const core = read('src/composables/useSettingsCore.ts')
  assert.match(core, /const regexTestStale = ref\(false\)/)
  assert.match(core, /watch\(regexTestTitle,/)
  assert.match(core, /watch\(customRegexList,/)
  assert.match(core, /regexTestResult\.value = null/)

  const sandbox = read('src/components/settings/SettingsRegexTestSandbox.vue')
  assert.match(sandbox, /data-testid="regex-test-stale-hint"/)
  assert.match(sandbox, /settings\.customRegexTab\.testStaleHint/)
})

test('Phase 90B P1-3: cache layer card exposes L1/L2 fields and breakdown', () => {
  const fmt = read('src/components/v2/cacheStatsFormat.ts')
  for (const field of ['l1_hits?:', 'l1_misses?:', 'l1_hit_rate?:', 'db_hits?:', 'db_misses?:', 'db_hit_rate?:', 'mem_entries?:', 'db_entries?:']) {
    assert.ok(fmt.includes(field), `missing field ${field} in cacheStatsFormat.ts`)
  }
  const card = read('src/components/v2/CacheLayerCard.vue')
  assert.match(card, /data-testid="cache-parser-layers"/)
  assert.match(card, /cacheStats\.l1Label/)
  assert.match(card, /cacheStats\.l2Label/)
  assert.match(card, /mem_entries/)
  assert.match(card, /db_entries/)
})

test('Phase 90B P2-1: cover heal status API fallback marks degraded state and tooltip', () => {
  const actions = read('src/composables/useSubscriptionsActions.ts')
  assert.match(actions, /degraded\?: boolean/)
  assert.match(actions, /coverHealStatusDegraded = ref\(false\)/)
  assert.match(actions, /degraded: true/)

  const bar = read('src/components/subscription/SubscriptionsActionBar.vue')
  assert.match(bar, /coverHealStatus\?\.degraded/)
  assert.match(bar, /subs\.healCovers\.tooltipDegraded/)
})

test('Phase 90B P2-2: search warnings preserve status=cooldown and render cooldown badge', () => {
  const searchEngine = read('src/composables/useSearchEngine.ts')
  assert.match(searchEngine, /const status = String\(\(item as any\)\.status \|\| ''\)\.trim\(\)/)
  assert.match(searchEngine, /status\.toLowerCase\(\) === 'cooldown'/)

  const bar = read('src/components/search/SearchSourceBar.vue')
  assert.match(bar, /data-testid="search-source-cooldown-badge"/)
  assert.match(bar, /search\.sourceCooldownBadge/)
})

test('Phase 90B i18n: new zh and en keys exist symmetrically', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  for (const key of ['allFailed:', 'tooltipDegraded:', 'testStaleHint:', 'sourceCooldownBadge:', 'l1Label:', 'l2Label:', 'entriesShort:']) {
    assert.ok(zh.includes(key), `zh.ts missing ${key}`)
    assert.ok(en.includes(key), `en.ts missing ${key}`)
  }
})
