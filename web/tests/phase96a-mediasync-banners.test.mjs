import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import ts from 'typescript'
import { runInNewContext } from 'node:vm'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')

function loadLocaleObject(rel) {
  const src = read(rel)
  const { outputText } = ts.transpileModule(src, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  })
  const exports = {}
  runInNewContext(outputText, { exports })
  return exports.default
}

test('Phase 96A: MediaSyncResultBanners 渲染 warnings 与 errors 且满足响应式与 i18n 对称', () => {
  const banners = read('src/components/MediaSyncResultBanners.vue')
  const lineCount = banners.trimEnd().split('\n').length
  assert.ok(lineCount <= 55, `MediaSyncResultBanners.vue 应 <=55 行，当前 ${lineCount}`)
  assert.ok(banners.includes('lastSyncReport.warnings?.length'))
  assert.ok(banners.includes('lastSyncReport.errors?.length'))
  assert.ok(banners.includes('settings.syncCleanup.lastSyncWarnings'))
  assert.ok(banners.includes('settings.syncCleanup.lastSyncErrors'))
  assert.ok(banners.includes('break-words'))
  assert.ok(banners.includes('min-w-0'))

  const tpl = parse(banners).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(tpl)), false, 'MediaSyncResultBanners.vue 模板不得含硬编码中文')

  const zh = loadLocaleObject('src/locales/zh.ts')
  const en = loadLocaleObject('src/locales/en.ts')
  assert.ok(zh.settings.syncCleanup.lastSyncWarnings)
  assert.ok(en.settings.syncCleanup.lastSyncWarnings)
  assert.ok(zh.settings.syncCleanup.lastSyncErrors)
  assert.ok(en.settings.syncCleanup.lastSyncErrors)
})
