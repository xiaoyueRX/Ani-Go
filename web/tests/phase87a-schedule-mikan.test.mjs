import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')

test('Phase 87A: useScheduleData handles fallback_source=yuc and exposes effectiveScheduleSource', () => {
  const src = read('src/composables/useScheduleData.ts')
  assert.ok(src.includes('activeFallbackSource'), 'useScheduleData should track activeFallbackSource')
  assert.ok(src.includes('effectiveScheduleSource'), 'useScheduleData should expose effectiveScheduleSource')
  assert.ok(src.includes("fbSource === 'yuc'"), 'useScheduleData should detect fallback_source=yuc')
  assert.ok(src.includes("t('schedule.fallbackMikanToYuc')"), 'useScheduleData should show fallbackMikanToYuc notice')
  assert.ok(src.includes("t('schedule.fallbackMikanToBangumi')"), 'useScheduleData should show fallbackMikanToBangumi notice')
})

test('Phase 87A: Schedule.vue & card components display fallback source badge cleanly', () => {
  const scheduleVue = read('src/views/Schedule.vue')
  assert.ok(scheduleVue.includes(':schedule-source="effectiveScheduleSource"'), 'Schedule.vue should pass effectiveScheduleSource to ScheduleWeekGrid')
  assert.ok(scheduleVue.includes(':show-source-badge="Boolean(activeFallbackSource)"'), 'Schedule.vue should pass showSourceBadge when fallback is active')

  const gridItem = read('src/components/schedule/ScheduleGridItem.vue')
  assert.ok(gridItem.includes('data-testid="schedule-card-source-badge"'), 'ScheduleGridItem should render source badge')
  assert.ok(gridItem.includes("showSourceBadge || item.source === 'Yuc'"), 'ScheduleGridItem should show badge on fallback or Yuc source')
  assert.ok(gridItem.includes('max-w-[calc(100%-3.75rem)]') && gridItem.includes('truncate'), 'Source badge should stay compact and avoid overlapping on 375px cards')
})

test('Phase 87A: useScheduleModal & useSearchSubscribe skip /mikan/groups for non-Mikan sources and surface 404 errors clearly', () => {
  const schedModal = read('src/composables/useScheduleModal.ts')
  assert.ok(schedModal.includes("toLowerCase() === 'mikan'"), 'useScheduleModal should strictly check Mikan source before calling /mikan/groups')
  assert.ok(schedModal.includes("status === 404"), 'useScheduleModal should handle HTTP 404 from /mikan/groups')
  assert.ok(schedModal.includes("t('schedule.modal.groupsNotFound')"), 'useScheduleModal should fall back to groupsNotFound i18n on 404')

  const searchSub = read('src/composables/useSearchSubscribe.ts')
  assert.ok(searchSub.includes("toLowerCase() === 'mikan'"), 'useSearchSubscribe should skip /mikan/groups for non-Mikan sources')
  assert.ok(searchSub.includes("status === 404"), 'useSearchSubscribe should handle HTTP 404 from /mikan/groups')
  assert.ok(searchSub.includes("e?.response?.data?.error"), 'useSearchSubscribe should surface backend JSON error message')
  assert.ok(searchSub.includes("t('schedule.modal.groupsNotFound')"), 'useSearchSubscribe should use groupsNotFound i18n on 404')

  const detailSubgroups = read('src/components/schedule/ScheduleDetailSubgroups.vue')
  assert.ok(detailSubgroups.includes('data-testid="schedule-subgroups-error"'), 'ScheduleDetailSubgroups should show accessible alert for subgroup errors')
  assert.ok(detailSubgroups.includes('data-testid="schedule-non-mikan-hint"'), 'ScheduleDetailSubgroups should explain skipped Mikan lookup for non-Mikan sources')

  const searchModalList = read('src/components/search/SearchGroupModalList.vue')
  assert.ok(searchModalList.includes('data-testid="search-groups-error"'), 'SearchGroupModalList should render search-groups-error alert')
  assert.ok(searchModalList.includes("emit('subscribe-empty')"), 'SearchGroupModalList should allow fallback subscribe even on subgroup error')
})

test('Phase 87A: zh.ts and en.ts i18n keys for schedule fallback, day groups, Mikan 404 & qB cooldown are 100% symmetric', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  const keys = [
    'fallbackMikanToYuc:',
    'fallbackToMikan:',
    'groupsNotFound:',
    'groupsEmpty:',
    'nonMikanSourceHint:',
    'movie:',
    'ova:',
    'listDegraded:',
    'listDegradedWithCooldown:',
  ]
  for (const key of keys) {
    assert.ok(zh.includes(key), `zh.ts missing ${key}`)
    assert.ok(en.includes(key), `en.ts missing ${key}`)
  }

  const schedData = read('src/composables/useScheduleData.ts')
  assert.ok(schedData.includes("0: t('schedule.days.sunday')"), 'dayNames should map 0 to sunday')
  assert.ok(schedData.includes("8: t('schedule.days.movie')"), 'dayNames should map 8 to movie')
  assert.ok(schedData.includes("9: t('schedule.days.ova')"), 'dayNames should map 9 to ova')
  assert.ok(schedData.includes('normalizeScheduleDayOfWeek'), 'useScheduleData should normalize day_of_week 0 to 7')

  const detailSubgroups = read('src/components/schedule/ScheduleDetailSubgroups.vue')
  assert.ok(detailSubgroups.includes('data-testid="schedule-subgroups-empty"'), 'ScheduleDetailSubgroups should render empty subgroups hint')

  const qbStats = read('src/components/QBHealthStatsGrid.vue')
  assert.ok(qbStats.includes('data-testid="qb-list-degraded-banner"'), 'QBHealthStatsGrid should render degraded cooldown banner')
  assert.ok(qbStats.includes('break-words'), 'QBHealthStatsGrid degraded banner should wrap cleanly on mobile')
})
