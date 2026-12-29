import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const root = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(root, rel), 'utf8')

test('Phase 55: CacheSourceHealthBadge wires qB cooldown and session rebuild pills', () => {
  const fmt = read('src/components/v2/cacheStatsFormat.ts')
  for (const field of [
    'qb_list_cooldown_active',
    'qb_list_cooldown_remaining_sec',
    'qb_list_cooldown_skipped',
    'qb_session_rebuild_count',
  ]) {
    assert.match(fmt, new RegExp(field), `cacheStatsFormat.ts missing ${field}`)
  }

  const badge = read('src/components/v2/CacheSourceHealthBadge.vue')
  assert.match(badge, /data-testid="cache-stats-qb-list-cooldown"/)
  assert.match(badge, /data-testid="cache-stats-qb-session-rebuilds"/)
  assert.match(badge, /flex-wrap/)
  assert.match(badge, /break-words/)

  const card = read('src/components/v2/CacheStatsCard.vue')
  assert.ok(card.split('\n').length < 200, 'CacheStatsCard.vue must stay <200L')
})

test('Phase 55: zero input-bordered / select-bordered left in web/src', () => {
  const hits = []
  const walk = (dir) => {
    for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, ent.name)
      if (ent.isDirectory()) walk(full)
      else if (/\.(vue|ts|js)$/.test(ent.name)) {
        const text = fs.readFileSync(full, 'utf8')
        if (/input-bordered|select-bordered/.test(text)) hits.push(full)
      }
    }
  }
  walk(path.join(root, 'src'))
  assert.deepEqual(hits, [])
})

test('Phase 55: line count guardrails and a11y aria-label coverage', () => {
  assert.ok(read('src/components/subscription/SubscriptionEpisodeTable.vue').split('\n').length < 160)
  assert.ok(read('src/components/subscription/SubscriptionEpisodeReviewCell.vue').split('\n').length < 160)
  assert.ok(read('src/components/notification/NotificationEditorModal.vue').split('\n').length <= 175)
  assert.ok(read('src/components/PluginPanel.vue').split('\n').length <= 185)

  for (const rel of [
    'src/components/AutoWashWeightsCard.vue',
    'src/components/settings/SettingsBackupTab.vue',
    'src/components/downloads/DownloadTaskRowActions.vue',
    'src/components/subscription/SubscriptionsListView.vue',
    'src/components/settings/SettingsAiTab.vue',
    'src/components/AlertCenterDrawer.vue',
    'src/components/QBHealthPanel.vue',
  ]) {
    assert.match(read(rel), /aria-label/, `${rel} should include aria-label`)
  }
})
