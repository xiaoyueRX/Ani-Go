import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length
const stripHtmlComments = (s) => s.replace(/<!--[\s\S]*?-->/g, '')
const templateOf = (src) => {
  const m = src.match(/<template>([\s\S]*?)<\/template>/)
  return m ? m[1] : ''
}
const hasChinese = (s) => /[\u4e00-\u9fa5]/.test(s)

test('Phase 36A: NotificationCenterPanel slimmed <= 250L with extracted cards & 375px polish', () => {
  const panelPath = 'src/components/NotificationCenterPanel.vue'
  const cardPath = 'src/components/notification/NotificationChannelCard.vue'
  const cooldownPath = 'src/components/notification/NotificationCooldownCard.vue'

  const lines = lineCount(panelPath)
  assert.ok(lines <= 250, `NotificationCenterPanel.vue should be <= 250L, got ${lines}`)

  const panel = read(panelPath)
  const card = read(cardPath)
  const cooldown = read(cooldownPath)

  const panelBundle = panel + '\n' + read('src/components/notification/NotificationCenterItem.vue')
  // Required parent contracts
  for (const token of [
    'useNotificationCenter',
    'defineExpose(',
    'NotificationEditorModal',
    'data-testid="notify-center-retry"',
    'data-testid="notify-center-skeleton"',
    'stopQQBindPolling(true)',
    "t('notifyCenter.emptyChannels')",
    '<NotificationCooldownCard',
    '<NotificationChannelCard',
  ]) {
    assert.ok(panelBundle.includes(token), `NotificationCenterPanel.vue missing required token: ${token}`)
  }

  // Skeleton has right-side action button placeholders
  assert.ok(panel.includes('h-7 w-16 rounded-lg'), 'NotificationCenterPanel skeleton should include action button placeholders')

  // Child component 375px polish
  assert.ok(card.includes('break-words line-clamp-2'), 'NotificationChannelCard feedback should use break-words line-clamp-2')
  assert.ok(cooldown.includes('flex-wrap') && cooldown.includes('w-full sm:w-28'), 'NotificationCooldownCard should adapt cleanly to 375px')

  // Zero hardcoded Chinese in templates
  for (const [name, src] of [
    ['NotificationCenterPanel.vue', panel],
    ['NotificationChannelCard.vue', card],
    ['NotificationCooldownCard.vue', cooldown],
  ]) {
    assert.equal(hasChinese(stripHtmlComments(templateOf(src))), false, `${name} template must not contain hardcoded Chinese`)
  }
})

test('Phase 36A: Schedule.vue slimmed < 320L with extracted subcomponents & 375px source switcher', () => {
  const schedulePath = 'src/views/Schedule.vue'
  const bannersPath = 'src/components/schedule/ScheduleStatusBanners.vue'
  const emptyPath = 'src/components/schedule/ScheduleEmptyState.vue'
  const batchPath = 'src/components/schedule/ScheduleBatchBar.vue'

  const lines = lineCount(schedulePath)
  assert.ok(lines < 320, `Schedule.vue should be < 320L, got ${lines}`)

  const schedule = read(schedulePath)
  const banners = read(bannersPath)
  const empty = read(emptyPath)
  const batch = read(batchPath)

  // Required parent contracts (phase19/phase29 guards)
  const scheduleBundle = schedule + '\n' + read('src/components/schedule/ScheduleToolbar.vue') + '\n' + read('src/components/schedule/ScheduleSkeleton.vue') + '\n' + read('src/components/schedule/ScheduleWeekGrid.vue')
  for (const token of [
    '<ScheduleWeekdayStrip',
    '<ScheduleSubgroupModals',
    '<ScheduleDetailModal',
    '<ScheduleStatusBanners',
    '<ScheduleEmptyState',
    '<ScheduleBatchBar',
    'selectedItem',
    'resolveSubscribedId',
    'subgroupPromptMode',
    'handleScheduleModalKeydown',
    "e.key !== 'Escape'",
    'fetchSchedule(false, true)',
    'v-for="j in 6"',
    'max-w-full',
    'truncate',
    'flex-col sm:flex-row',
    'abortModalGroups()',
    'overflow-x-auto',
  ]) {
    assert.ok(scheduleBundle.includes(token), `Schedule.vue missing required token: ${token}`)
  }

  // Subcomponent responsive & contract checks
  assert.ok(banners.includes('flex-col sm:flex-row'), 'ScheduleStatusBanners error banner should preserve flex-col sm:flex-row')
  assert.ok(batch.includes('flex-col sm:flex-row'), 'ScheduleBatchBar should preserve flex-col sm:flex-row')
  assert.ok(empty.includes("schedule.empty.noMatch"), 'ScheduleEmptyState should render empty/noMatch state')

  // Zero hardcoded Chinese in templates
  for (const [name, src] of [
    ['Schedule.vue', schedule],
    ['ScheduleStatusBanners.vue', banners],
    ['ScheduleEmptyState.vue', empty],
    ['ScheduleBatchBar.vue', batch],
  ]) {
    assert.equal(hasChinese(stripHtmlComments(templateOf(src))), false, `${name} template must not contain hardcoded Chinese`)
  }
})
