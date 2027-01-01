import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { ref } from 'vue'
import ts from 'typescript'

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
    if (spec === './useAuth') return { useAuth: () => ({ setToken() {}, logout() {} }) }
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
    Blob,
    URL,
    AbortController,
    ...globals,
  })
  return modExports
}

function createCore(mockRequest, toasts = []) {
  const { useSettingsCore } = loadTranspiledTs(
    'src/composables/useSettingsCore.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/setupDownloader': { downloaderForms: () => ({}), downloaderProbe: () => ({}) },
      './useVersion': {
        currentVersion: ref('1.0.0'),
        useVersion: () => ({
          latestVersion: ref('1.0.0'),
          hasNewVersion: ref(false),
          checkGitHubUpdate: async () => null,
          updating: ref(false),
          triggerUpdate: async () => {},
          canSelfUpdate: ref(false),
        }),
      },
    },
    {
      localStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
      window: { showToast(msg, type) { toasts.push({ msg, type }) }, dispatchEvent() {} },
    },
  )
  const settings = ref({})
  const activeTab = ref('mikan')
  const core = useSettingsCore({
    t: (k, p) => p ? `${k}:${JSON.stringify(p)}` : k,
    router: { push: () => {} },
    settings,
    activeTab,
    isPluginActive: () => false,
    defaultMediaPaths: { anime: './anime', movie: './movie' },
  })
  return { core, settings, activeTab }
}

test('Phase 74B #1: saveCustomRegex 拦截后端错误与 400 非法槽位，失败不置 customRegexSaved', async () => {
  const toasts = []
  let mode = 'reload_400'
  const mockRequest = {
    async put() {
      if (mode === 'put_err') return { data: { success: false, error: 'bad regex slot', invalid_slots: ['custom_regex_2'] } }
      return { data: { ok: true } }
    },
    async post(url) {
      assert.equal(url, '/settings/custom-regex/reload')
      if (mode === 'reload_400') {
        throw { response: { status: 400, data: { error: 'invalid regex', invalid_slots: ['custom_regex_0'] } } }
      }
      if (mode === 'reload_200_err') {
        return { data: { error: 'compile failed on slot 1' } }
      }
      return { data: { compiled: ['^test$'] } }
    },
  }

  const { core } = createCore(mockRequest, toasts)
  core.customRegexList.value[0] = '[invalid('

  await core.saveCustomRegex()
  assert.equal(core.customRegexSaved.value, false)
  assert.equal(core.error.value, 'invalid regex (custom_regex_0)')
  assert.equal(toasts.at(-1).type, 'error')

  toasts.length = 0
  core.customRegexList.value[2] = '(abc'
  mode = 'put_err'
  await core.saveCustomRegex()
  assert.equal(core.customRegexSaved.value, false)
  assert.equal(core.error.value, 'bad regex slot (custom_regex_2)')
  assert.equal(toasts.at(-1).type, 'error')

  toasts.length = 0
  mode = 'reload_200_err'
  await core.saveCustomRegex()
  assert.equal(core.customRegexSaved.value, false)
  assert.equal(core.error.value, 'compile failed on slot 1')
  assert.equal(toasts.at(-1).type, 'error')

  mode = 'ok'
  await core.saveCustomRegex()
  assert.equal(core.customRegexSaved.value, true)
  assert.equal(core.error.value, '')
  assert.deepEqual(core.customRegexCompiled.value, ['^test$'])
})

test('Phase 74B #2: mirrorResults/selectedMirror 按 mikan/bangumi 分桶隔离，selectMirror 同步 savedSettings', async () => {
  const toasts = []
  const putCalls = []
  const mockRequest = {
    async post(url, payload) {
      if (url === '/mikan/test-mirrors') return { data: [{ domain: 'mikan.a', latency_ms: 12, ok: true }] }
      if (url === '/bgm/test-mirrors') return { data: [{ domain: 'bgm.b', latency_ms: 34, ok: true }] }
      if (url === '/mikan/select-mirror' || url === '/bgm/select-mirror') return { data: { domain: payload.domain } }
      return { data: {} }
    },
    async put(url, body) {
      putCalls.push({ url, body })
      return { data: { ok: true } }
    },
    async get() {
      return { data: { MIKAN_DOMAIN: 'mikan.old', BGMTV_DOMAIN: 'bgm.old' } }
    },
  }

  const { core, settings, activeTab } = createCore(mockRequest, toasts)
  await core.fetchSettings()

  activeTab.value = 'mikan'
  await core.testMirrors()
  await core.selectMirror('mikan.a')
  assert.equal(core.mirrorResults.value[0].domain, 'mikan.a')
  assert.equal(core.selectedMirror.value, 'mikan.a')
  assert.equal(settings.value.MIKAN_DOMAIN, 'mikan.a')

  activeTab.value = 'bangumi'
  assert.deepEqual([...core.mirrorResults.value], [])
  assert.equal(core.selectedMirror.value, '')
  core.syncSelectedMirror('bangumi')
  assert.equal(core.selectedMirror.value, 'bgm.old')

  await core.testMirrors()
  await core.selectMirror('bgm.b')
  assert.equal(core.mirrorResults.value[0].domain, 'bgm.b')
  assert.equal(core.selectedMirror.value, 'bgm.b')
  assert.equal(settings.value.BGMTV_DOMAIN, 'bgm.b')

  // savedSettings synced => saveAll should not send MIKAN_DOMAIN or BGMTV_DOMAIN as dirty fields
  await core.saveAll()
  assert.equal(putCalls.length, 0)

  activeTab.value = 'mikan'
  assert.equal(core.mirrorResults.value[0].domain, 'mikan.a')
  assert.equal(core.selectedMirror.value, 'mikan.a')
})

test('Phase 74B #3: parseSourceWarnings 兼容无头/JSON/URL编码/异常格式，搜索正常展示降级提示', async () => {
  const mockRequest = {
    async get(url) {
      if (url === '/search') {
        return {
          data: [{ title: 'Frieren 01', magnet: 'magnet:?xt=urn:btih:abc', source: 'Mikan' }],
          headers: {
            'x-source-warnings': encodeURIComponent(JSON.stringify(['Nyaa: timeout', { source: 'ACG.RIP', reason: 'cooldown' }])),
          },
        }
      }
      return { data: {} }
    },
  }
  const { parseSourceWarnings, useSearchEngine } = loadTranspiledTs(
    'src/composables/useSearchEngine.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
    },
    {
      localStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
    },
  )

  assert.deepEqual([...parseSourceWarnings(undefined)], [])
  assert.deepEqual([...parseSourceWarnings({})], [])
  assert.deepEqual([...parseSourceWarnings({ 'X-Source-Warnings': '["Nyaa: 502"]' })], ['Nyaa: 502'])
  assert.deepEqual(
    [...parseSourceWarnings({ 'x-source-warnings': encodeURIComponent('["Nyaa: cooldown"]') })],
    ['Nyaa: cooldown'],
  )
  assert.deepEqual([...parseSourceWarnings({ 'x-source-warnings': '{invalid-json' })], [])

  const engine = useSearchEngine({
    t: (k) => k,
    locale: ref('zh'),
    batchProcessing: ref(false),
    exitBatchMode: () => {},
    focusSearchInput: () => {},
  })
  engine.query.value = 'Frieren'
  await engine.handleSearch()
  assert.equal(engine.results.value.length, 1)
  assert.deepEqual([...engine.sourceWarnings.value], ['Nyaa: timeout', 'ACG.RIP: cooldown'])

  engine.clearQuery()
  assert.deepEqual([...engine.sourceWarnings.value], [])

  const barSrc = read('src/components/search/SearchSourceBar.vue')
  const viewSrc = read('src/views/Search.vue')
  assert.match(barSrc, /search-source-warnings/)
  assert.match(barSrc, /search\.sourceDegraded/)
  assert.match(viewSrc, /:source-warnings="sourceWarnings"/)
})

test('Phase 74B #4: fetchLogs 读取 data.total 与 data.truncated 并兼容旧响应', async () => {
  let payload = { lines: ['l1', 'l2'], total: 10, truncated: true }
  const mockRequest = {
    async get(url) {
      assert.equal(url, '/logs?lines=300')
      return { data: payload }
    },
  }
  const { useSettingsIntegrations } = loadTranspiledTs(
    'src/composables/useSettingsIntegrations.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
      'lucide-vue-next': {},
    },
    { window: { showToast() {} } },
  )

  const settings = ref({})
  const integrations = useSettingsIntegrations({
    t: (k) => k,
    settings,
    activeTab: ref('logs'),
    error: ref(''),
    saved: ref(false),
    getVal: (k) => settings.value[k] || '',
    setVal: (k, v) => { settings.value[k] = v },
  })

  await integrations.fetchLogs()
  assert.equal(integrations.logs.value.length, 2)
  assert.equal(integrations.logsTotal.value, 10)
  assert.equal(integrations.logsTruncated.value, true)

  // legacy response without truncated field
  payload = { lines: ['l1', 'l2'], total: 5 }
  await integrations.fetchLogs()
  assert.equal(integrations.logsTotal.value, 5)
  assert.equal(integrations.logsTruncated.value, true)

  payload = { lines: ['l1', 'l2'], total: 2 }
  await integrations.fetchLogs()
  assert.equal(integrations.logsTotal.value, 2)
  assert.equal(integrations.logsTruncated.value, false)

  const tabSrc = read('src/components/settings/SettingsLogsTab.vue')
  assert.match(tabSrc, /logs-truncated-notice/)
  assert.match(tabSrc, /settings\.logs\.truncatedNotice/)
  assert.match(tabSrc, /settings\.logs\.totalLines/)
})

test('Phase 74B #5: 115 .strm TotalExported 文案口径明确为已导出任务数', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  const sec = read('src/components/cloud115/Cloud115StrmAutoExportSection.vue')
  assert.match(sec, /strmAutoExportedCount/)
  assert.match(zh, /strmAutoExportedCount: '已归档 \{tasks\} 个任务（累计已导出 \{total\} 个任务）'/)
  assert.match(en, /strmAutoExportedCount: '\{tasks\} task\(s\) recorded \(\{total\} exported task\(s\) total\)'/)
})
