import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { computed, ref } from 'vue'
import ts from 'typescript'
import { parse } from 'vue/compiler-sfc'

const require = createRequire(import.meta.url)
const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')

function loadTranspiledTs(relPath, mocks = {}, globals = {}) {
  const code = read(relPath)
  const { outputText } = ts.transpileModule(code, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      esModuleInterop: true,
    },
  })
  const modExports = {}
  const customRequire = (spec) => {
    if (Object.prototype.hasOwnProperty.call(mocks, spec)) return mocks[spec]
    return require(spec)
  }
  runInNewContext(outputText, {
    exports: modExports,
    module: { exports: modExports },
    require: customRequire,
    console,
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    URL,
    AbortController,
    ...globals,
  })
  return modExports
}

test('Phase 86A #1: useSettingsCore 在 compiled 为 null 或缺失时重置 customRegexCompiled 为空数组', () => {
  const src = read('src/composables/useSettingsCore.ts')
  const matches = src.match(/customRegexCompiled\.value\s*=\s*Array\.isArray\(data\?\.compiled\)\s*\?\s*data\.compiled\s*:\s*\[\]/g) || []
  assert.equal(matches.length, 2, 'fetchCustomRegex 与 saveCustomRegex 均应在 compiled 非数组时重置为空数组')
})

test('Phase 86A #2: useCloud115Strm 区分 409 插件未启用引导提示与真实后端错误透传', async () => {
  let nextGet
  let nextPut
  const requestMock = {
    get: async (...args) => nextGet(...args),
    put: async (...args) => nextPut(...args),
    post: async () => ({ data: {} }),
  }
  const { useCloud115Strm } = loadTranspiledTs('src/composables/useCloud115Strm.ts', {
    '../utils/request': { __esModule: true, default: requestMock },
  })

  const strm = useCloud115Strm({
    isCloud115: computed(() => true),
    busy: ref(false),
    t: (key) => key,
  })

  // 1) 409 Conflict -> guided hint, NOT red error
  nextGet = async () => {
    const err = new Error('Conflict')
    err.isAxiosError = true
    err.response = { status: 409, data: { error: '请先启用 115 云下载插件' } }
    throw err
  }
  await strm.loadStrmConfig()
  assert.equal(strm.strmConflictHint.value, '请先启用 115 云下载插件')
  assert.equal(strm.strmError.value, '')
  assert.equal(strm.strmLoaded.value, false)

  // 2) 409 Conflict without message -> i18n fallback hint
  nextGet = async () => {
    const err = new Error('Conflict')
    err.isAxiosError = true
    err.response = { status: 409, data: {} }
    throw err
  }
  await strm.loadStrmConfig()
  assert.equal(strm.strmConflictHint.value, 'settings.cloud115.strmPluginDisabledHint')
  assert.equal(strm.strmError.value, '')

  // 3) 500 error with backend error message -> pass through response.data.error
  nextGet = async () => {
    const err = new Error('Server Error')
    err.isAxiosError = true
    err.response = { status: 500, data: { error: '磁盘配置不可读' } }
    throw err
  }
  await strm.loadStrmConfig()
  assert.equal(strm.strmConflictHint.value, '')
  assert.equal(strm.strmError.value, '磁盘配置不可读')

  // 4) Network error without response -> generic i18n fallback
  nextGet = async () => {
    throw new Error('Network down')
  }
  await strm.loadStrmConfig()
  assert.equal(strm.strmConflictHint.value, '')
  assert.equal(strm.strmError.value, 'settings.cloud115.strmLoadFailed')

  // 5) saveStrmConfig on 409 also sets guided hint instead of swallowing as error
  nextPut = async () => {
    const err = new Error('Conflict')
    err.isAxiosError = true
    err.response = { status: 409, data: { error: '115 云下载插件未就绪' } }
    throw err
  }
  await strm.saveStrmConfig()
  assert.equal(strm.strmConflictHint.value, '115 云下载插件未就绪')
  assert.equal(strm.strmError.value, '')
})

test('Phase 86A #3: Cloud115StrmConfigCard 渲染 409 引导卡片且 zh/en i18n key 严格对齐', () => {
  const cardSrc = read('src/components/Cloud115StrmConfigCard.vue')
  const { descriptor } = parse(cardSrc)
  const template = descriptor.template?.content ?? ''
  assert.match(template, /data-testid="cloud115-strm-conflict-hint"/)
  assert.match(template, /settings\.cloud115\.strmEnablePluginGuide/)

  const panelSrc = read('src/components/PluginPanel.vue')
  assert.match(panelSrc, /:conflict-hint="strmConflictHint"/)

  const zhSrc = read('src/locales/zh.ts')
  const enSrc = read('src/locales/en.ts')
  for (const key of ['strmPluginDisabledHint', 'strmEnablePluginGuide']) {
    assert.match(zhSrc, new RegExp(`\\b${key}\\s*:`), `zh.ts 缺少 ${key}`)
    assert.match(enSrc, new RegExp(`\\b${key}\\s*:`), `en.ts 缺少 ${key}`)
  }
})
