import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const read = (p) => readFileSync(resolve(process.cwd(), p), 'utf8')

test('Phase 92B P1-3: handleSaveEdit uses nullish coalescing for episode counts', () => {
  const src = read('src/composables/useSubscriptionDetailActions.ts')
  assert.match(src, /current_episodes:\s*data\?\.current_episodes\s*\?\?\s*prev\?\.current_episodes\s*\?\?\s*0/)
  assert.match(src, /stalled_episodes:\s*data\?\.stalled_episodes\s*\?\?\s*prev\?\.stalled_episodes\s*\?\?\s*0/)
  assert.doesNotMatch(src, /current_episodes:\s*data\?\.current_episodes\s*\|\|/)
  assert.doesNotMatch(src, /stalled_episodes:\s*data\?\.stalled_episodes\s*\|\|/)
})

test('Phase 92B P1-4: Subscriptions.vue refreshVisible refreshes cover heal status', () => {
  const src = read('src/views/Subscriptions.vue')
  const match = src.match(/function refreshVisible\([^)]*\)\s*\{([\s\S]*?)\n\}/)
  assert.ok(match, 'refreshVisible not found')
  assert.match(match[1], /void fetchSubscriptions\(\)/)
  assert.match(match[1], /void fetchCoverHealStatus\(\)/)
})

test('Phase 92B P2-1 & P2-2: subscriptions error toast on refresh failure and aligned i18n keys', () => {
  const data = read('src/composables/useSubscriptionsData.ts')
  assert.doesNotMatch(data, /subscriptions\.error\.load/)
  assert.match(data, /t\('subs\.error\.load'\)/)
  assert.match(data, /window\.showToast\?\.\(msg,\s*'error'\)/)

  const actions = read('src/composables/useSubscriptionsActions.ts')
  assert.doesNotMatch(actions, /subscriptions\.error\.operation/)
  assert.match(actions, /t\('subs\.error\.op'\)/)
})

test('Phase 92B P2-5: useSubscriptionRuleState resets internalSync via nextTick', () => {
  const src = read('src/composables/useSubscriptionRuleState.ts')
  assert.match(src, /import\s*\{\s*nextTick,\s*ref,\s*watch\s*\}\s*from\s*'vue'/)
  const matches = src.match(/void nextTick\(\(\) => \{\s*internalSync = false\s*\}\)/g) || []
  assert.equal(matches.length, 2, 'expected both emitAllFromState and applyRawJsonEdit to reset internalSync in nextTick')
})
