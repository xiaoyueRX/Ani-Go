import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import ts from 'typescript'
import { runInNewContext } from 'node:vm'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')
const lineCount = src => src.trimEnd().split('\n').length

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
    if (v && typeof v === 'object' && !Array.isArray(v)) collectLeafKeys(v, key, out)
    else out.add(key)
  }
  return out
}

test('Phase 54A: MediaSyncSection 拆分行数达标且子组件挂载完整', () => {
  for (const rel of [
    'src/components/MediaSyncAdapterFields.vue',
    'src/components/MediaSyncResultBanners.vue',
  ]) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
  }

  const section = read('src/components/MediaSyncSection.vue')
  const fields = read('src/components/MediaSyncAdapterFields.vue')
  const banners = read('src/components/MediaSyncResultBanners.vue')

  assert.ok(lineCount(section) <= 125, `MediaSyncSection.vue 应 <=125 行，当前 ${lineCount(section)}`)
  assert.ok(lineCount(fields) <= 100, `MediaSyncAdapterFields.vue 应 <=100 行，当前 ${lineCount(fields)}`)
  assert.ok(lineCount(banners) <= 55, `MediaSyncResultBanners.vue 应 <=55 行，当前 ${lineCount(banners)}`)

  assert.ok(section.includes('<MediaSyncAdapterFields'))
  assert.ok(section.includes('<MediaSyncResultBanners'))
  assert.ok(fields.includes("syncForm.adapter !== 'disabled'"))
  assert.ok(fields.includes("syncForm.sqlite_path"))
  assert.ok(banners.includes('connectionTestResult'))
  assert.ok(banners.includes('lastSyncReport'))
})

test('Phase 54A: SubscriptionCard 拆分行数达标且保留 useSubscriptionCover 与契约', () => {
  const posterRel = 'src/components/subscription/SubscriptionCardPoster.vue'
  assert.ok(existsSync(new URL('../' + posterRel, import.meta.url)), `缺少子组件 ${posterRel}`)

  const card = read('src/components/SubscriptionCard.vue')
  const poster = read(posterRel)

  assert.ok(lineCount(card) <= 135, `SubscriptionCard.vue 应 <=135 行，当前 ${lineCount(card)}`)
  assert.ok(lineCount(poster) <= 105, `SubscriptionCardPoster.vue 应 <=105 行，当前 ${lineCount(poster)}`)

  assert.ok(card.includes('useSubscriptionCover'))
  assert.ok(card.includes('<SubscriptionCardPoster'))
  assert.ok(card.includes('whitespace-nowrap shrink-0'))
  assert.ok(poster.includes('<slot name="badges"'))
  assert.ok(poster.includes('aspect-[2/3]'))
})

test('Phase 54A: 表单统一为 v2-input、移动端 a11y、零硬编码中文与 i18n 对称', () => {
  const review = read('src/components/SubscriptionReviewDialog.vue') + '\n' + read('src/components/subscription/SubscriptionReviewRowCard.vue')
  const preset = read('src/components/cloud115/Cloud115StrmPresetFields.vue')
  const autoExp = read('src/components/cloud115/Cloud115StrmAutoExportSection.vue')
  const layout = read('src/views/Layout.vue') + '\n' + read('src/components/v2/LayoutMobileHeader.vue')
  const searchBar = read('src/components/search/SearchSourceBar.vue')

  for (const [name, src] of [
    ['SubscriptionReviewDialog.vue', review],
    ['Cloud115StrmPresetFields.vue', preset],
    ['Cloud115StrmAutoExportSection.vue', autoExp],
  ]) {
    assert.equal(/input-bordered|select-bordered/.test(src), false, `${name} 不应残留 input-bordered/select-bordered`)
    assert.ok(src.includes('v2-input'), `${name} 应使用 v2-input`)
  }
  assert.ok(review.includes('grid-cols-1 sm:grid-cols-2'))
  assert.ok(layout.includes(':aria-expanded="isUserMenuOpen"'))
  assert.ok(layout.includes(":aria-label=\"username || 'admin'\""))
  assert.ok(searchBar.includes(":aria-label=\"$t('common.close')\""))

  for (const rel of [
    'src/components/MediaSyncSection.vue',
    'src/components/MediaSyncAdapterFields.vue',
    'src/components/MediaSyncResultBanners.vue',
    'src/components/SubscriptionCard.vue',
    'src/components/subscription/SubscriptionCardPoster.vue',
    'src/components/SubscriptionReviewDialog.vue',
    'src/components/cloud115/Cloud115StrmPresetFields.vue',
    'src/components/cloud115/Cloud115StrmAutoExportSection.vue',
  ]) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }

  const zhKeys = collectLeafKeys(loadLocaleObject('src/locales/zh.ts'))
  const enKeys = collectLeafKeys(loadLocaleObject('src/locales/en.ts'))
  assert.deepEqual([...zhKeys].filter(k => !enKeys.has(k)), [])
  assert.deepEqual([...enKeys].filter(k => !zhKeys.has(k)), [])
})
