import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

function leafKeys(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj || {})) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      out.push(...leafKeys(v, full))
    } else {
      out.push(full)
    }
  }
  return out.sort()
}

test('Phase 3 i18n 词条中英文完全对称且包含 cacheStats / changelog', () => {
  const zhKeys = leafKeys(zh)
  const enKeys = leafKeys(en)
  assert.deepEqual(zhKeys, enKeys, 'zh.ts 与 en.ts 叶子键集合必须完全一致')
  assert.ok(zhKeys.includes('cacheStats.title'))
  assert.ok(zhKeys.includes('cacheStats.layers.image_proxy'))
  assert.ok(zhKeys.includes('cacheStats.layers.schedule'))
  assert.ok(zhKeys.includes('cacheStats.layers.parser'))
  assert.ok(zhKeys.includes('changelog.gotIt'))
})

test('Phase 3 前端骨架屏、缓存命中率卡片与响应式/ESC 交互守卫', () => {
  const cacheCard = readFileSync(new URL('../src/components/v2/CacheStatsCard.vue', import.meta.url), 'utf8')
  assert.ok(cacheCard.includes("/system/cache-stats"), 'CacheStatsCard 应请求 /system/cache-stats')
  assert.ok(cacheCard.includes('data-testid="cache-stats-empty"'), 'CacheStatsCard 应包含空状态')
  assert.ok(cacheCard.includes('data-testid="cache-stats-error"'), 'CacheStatsCard 应包含错误状态')
  assert.ok(cacheCard.includes('animate-pulse'), 'CacheStatsCard 应包含骨架屏')

  const settings = readFileSync(new URL('../src/views/SettingsPage.vue', import.meta.url), 'utf8')
  assert.ok(settings.includes('<CacheStatsCard'), 'SettingsPage 应挂载 CacheStatsCard')

  const search = readFileSync(new URL('../src/views/Search.vue', import.meta.url), 'utf8')
  assert.ok(search.includes('data-testid="search-loading-skeleton"'), 'Search.vue 应包含搜索加载骨架屏')
  assert.ok(search.includes('animate-pulse'), 'Search.vue 骨架屏应使用 animate-pulse')

  const detail = readFileSync(new URL('../src/views/SubscriptionDetail.vue', import.meta.url), 'utf8')
  assert.ok(detail.includes('data-testid="subscription-detail-skeleton"'), 'SubscriptionDetail.vue 应包含详情骨架屏')
  assert.ok(detail.includes('animate-pulse'), 'SubscriptionDetail.vue 骨架屏应使用 animate-pulse')

  const changelog = readFileSync(new URL('../src/components/ChangelogModal.vue', import.meta.url), 'utf8')
  assert.ok(changelog.includes("t('changelog.gotIt')"), 'ChangelogModal 应使用 i18n 词条替代硬编码中文')
  assert.ok(changelog.includes("e.key === 'Escape'"), 'ChangelogModal 应支持 ESC 关闭')
  assert.ok(!changelog.includes('我知道了 (GOT IT)'), 'ChangelogModal 不应残留硬编码中文按钮')

  const layout = readFileSync(new URL('../src/views/Layout.vue', import.meta.url), 'utf8') + '\n' + readFileSync(new URL('../src/components/v2/LayoutFloatingOverlays.vue', import.meta.url), 'utf8')
  assert.ok(layout.includes('w-[calc(100vw-2rem)] sm:w-auto sm:min-w-[260px]'), 'Layout.vue Toast 应支持窄屏自适应')
})
