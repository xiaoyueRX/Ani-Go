import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const lineCount = rel => read(rel).trimEnd().split('\n').length
const stripHtmlComments = s => s.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = s => /[\u4e00-\u9fff]/.test(s)

function collectLeafKeys(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...collectLeafKeys(v, p))
    else out.push(p)
  }
  return out.sort()
}

test('Phase 57: 5 大组件拆解均 <=165L 且子组件已创建挂载', () => {
  const splits = [
    ['src/views/SubscriptionDetail.vue', 'src/components/subscription/SubscriptionDetailStatusBar.vue', '<SubscriptionDetailStatusBar'],
    ['src/views/Subscriptions.vue', 'src/components/subscription/SubscriptionsContent.vue', '<SubscriptionsContent'],
    ['src/components/search/SearchResultList.vue', 'src/components/search/SearchFilterToolbar.vue', '<SearchFilterToolbar'],
    ['src/components/SubscriptionReviewDialog.vue', 'src/components/subscription/SubscriptionReviewRowCard.vue', '<SubscriptionReviewRowCard'],
    ['src/components/SubscriptionEditForm.vue', 'src/components/subscription/SubscriptionEditToggleCards.vue', '<SubscriptionEditToggleCards'],
  ]

  for (const [parent, child, tag] of splits) {
    assert.ok(existsSync(new URL('../' + child, import.meta.url)), `缺少拆分后的子组件 ${child}`)
    const parentLines = lineCount(parent)
    assert.ok(parentLines <= 165, `${parent} 应 <=165L，当前 ${parentLines}L`)
    assert.ok(read(parent).includes(tag), `${parent} 应挂载 ${tag}`)
  }

  // 关键 data-testid 零丢失
  assert.ok(read('src/views/SubscriptionDetail.vue').includes('data-testid="subscription-detail-skeleton"'))
  assert.ok(read('src/components/subscription/SubscriptionsContent.vue').includes('data-testid="recycle-loading-skeleton"'))
  assert.ok(read('src/components/search/SearchFilterToolbar.vue').includes('data-testid="search-filter-toolbar"'))
  assert.ok(read('src/components/search/SearchResultList.vue').includes('data-testid="search-batch-bar"'))
  assert.ok(read('src/components/search/SearchResultList.vue').includes('data-testid="search-filter-empty"'))
})

test('Phase 57: 纯图标按钮 a11y aria-label 补齐与 LayoutMobileDrawer 375px 修复', () => {
  const banner = read('src/components/schedule/ScheduleStatusBanners.vue')
  assert.equal((banner.match(/:aria-label="\$t\('common\.close'\)"/g) || []).length, 3, 'ScheduleStatusBanners 应有 3 处关闭 aria-label')

  const settings = read('src/views/SettingsPage.vue') + '\n' + read('src/components/settings/SettingsHeaderBanners.vue')
  assert.equal((settings.match(/:aria-label="\$t\('common\.close'\)"/g) || []).length, 2, 'SettingsPage 应有 2 处关闭 aria-label')

  const subsBanners = read('src/components/subscription/SubscriptionsStatusBanners.vue')
  assert.equal((subsBanners.match(/:aria-label="\$t\('common\.close'\)"/g) || []).length, 2, 'SubscriptionsStatusBanners 应有 2 处关闭 aria-label')

  const relayPanel = read('src/components/RemoteRelayPanel.vue')
  assert.equal((relayPanel.match(/:aria-label="\$t\('common\.close'\)"/g) || []).length, 2, 'RemoteRelayPanel 应有 2 处关闭 aria-label')

  const relayMode = read('src/components/RemoteRelayTransferModeFields.vue')
  assert.equal((relayMode.match(/:aria-label="\$t\('settings\.syncCleanup\.toggleTokenVisibility'\)"/g) || []).length, 2, 'RemoteRelayTransferModeFields 应有 2 处密码可见性 aria-label')

  const relayResult = read('src/components/RemoteRelayTestResultCard.vue')
  assert.equal((relayResult.match(/:aria-label="\$t\('common\.close'\)"/g) || []).length, 2, 'RemoteRelayTestResultCard 应有 2 处关闭 aria-label')

  const drawer = read('src/components/v2/LayoutMobileDrawer.vue')
  assert.ok(drawer.includes('grid-cols-2 sm:grid-cols-4'), 'LayoutMobileDrawer 应使用 grid-cols-2 sm:grid-cols-4 适配 375px')
  assert.doesNotMatch(drawer, /<div[^>]+@click="emit\('close'\)"/, 'LayoutMobileDrawer 遮罩层不应使用 div @click')
  assert.match(drawer, /<button[^>]+@click="emit\('close'\)"/, 'LayoutMobileDrawer 遮罩层应使用语义 button')
})

test('Phase 57: Onboarding 步骤与 ReviewDialog 清除 DaisyUI 旧类且 zh/en 对称无硬编码中文', () => {
  const storage = read('src/components/onboarding/OnboardingStorageStep.vue')
  const dl = read('src/components/onboarding/OnboardingDownloaderStep.vue')
  const legacyPattern = /\b(?:text-base-content|bg-base-200|border-base-200|radio-primary|hover:btn-primary|text-success|text-error|bg-primary|border-primary|bg-secondary|text-secondary)\b/

  assert.equal(legacyPattern.test(storage), false, 'OnboardingStorageStep 不应残留 DaisyUI 旧类')
  assert.equal(legacyPattern.test(dl), false, 'OnboardingDownloaderStep 不应残留 DaisyUI 旧类')

  const newChildren = [
    'src/components/subscription/SubscriptionDetailStatusBar.vue',
    'src/components/subscription/SubscriptionsContent.vue',
    'src/components/search/SearchFilterToolbar.vue',
    'src/components/subscription/SubscriptionReviewRowCard.vue',
    'src/components/subscription/SubscriptionEditToggleCards.vue',
  ]
  for (const rel of newChildren) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }

  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
