import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length

test('Phase 34A: NotificationEditorModal slimmed <= 175L and preserves contracts', () => {
  const modalPath = 'src/components/notification/NotificationEditorModal.vue'
  const fieldsPath = 'src/components/notification/NotificationChannelFields.vue'
  const qqPath = 'src/components/notification/NotificationQQBindCard.vue'

  const lines = lineCount(modalPath)
  assert.ok(lines <= 175, `NotificationEditorModal.vue should be <= 175L, got ${lines}`)

  const modal = read(modalPath)
  const fields = read(fieldsPath)
  const webhookFields = read('src/components/notification/NotificationWebhookFields.vue')
  const qq = read(qqPath)

  // Parent contracts
  for (const token of ['Escape', 'onBeforeUnmount', 'role="dialog"', 'aria-modal="true"', 'max-h-[90dvh] overflow-y-auto', `:aria-label="t('common.close')"`, '<NotificationChannelFields :ctx="ctx" />']) {
    assert.ok(modal.includes(token), `NotificationEditorModal.vue missing required token: ${token}`)
  }

  // Child contracts & 375px / i18n polish
  assert.ok(fields.includes('<NotificationQQBindCard :ctx="ctx" />'))
  assert.ok(webhookFields.includes('flex-col sm:flex-row'), 'webhook header rows must stack cleanly at 375px')
  assert.ok(qq.includes(`:alt="t('notifyCenter.qqBind.title')"`), 'QQ QR img alt must use i18n')
  assert.ok(!qq.includes('alt="QQ Bot QR Code"'))
  assert.ok(!/[\u4e00-\u9fa5]/.test(modal.replace(/<!--[\s\S]*?-->/g, '')))
  assert.ok(!/[\u4e00-\u9fa5]/.test(fields.replace(/<!--[\s\S]*?-->/g, '')))
  assert.ok(!/[\u4e00-\u9fa5]/.test(webhookFields.replace(/<!--[\s\S]*?-->/g, '')))
  assert.ok(!/[\u4e00-\u9fa5]/.test(qq.replace(/<!--[\s\S]*?-->/g, '')))
})

test('Phase 34A: ThemeAppearancePanel slimmed <= 175L and preserves contracts', () => {
  const panelPath = 'src/components/v2/ThemeAppearancePanel.vue'
  const cardPath = 'src/components/v2/ThemePackCard.vue'
  const importerPath = 'src/components/v2/ThemeJsonImporter.vue'

  const lines = lineCount(panelPath)
  assert.ok(lines <= 175, `ThemeAppearancePanel.vue should be <= 175L, got ${lines}`)

  const panel = read(panelPath) + '\n' + read('src/components/v2/ThemeRemoveConfirmModal.vue')
  const card = read(cardPath)
  const importer = read(importerPath)

  assert.ok(!panel.includes('confirm('), 'ThemeAppearancePanel.vue must not use window.confirm')
  for (const token of [
    'pendingRemovePack',
    'themePanel.removeConfirmTitle',
    'themePanel.removeConfirmBtn',
    "addEventListener?.('keydown', handleThemePanelKeydown)",
    "removeEventListener?.('keydown', handleThemePanelKeydown)",
    "e.key === 'Escape'",
    '<ThemePackCard',
    '<ThemeJsonImporter',
  ]) {
    assert.ok(panel.includes(token), `ThemeAppearancePanel.vue missing required token: ${token}`)
  }

  // 375px grid & no hardcoded Action button label
  assert.ok(card.includes('grid-cols-1 sm:grid-cols-2'), 'ThemePackCard style grid must be 1 col at 375px')
  assert.ok(!/>\s*Action\s*</.test(card), 'ThemePackCard must not contain hardcoded Action text')
  assert.ok(importer.includes('update:modelValue'))
})

test('Phase 34A: AlertCenterDrawer i18n close, skeleton screen, and flex-wrap toolbar', () => {
  const drawer = read('src/components/AlertCenterDrawer.vue') + '\n' + read('src/components/notification/AlertCenterFilterBar.vue')
  assert.ok(!drawer.includes('aria-label="Close"'), 'hardcoded aria-label="Close" must be removed')
  assert.ok(drawer.includes(`:aria-label="t('common.close')"`))
  assert.ok(drawer.includes('v2-panel-muted animate-pulse'), 'must render skeleton cards on initial load')
  assert.ok(drawer.includes('v-for="idx in 3"'))
  assert.ok(drawer.includes('flex-wrap items-center justify-between gap-2 shrink-0'))

  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  assert.ok(zh.includes("close: '关闭'"), 'zh.ts missing common.close')
  assert.ok(en.includes("close: 'Close'"), 'en.ts missing common.close')
})
