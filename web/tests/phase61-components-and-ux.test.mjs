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

test('Phase 61A: Top 5 大组件均拆分至目标行数并保留关键 data-testid', () => {
  const targets = [
    ['src/views/Layout.vue', 140, 'src/components/v2/LayoutFloatingOverlays.vue', '<LayoutFloatingOverlays'],
    ['src/components/search/SearchGroupModal.vue', 130, 'src/components/search/SearchGroupModalList.vue', '<SearchGroupModalList'],
    ['src/components/RemoteRelayTransferForm.vue', 125, 'src/components/RemoteRelayNodeFields.vue', '<RemoteRelayNodeFields'],
    ['src/components/schedule/ScheduleDetailModal.vue', 130, 'src/components/schedule/ScheduleDetailPoster.vue', '<ScheduleDetailPoster'],
    ['src/views/Downloads.vue', 130, 'src/components/downloads/DownloadsDialogs.vue', '<DownloadsDialogs'],
  ]

  for (const [parentRel, maxLines, childRel, tag] of targets) {
    assert.ok(existsSync(join(webRoot, childRel)), `缺少拆分后的子组件: ${childRel}`)
    const lines = lineCount(parentRel)
    assert.ok(lines < maxLines, `${parentRel} 应 <${maxLines}L，当前 ${lines}L`)
    assert.ok(read(parentRel).includes(tag), `${parentRel} 应挂载 ${tag}`)
  }

  assert.ok(read('src/views/Layout.vue').includes('data-testid="layout-floating-stack"'), 'Layout.vue 必须保留 layout-floating-stack')
  assert.ok(read('src/components/schedule/ScheduleDetailModal.vue').includes('data-testid="schedule-detail-skeleton"'), 'ScheduleDetailModal.vue 必须保留 schedule-detail-skeleton')
})

test('Phase 61A: 8 个目标业务文件及拆分产物彻底清零 DaisyUI 旧类', () => {
  const legacyToken = /^(?:btn(?:-(?:xs|sm|md|lg|ghost|primary|secondary|accent|outline|error|warning|info|success))?|modal(?:-(?:open|box|backdrop|action))?|badge(?:-(?:neutral|primary|secondary|accent|ghost|info|success|warning|error|xs|sm|md|lg))?|checkbox(?:-(?:xs|sm|md|lg|primary|secondary|accent|error|warning|info|success))?|toggle(?:-(?:xs|sm|md|lg|primary|secondary|accent|error|warning|info|success))?|loading(?:-(?:spinner|dots|ring|ball|bars|infinity|xs|sm|md|lg))?|(?:focus:|hover:)?(?:bg|text|border|ring)-(?:base-[123]00|base-content|primary|secondary|accent|neutral|info|success|warning|error)(?:\/\d+)?)$/
  const cleaned = [
    'src/components/SeedCleanupSection.vue',
    'src/components/search/SearchGroupModal.vue',
    'src/components/search/SearchGroupModalList.vue',
    'src/components/settings/PluginImportModal.vue',
    'src/components/QBOrphanCleanupModal.vue',
    'src/components/notification/NotificationChannelFields.vue',
    'src/components/PluginPanelActionList.vue',
    'src/components/RemoteRelayTransferForm.vue',
    'src/components/RemoteRelayNodeFields.vue',
    'src/components/onboarding/OnboardingSecurityStep.vue',
  ]

  for (const rel of cleaned) {
    const src = read(rel)
    for (const m of src.matchAll(/\bclass="([^"]*)"/g)) {
      const bad = m[1].split(/\s+/).filter(Boolean).find((tok) => legacyToken.test(tok))
      assert.equal(bad, undefined, `${rel} 不应再残留 DaisyUI 旧类: ${bad}`)
    }
  }
})

test('Phase 61A: 表单控件无障碍标签与 4 个弹窗语义/Escape/初始聚焦完整', () => {
  const formFiles = [
    'src/components/RemoteRelayTransferForm.vue',
    'src/components/RemoteRelayNodeFields.vue',
    'src/components/notification/NotificationChannelFields.vue',
    'src/components/SeedCleanupSection.vue',
    'src/components/settings/PluginImportModal.vue',
  ]
  let labeledCount = 0
  for (const rel of formFiles) {
    const src = read(rel)
    const controls = src.match(/<(?:input|select|textarea)\b[^>]*>/g) || []
    for (const tag of controls) {
      if (tag.includes('type="checkbox"') && !tag.includes('aria-label')) continue
      assert.ok(
        tag.includes('aria-label=') || tag.includes(':aria-label=') || tag.includes('id="'),
        `${rel} 表单控件缺少无障碍标签: ${tag}`
      )
      labeledCount++
    }
  }
  assert.ok(labeledCount >= 32, `应至少覆盖 32 处表单控件无障碍标签，当前 ${labeledCount}`)

  const modalFiles = [
    'src/components/search/SearchGroupModal.vue',
    'src/components/schedule/ScheduleDetailModal.vue',
    'src/components/settings/PluginImportModal.vue',
    'src/components/QBOrphanCleanupModal.vue',
  ]
  for (const rel of modalFiles) {
    const src = read(rel)
    assert.ok(src.includes('role="dialog"'), `${rel} 应包含 role="dialog"`)
    assert.ok(src.includes('aria-modal="true"'), `${rel} 应包含 aria-modal="true"`)
    assert.ok(src.includes("'Escape'") || src.includes("onEscape"), `${rel} 应处理 Escape 关闭`)
    assert.ok(src.includes('.focus()') || src.includes('useFocusTrap'), `${rel} 应在打开时执行初始聚焦`)
  }
})

test('Phase 61A: zh.ts 与 en.ts 100% 键对称且 0 空值', () => {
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
