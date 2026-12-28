import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import test from 'node:test'

const __dirname = dirname(fileURLToPath(import.meta.url))
const readWeb = (rel) => readFileSync(resolve(__dirname, '..', rel), 'utf8')
const countLines = (src) => src.split('\n').length

test('Phase 48A: QBOrphanCleanupModal.vue < 160L and extracts QBOrphanPreviewLists.vue', () => {
  const modal = readWeb('src/components/QBOrphanCleanupModal.vue')
  const lists = readWeb('src/components/qb/QBOrphanPreviewLists.vue')

  assert.ok(countLines(modal) < 160, `QBOrphanCleanupModal.vue should be < 160L, got ${countLines(modal)}`)
  assert.ok(modal.includes('QBOrphanPreviewLists'), 'should mount QBOrphanPreviewLists')
  assert.ok(modal.includes('aria-modal="true"'), 'should preserve aria-modal')
  assert.ok(modal.includes('aria-labelledby="qb-orphan-cleanup-title"'), 'should preserve aria-labelledby')
  assert.ok(modal.includes('role="alert"'), 'should preserve role=alert')
  assert.ok(modal.includes("e.key === 'Escape' && props.open && !props.cleanupExecuting"), 'should guard Escape')
  assert.ok(modal.includes('deleteFiles') && modal.includes('confirmDeleteFiles'), 'should keep double confirmation')

  assert.ok(lists.includes('grid-cols-1 sm:grid-cols-3'), 'preview summary should be 1-col on 375px and 3-col on sm+')
  for (const sym of ['executableBatchCandidates', 'executableBytes', 'executableBatchOverflow', 'previewResult.skipped', 'formatSize', 'translateReason', 'formatBlockReason']) {
    assert.ok(lists.includes(sym), `QBOrphanPreviewLists should include ${sym}`)
  }
})

test('Phase 48A: SubscriptionForm.vue < 160L and preserves contracts', () => {
  const form = readWeb('src/views/SubscriptionForm.vue')
  const state = readWeb('src/composables/useSubscriptionFormState.ts')
  const fields = readWeb('src/components/subscription/SubscriptionFormFields.vue')

  assert.ok(countLines(form) < 160, `SubscriptionForm.vue should be < 160L, got ${countLines(form)}`)
  assert.ok(form.includes('useSubscriptionFormState'), 'should use useSubscriptionFormState')
  assert.ok(form.includes('SubscriptionFormFields'), 'should mount SubscriptionFormFields')
  assert.ok(form.includes('data-testid="organize-preview-skeleton"'), 'should keep skeleton testid')
  assert.ok(form.includes('animate-pulse'), 'should keep animate-pulse skeleton')

  for (const sym of ['titleCN', 'season', 'animeType', 'subgroupName', 'bangumiId', 'rssUrl', 'customPath', 'loadSubgroups', 'selectSuggestedSubgroup', 'applyRoutePrefill', 'handleSubmit']) {
    assert.ok(state.includes(sym), `useSubscriptionFormState should include ${sym}`)
  }
  assert.ok(state.includes("mode.value = 'rss'") && state.includes('void handlePreviewRSS()'), 'rssUrl prefill should switch to rss mode and preview')

  assert.ok(fields.includes('value="剧场版"') && fields.includes('value="特别篇"'), 'should preserve Chinese anime_type options')
  assert.match(fields, /anime_type/, 'should preserve anime_type contract comment')
})
