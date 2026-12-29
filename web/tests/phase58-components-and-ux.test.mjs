import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

const read = (rel) => readFileSync(new URL(`../${rel}`, import.meta.url), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length

test('Phase 58A: 5 大组件拆分后均 <170L 且保留子组件引用', () => {
  const pairs = [
    ['src/views/Layout.vue', 'src/components/v2/LayoutMobileHeader.vue', '<LayoutMobileHeader'],
    ['src/components/QBOrphanSection.vue', 'src/components/QBOrphanList.vue', '<QBOrphanList'],
    ['src/components/schedule/ScheduleDetailModal.vue', 'src/components/schedule/ScheduleDetailFooter.vue', '<ScheduleDetailFooter'],
    ['src/views/Downloads.vue', 'src/components/downloads/DownloadsContent.vue', '<DownloadsContent'],
    ['src/views/SettingsPage.vue', 'src/components/settings/SettingsHeaderBanners.vue', '<SettingsHeaderBanners'],
  ]
  for (const [parent, child, tag] of pairs) {
    assert.ok(lineCount(parent) < 170, `${parent} should be <170L, got ${lineCount(parent)}L`)
    assert.ok(lineCount(child) < 170, `${child} should be <170L, got ${lineCount(child)}L`)
    assert.ok(read(parent).includes(tag), `${parent} should mount ${tag}`)
  }
})

test('Phase 58A: 保留关键 data-testid 与语义化交互按钮', () => {
  assert.ok(read('src/views/Layout.vue').includes('data-testid="layout-floating-stack"'))
  assert.ok(read('src/components/schedule/ScheduleDetailModal.vue').includes('data-testid="schedule-detail-skeleton"'))
  assert.ok(read('src/components/settings/SettingsHeaderBanners.vue').includes('data-testid="settings-loading-skeleton"'))
  assert.ok(read('src/views/SettingsPage.vue').includes('data-testid="settings-tab-skeleton"'))

  const mobileHeader = read('src/components/v2/LayoutMobileHeader.vue')
  assert.ok(mobileHeader.includes('<router-link to="/subscriptions"'), 'Logo should use semantic router-link')
  assert.ok(!mobileHeader.includes('<div class="flex min-w-0 items-center gap-2 cursor-pointer px-2" @click="router.push'), 'Logo should not use clickable div')

  const onboarding = read('src/components/OnboardingModal.vue')
  assert.ok(onboarding.includes('<button type="button" class="absolute inset-0'), 'Onboarding backdrop should be semantic button')
  assert.ok(onboarding.includes('<button type="button" v-for="(st, idx) in steps"'), 'Onboarding steps should be semantic buttons')
  assert.ok(onboarding.includes(":aria-current=\"idx === currentStep ? 'step' : undefined\""))

  const modal = read('src/components/schedule/ScheduleDetailModal.vue')
  assert.ok(modal.includes('<button type="button" class="modal-backdrop'), 'ScheduleDetailModal backdrop should be semantic button')

  assert.ok(read('src/components/QBOrphanSection.vue').includes(":aria-label=\"$t('common.close')\""))
})

test('Phase 58A: DaisyUI 旧类迁移至 Tailwind v4 + --v2-* token', () => {
  const plugins = read('src/components/settings/SettingsPluginsTab.vue') + '\n' + read('src/components/settings/SettingsPluginCard.vue')
  assert.ok(!plugins.includes('badge-warning'), 'SettingsPluginsTab should not use badge-warning')
  assert.ok(!plugins.includes('badge-error'), 'SettingsPluginsTab should not use badge-error')
  assert.ok(plugins.includes('var(--v2-warning)'))
  assert.ok(plugins.includes('var(--v2-error)'))

  const backup = read('src/components/settings/SettingsBackupTab.vue') + '\n' + read('src/components/settings/SettingsMigrateModal.vue')
  assert.ok(!backup.includes('modal-open'), 'SettingsBackupTab should not use modal-open')
  assert.ok(!backup.includes('modal-box'), 'SettingsBackupTab should not use modal-box')
  assert.ok(!backup.includes('modal-action'), 'SettingsBackupTab should not use modal-action')
  assert.ok(!backup.includes('loading-spinner'), 'SettingsBackupTab should not use loading-spinner')
  assert.ok(backup.includes('Loader2'))
})
