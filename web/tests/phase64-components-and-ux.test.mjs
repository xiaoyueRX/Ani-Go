import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const countLines = (rel) => read(rel).split(/\r?\n/).length

test('Phase 64A: Top 5 components are split to <=130L with preserved testids and contracts', () => {
  const limits = [
    ['src/components/AutoWashAuditPanel.vue', 130],
    ['src/components/v2/CommandPalette.vue', 130],
    ['src/components/settings/SettingsAccountTab.vue', 130],
    ['src/components/QBHealthStatsGrid.vue', 130],
    ['src/components/PluginPanel.vue', 130],
  ]
  for (const [file, max] of limits) {
    assert.ok(countLines(file) <= max, `${file} exceeds ${max} lines (got ${countLines(file)})`)
  }
  assert.match(read('src/components/AutoWashAuditPanel.vue'), /data-testid="auto-wash-audits-skeleton"/)
  assert.match(read('src/components/AutoWashAuditPanel.vue'), /AutoWashAuditItemCard/)
  assert.match(read('src/components/v2/CommandPalette.vue'), /useCommandPalette/)
  assert.match(read('src/components/v2/CommandPalette.vue'), /aria-labelledby="command-palette-title"/)
  assert.match(read('src/components/settings/SettingsAccountTab.vue'), /SettingsPasswordForm/)
  assert.match(read('src/components/QBHealthStatsGrid.vue'), /QBHealthMetricTile/)
  assert.match(read('src/components/PluginPanel.vue'), /data-testid="plugin-panel-skeleton"/)
  assert.match(read('src/components/PluginPanel.vue'), /usePluginPanel/)
})

test('Phase 64A: Top 8 DaisyUI files cleared of legacy DaisyUI classes', () => {
  const daisyRe = /(?<![a-z0-9-])(btn(?:-(?:primary|secondary|accent|ghost|link|outline|error|warning|info|success|neutral|xs|sm|md|lg))?|badge(?:-(?:primary|secondary|accent|ghost|outline|error|warning|info|success|neutral|xs|sm|md|lg))?|modal(?:-open|-box|-action|-backdrop)?|alert(?:-(?:info|success|warning|error))?|input-bordered|select-bordered|loading-spinner|toggle(?:-(?:primary|secondary|accent|success|warning|error))?|checkbox|bg-base-[0-9]+|text-base-content|border-base-[0-9]+)\b/
  const files = [
    'src/components/ui/EmptyState.vue',
    'src/components/schedule/ScheduleSubgroupPickerDialog.vue',
    'src/components/schedule/ScheduleDetailModal.vue',
    'src/components/schedule/ScheduleBatchResultDialog.vue',
    'src/components/cloud115/Cloud115StrmPresetFields.vue',
    'src/components/AutoWashPolicyCard.vue',
    'src/components/ui/SurfaceCard.vue',
    'src/components/ui/SegmentedTabs.vue',
  ]
  for (const file of files) {
    const src = read(file)
    const classAttrs = [...src.matchAll(/class="([^"]*)"/g)].map(m => m[1]).join(' ')
    assert.ok(!daisyRe.test(classAttrs), `${file} still contains legacy DaisyUI class: ${classAttrs.match(daisyRe)?.[0]}`)
  }
})

test('Phase 64A: FocusTrap, aria-modal/aria-labelledby, form labels, skeletons and loading-spinner cleanup', () => {
  const trapped = [
    'src/components/schedule/ScheduleBatchResultDialog.vue',
    'src/components/schedule/ScheduleSubgroupPickerDialog.vue',
    'src/components/schedule/ScheduleDetailModal.vue',
    'src/components/schedule/ScheduleSubgroupPromptDialog.vue',
    'src/components/subscription/SubscriptionsAiDrawer.vue',
    'src/components/subscription/SubscriptionDeleteDialog.vue',
    'src/components/subscription/SubscriptionsBatchDeleteModal.vue',
    'src/components/v2/ThemeRemoveConfirmModal.vue',
  ]
  for (const file of trapped) {
    const src = read(file)
    assert.match(src, /useFocusTrap/, `${file} missing useFocusTrap`)
    assert.match(src, /aria-modal="true"/, `${file} missing aria-modal="true"`)
    assert.match(src, /aria-labelledby=/, `${file} missing aria-labelledby`)
  }

  for (const file of [
    'src/components/cloud115/Cloud115StrmPresetFields.vue',
    'src/components/MediaSyncAdapterFields.vue',
    'src/components/SubscriptionWashOverrideForm.vue',
    'src/components/AutoWashWeightsCard.vue',
  ]) {
    const src = read(file)
    assert.match(src, /\bfor=/, `${file} missing label for=`)
    assert.match(src, /\bid=/, `${file} missing control id=`)
  }

  assert.doesNotMatch(read('src/views/Login.vue'), /(?<!max-)w-\[390px\]/)
  assert.doesNotMatch(read('src/components/schedule/ScheduleDetailModal.vue'), /whitespace-nowrap/)
  assert.match(read('src/components/downloads/DownloadsStateView.vue'), /data-testid="downloads-loading-skeleton"/)
  assert.match(read('src/components/subscription/SubscriptionsContent.vue'), /data-testid="subscriptions-loading-skeleton"/)
  assert.match(read('src/components/schedule/ScheduleSkeleton.vue'), /data-testid="schedule-skeleton"/)

  for (const file of [
    'src/components/SubscriptionCard.vue',
    'src/components/search/SearchSourceBar.vue',
    'src/views/SubscriptionForm.vue',
  ]) {
    assert.doesNotMatch(read(file), /loading-spinner/, `${file} still has loading-spinner`)
  }
})
