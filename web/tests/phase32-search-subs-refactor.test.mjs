import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import ts from 'typescript'
import { runInNewContext } from 'node:vm'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')
const privateIPPattern = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/

function loadLocaleObject(rel) {
  const src = read(rel)
  const { outputText } = ts.transpileModule(src, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  })
  const exports = {}
  runInNewContext(outputText, { exports })
  return exports.default
}

function collectLeafKeys(obj, prefix = '', out = new Set()) {
  for (const [k, v] of Object.entries(obj || {})) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      collectLeafKeys(v, key, out)
    } else {
      out.add(key)
    }
  }
  return out
}

test('Phase 32A: Search.vue 与 Subscriptions.vue 瘦身达标且新增 composable/子组件映射完整', () => {
  const searchSrc = read('src/views/Search.vue')
  const searchLines = searchSrc.trimEnd().split('\n').length
  assert.ok(searchLines < 300, `Search.vue 应瘦身至 <300 行，当前 ${searchLines}`)

  const subsSrc = read('src/views/Subscriptions.vue') + '\n' + read('src/components/subscription/SubscriptionsContent.vue')
  const subsLines = subsSrc.trimEnd().split('\n').length
  assert.ok(subsLines < 320, `Subscriptions.vue 应瘦身至 <320 行，当前 ${subsLines}`)

  const requiredFiles = [
    'src/composables/useSearchEngine.ts',
    'src/composables/useSearchSubscribe.ts',
    'src/composables/useSubscriptionsData.ts',
    'src/components/subscription/SubscriptionsStatusBanners.vue',
    'src/components/subscription/SubscriptionsEmptyState.vue',
  ]
  for (const rel of requiredFiles) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少文件: ${rel}`)
    const content = read(rel)
    assert.equal(privateIPPattern.test(content), false, `${rel} 不得含私有 IP 字面量`)
  }

  const viewHelper = read('tests/view.mjs')
  for (const mod of [
    '../composables/useSearchEngine',
    '../composables/useSearchSubscribe',
    '../composables/useSubscriptionsData',
  ]) {
    assert.ok(viewHelper.includes(mod), `web/tests/view.mjs 应注册 ${mod}`)
  }

  // Search.vue 核心契约与 375px 适配
  for (const marker of [
    'useSearchEngine',
    'useSearchSubscribe',
    'data-testid="search-loading-skeleton"',
    'animate-pulse',
    'handleSearchModalKeydown',
    'searchSubgroupPromptMode.value = null',
    'closeGroups()',
    "window.addEventListener?.('focus', loadPluginTargets)",
    "window.removeEventListener?.('focus', loadPluginTargets)",
    "window.addEventListener?.('keydown', handleSearchModalKeydown)",
    "window.removeEventListener?.('keydown', handleSearchModalKeydown)",
    'min-h-[36px]',
    'flex-wrap',
  ]) {
    assert.ok(searchSrc.includes(marker), `Search.vue 必须保留 ${marker}`)
  }

  // Subscriptions.vue 核心契约与回收站加载骨架屏
  for (const marker of [
    'useSubscriptionsData',
    '<SubscriptionsStatusBanners',
    '<SubscriptionsEmptyState',
    'v-if="loading"',
    "filterType === 'recycle' && deletedLoading && deletedSubsCount === 0",
    'animate-pulse',
    'grid-cols-2',
  ]) {
    assert.ok(subsSrc.includes(marker), `Subscriptions.vue 必须保留 ${marker}`)
  }
})

test('Phase 32A: 重试按钮、375px 撤销栏、封面占位与零硬编码中文及 i18n 对称', () => {
  const bannersSrc = read('src/components/subscription/SubscriptionsStatusBanners.vue')
  assert.ok(bannersSrc.includes("emit('retry-load')"), 'SubscriptionsStatusBanners.vue 应包含 retry-load 重试按钮')
  assert.ok(
    bannersSrc.includes('flex-col sm:flex-row sm:items-center gap-2.5 sm:gap-4'),
    '底部撤销栏应具备 375px 响应式堆叠样式'
  )

  const sourceBarSrc = read('src/components/search/SearchSourceBar.vue')
  assert.ok(sourceBarSrc.includes('data-testid="search-retry-btn"'), 'SearchSourceBar.vue 错误条应包含重试按钮')
  assert.ok(sourceBarSrc.includes("search.error.retry"), 'SearchSourceBar.vue 重试按钮应使用 i18n 键')

  const listViewSrc = read('src/components/subscription/SubscriptionsListView.vue')
  const cardSrc = read('src/components/SubscriptionCard.vue')
  assert.ok(listViewSrc.includes('whitespace-nowrap shrink-0'), 'SubscriptionsListView stalled 徽标应防截断')
  assert.ok(cardSrc.includes('whitespace-nowrap shrink-0'), 'SubscriptionCard stalled 徽标应防截断')
  assert.equal(cardSrc.includes('暂无封面'), false, 'SubscriptionCard 不得在封面占位 SVG 中硬编码中文')

  for (const rel of [
    'src/views/Search.vue',
    'src/views/Subscriptions.vue',
    'src/components/subscription/SubscriptionsStatusBanners.vue',
    'src/components/subscription/SubscriptionsEmptyState.vue',
    'src/components/search/SearchSourceBar.vue',
  ]) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }

  const zhKeys = collectLeafKeys(loadLocaleObject('src/locales/zh.ts'))
  const enKeys = collectLeafKeys(loadLocaleObject('src/locales/en.ts'))
  const onlyZh = [...zhKeys].filter(k => !enKeys.has(k))
  const onlyEn = [...enKeys].filter(k => !zhKeys.has(k))
  assert.deepEqual(onlyZh, [], `zh.ts 存在 en.ts 缺失的键: ${onlyZh.join(', ')}`)
  assert.deepEqual(onlyEn, [], `en.ts 存在 zh.ts 缺失的键: ${onlyEn.join(', ')}`)
  assert.ok(zhKeys.has('subs.retry'), 'zh.ts 应包含 subs.retry')
  assert.ok(zhKeys.has('search.error.retry'), 'zh.ts 应包含 search.error.retry')
})
