import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const read = (rel) => readFileSync(new URL(`../${rel}`, import.meta.url), 'utf8')

test('Phase 12: Schedule.vue 五处硬编码中文清零且 zh/en 词条对称', () => {
  const schedule = read('src/views/Schedule.vue')
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')

  for (const banned of [
    '蜜柑计划 (mikanani.me) 当前网络不可达',
    '批量订阅最多 ${MAX_BATCH_SUBSCRIBE} 部',
    "'批量订阅失败'",
    '切至 Bangumi 每日放送',
    '显示全周番剧',
  ]) {
    assert.ok(!schedule.includes(banned), `Schedule.vue 不应再包含硬编码文案: ${banned}`)
  }

  for (const key of [
    'showFullWeek',
    'fallbackMikanToBangumi',
    'useBangumiSource',
    'batchMaxLimit',
    'batchFailed',
  ]) {
    assert.ok(zh.includes(`${key}:`), `zh.ts 缺少 schedule.${key}`)
    assert.ok(en.includes(`${key}:`), `en.ts 缺少 schedule.${key}`)
  }
})

test('Phase 12: QBHealthPanel 拆分、375px 摘要网格、Escape 与 Subscriptions 骨架屏统一', () => {
  const qb = read('src/components/QBHealthPanel.vue')
  const section = read('src/components/QBOrphanSection.vue')
  const modal = read('src/components/QBOrphanCleanupModal.vue') + '\n' + read('src/components/qb/QBOrphanPreviewLists.vue')
  const subs = read('src/views/Subscriptions.vue') + '\n' + read('src/components/subscription/SubscriptionsContent.vue')
  const useTheme = read('src/composables/useTheme.ts')

  assert.ok(qb.includes('QBOrphanSection'), 'QBHealthPanel 应挂载 QBOrphanSection')
  assert.ok(qb.includes('QBOrphanCleanupModal'), 'QBHealthPanel 应挂载 QBOrphanCleanupModal')
  assert.ok(qb.includes('scanOrphans'), 'QBHealthPanel 应保留 scanOrphans 暴露')
  assert.ok(section.includes("downloads.orphans.title"), 'QBOrphanSection 应渲染孤儿清单标题')
  assert.ok(modal.includes('grid-cols-1 sm:grid-cols-3'), '清理弹窗摘要网格应适配 375px')
  assert.ok(modal.includes('max-h-[90dvh] overflow-y-auto'), '清理弹窗应限制 max-h-[90dvh] overflow-y-auto')
  assert.ok(modal.includes("e.key === 'Escape' && props.open && !props.cleanupExecuting"), '清理弹窗执行中应禁用 Escape 关闭')
  assert.match(subs, /<div v-if="loading"[^>]*animate-pulse[\s\S]*?<div v-for="i in 12"[^>]*animate-pulse/, 'Subscriptions 加载骨架应统一 animate-pulse')
  assert.ok(useTheme.includes("export * from './themePresets'"), 'useTheme.ts 应再导出 themePresets')
  assert.ok(useTheme.includes("export * from './themeValidator'"), 'useTheme.ts 应再导出 themeValidator')
})
