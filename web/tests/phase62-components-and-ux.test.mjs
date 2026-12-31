import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))
const webRoot = join(__dirname, '..')
const read = (rel) => readFileSync(join(webRoot, rel), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length

function collectLeafEntries(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...collectLeafEntries(v, p))
    else out.push([p, v])
  }
  return out.sort((a, b) => a[0].localeCompare(b[0]))
}

test('Phase 62A: Top 5 大组件均拆分至 <130L 且保留关键交互与键盘语义', () => {
  const targets = [
    ['src/components/settings/SettingsPluginsTab.vue', 130, 'src/components/settings/SettingsPluginCard.vue', '<SettingsPluginCard'],
    ['src/components/schedule/ScheduleGrid.vue', 130, 'src/components/schedule/ScheduleGridItem.vue', '<ScheduleGridItem'],
    ['src/components/downloads/DownloadTaskRow.vue', 130, 'src/components/downloads/DownloadTaskRowActions.vue', '<DownloadTaskRowActions'],
    ['src/views/Login.vue', 130, 'src/components/LoginFormCard.vue', '<LoginFormCard'],
    ['src/components/SubscriptionReviewDialog.vue', 130, 'src/components/subscription/SubscriptionReviewList.vue', '<SubscriptionReviewList'],
  ]

  for (const [parentRel, maxLines, childRel, tag] of targets) {
    assert.ok(existsSync(join(webRoot, childRel)), `缺少拆分后的子组件: ${childRel}`)
    const lines = lineCount(parentRel)
    assert.ok(lines < maxLines, `${parentRel} 应 <${maxLines}L，当前 ${lines}L`)
    assert.ok(read(parentRel).includes(tag), `${parentRel} 应挂载 ${tag}`)
  }

  const gridItem = read('src/components/schedule/ScheduleGridItem.vue')
  assert.ok(gridItem.includes('role="button"'), 'ScheduleGridItem 应保留 role="button"')
  assert.ok(gridItem.includes('tabindex="0"'), 'ScheduleGridItem 应保留 tabindex="0"')
  assert.ok(gridItem.includes('@keydown.enter.prevent='), 'ScheduleGridItem 应保留 Enter 键盘事件')
  assert.ok(gridItem.includes('@keydown.space.prevent='), 'ScheduleGridItem 应保留 Space 键盘事件')
})

test('Phase 62A: 8 个目标业务文件及拆分产物彻底清零 DaisyUI 旧类', () => {
  const legacyToken = /^(?:btn(?:-(?:xs|sm|md|lg|ghost|primary|secondary|accent|outline|error|warning|info|success))?|modal(?:-(?:open|box|backdrop|action))?|badge(?:-(?:neutral|primary|secondary|accent|ghost|info|success|warning|error|xs|sm|md|lg))?|checkbox(?:-(?:xs|sm|md|lg|primary|secondary|accent|error|warning|info|success))?|radio(?:-(?:xs|sm|md|lg|primary|secondary|accent|error|warning|info|success))?|toggle(?:-(?:xs|sm|md|lg|primary|secondary|accent|error|warning|info|success))?|loading(?:-(?:spinner|dots|ring|ball|bars|infinity|xs|sm|md|lg))?|(?:focus:|hover:)?(?:bg|text|border|ring)-(?:base-[123]00|base-content|primary|secondary|accent|neutral|info|success|warning|error)(?:\/\d+)?)$/
  const cleaned = [
    'src/components/onboarding/OnboardingSourceSummaryStep.vue',
    'src/components/subscription/StalledCleanupModal.vue',
    'src/components/downloads/DownloadDeleteDialog.vue',
    'src/components/cloud115/Cloud115StrmAutoExportSection.vue',
    'src/views/Login.vue',
    'src/components/LoginFormCard.vue',
    'src/components/schedule/ScheduleDetailSubgroups.vue',
    'src/components/downloads/DownloadAddDialog.vue',
    'src/components/SubscriptionReviewDialog.vue',
    'src/components/subscription/SubscriptionReviewList.vue',
  ]

  for (const rel of cleaned) {
    const src = read(rel)
    for (const m of src.matchAll(/\bclass="([^"]*)"/g)) {
      const bad = m[1].split(/\s+/).filter(Boolean).find((tok) => legacyToken.test(tok))
      assert.equal(bad, undefined, `${rel} 不应再残留 DaisyUI 旧类: ${bad}`)
    }
  }
})

test('Phase 62A: useFocusTrap 落地与 5 个高频弹窗接入 + 12 个弹窗/抽屉 ARIA 补齐', () => {
  const trapPath = 'src/composables/useFocusTrap.ts'
  assert.ok(existsSync(join(webRoot, trapPath)), '缺少 useFocusTrap.ts')
  const trapSrc = read(trapPath)
  assert.ok(trapSrc.includes("e.key === 'Escape'"), 'useFocusTrap 应支持 Escape 关闭回调')
  assert.ok(trapSrc.includes("e.key !== 'Tab'"), 'useFocusTrap 应支持 Tab/Shift+Tab 循环聚焦')
  assert.ok(trapSrc.includes('previousFocused'), 'useFocusTrap 应支持关闭后还原焦点')

  const trappedModals = [
    'src/components/v2/CommandPalette.vue',
    'src/components/AlertCenterDrawer.vue',
    'src/components/v2/ThemeStudioDrawer.vue',
    'src/components/SubscriptionReviewDialog.vue',
    'src/components/OnboardingModal.vue',
  ]
  for (const rel of trappedModals) {
    const src = read(rel)
    assert.ok(src.includes('useFocusTrap('), `${rel} 应接入 useFocusTrap`)
  }

  const dialogFiles = [
    ...trappedModals,
    'src/components/subscription/SubscriptionsAiDrawer.vue',
    'src/components/v2/LayoutMobileDrawer.vue',
    'src/components/v2/RuleRawJsonDrawer.vue',
    'src/components/subscription/StalledCleanupModal.vue',
    'src/components/downloads/DownloadDeleteDialog.vue',
    'src/components/downloads/DownloadAddDialog.vue',
    'src/components/subscription/SubscriptionEditModal.vue',
  ]
  for (const rel of dialogFiles) {
    const src = read(rel)
    assert.ok(src.includes('role="dialog"'), `${rel} 应包含 role="dialog"`)
    assert.ok(src.includes('aria-modal="true"'), `${rel} 应包含 aria-modal="true"`)
    assert.ok(
      src.includes('aria-labelledby=') || src.includes('aria-label=') || src.includes(':aria-label='),
      `${rel} 应包含 aria-labelledby 或 aria-label`
    )
  }
})

test('Phase 62A: Top 4 表单控件无障碍标签完整且 zh.ts / en.ts 100% 键对称', () => {
  const formFiles = [
    'src/components/SubscriptionEditForm.vue',
    'src/components/RemoteRelayTransferModeFields.vue',
    'src/components/subscription/SubscriptionFormFields.vue',
    'src/components/settings/SettingsAccountTab.vue',
    'src/components/settings/SettingsPasswordForm.vue',
  ]
  let labeledCount = 0
  for (const rel of formFiles) {
    const src = read(rel)
    const controls = src.match(/<(?:input|select|textarea)\b[^>]*>/g) || []
    for (const tag of controls) {
      assert.ok(
        tag.includes('id="') || tag.includes('aria-label=') || tag.includes(':aria-label='),
        `${rel} 表单控件缺少无障碍标签: ${tag}`
      )
      labeledCount++
    }
  }
  assert.ok(labeledCount >= 32, `Top 4 表单文件应至少覆盖 32 处带标签控件，当前 ${labeledCount}`)

  const zhEntries = collectLeafEntries(zh)
  const enEntries = collectLeafEntries(en)
  assert.deepEqual(zhEntries.map(([k]) => k), enEntries.map(([k]) => k), 'zh.ts 与 en.ts 键必须 100% 对称')
  for (const [k, v] of zhEntries) {
    assert.ok(typeof v !== 'string' || v.trim().length > 0, `zh.ts 存在空值: ${k}`)
  }
  for (const [k, v] of enEntries) {
    assert.ok(typeof v !== 'string' || v.trim().length > 0, `en.ts 存在空值: ${k}`)
  }
})
