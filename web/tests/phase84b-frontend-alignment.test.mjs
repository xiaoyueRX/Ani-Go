import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { ref, computed } from 'vue'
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
    return require(spec)
  }
  runInNewContext(outputText, {
    exports: modExports,
    module: { exports: modExports },
    require: customRequire,
    console: { log() {}, warn() {}, error() {} },
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    URL,
    AbortController,
    document: { hidden: false, querySelector: () => null },
    localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    ...globals,
  })
  return modExports
}

test('Phase 84B: 搜索页解析并透传 X-Source-Warnings (AnimeTosho EOF) 且不吞 HTTP 400 错误', async () => {
  let mode = 'warn'
  const mockRequest = {
    get: async (url) => {
      if (url === '/search' && mode === 'warn') {
        return {
          data: [{ title: 'Test Anime', source: 'Mikan', magnet: 'magnet:?xt=urn:btih:1' }],
          headers: {
            'x-source-warnings': encodeURIComponent(JSON.stringify([{ source: 'AnimeTosho', error: 'EOF' }])),
          },
        }
      }
      if (url === '/search' && mode === 'bad_request') {
        const err = new Error('Request failed with status code 400')
        err.response = { status: 400, data: { error: '未知搜索源: bogus' } }
        throw err
      }
      return { data: {} }
    },
    post: async () => ({ data: {} }),
  }

  const mod = loadTranspiledTs(
    'src/composables/useSearchEngine.ts',
    {
      vue: { ref, computed },
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
    },
    { window: { showToast() {} } },
  )

  const parsed = mod.parseSourceWarnings({ 'X-Source-Warnings': JSON.stringify(['AnimeTosho: EOF']) })
  assert.deepEqual(Array.from(parsed), ['AnimeTosho: EOF'])

  const engine = mod.useSearchEngine({
    t: (k) => k,
    locale: ref('zh-CN'),
    batchProcessing: ref(false),
    exitBatchMode: () => {},
    focusSearchInput: () => {},
  })

  engine.query.value = 'Frieren'
  await engine.handleSearch()
  assert.deepEqual(Array.from(engine.sourceWarnings.value), ['AnimeTosho: EOF'])
  assert.equal(engine.results.value.length, 1)

  mode = 'bad_request'
  await engine.handleSearch()
  assert.equal(engine.error.value, '未知搜索源: bogus')
  assert.equal(engine.rawError.value, '未知搜索源: bogus')
  assert.equal(engine.loading.value, false)

  assert.match(read('src/components/search/SearchSourceBar.vue'), /data-testid="search-source-warnings"/)
})

test('Phase 84B: 时间表切换与回退 Bangumi 均调用 /schedule?source=bangumi 且处理 401 重试失败', async () => {
  const calls = []
  let scenario = 'bangumi_ok'
  let authAttempts = 0

  const mockRequest = {
    get: async (url, config = {}) => {
      calls.push({ url, params: config.params })
      if (scenario === 'bangumi_ok') {
        return { data: { days: [{ day_of_week: 1, label: 'Mon', items: [{ title: 'BGM Show', bangumi_id: '1', source: 'Bangumi', url: '', info_hash: '', cover_url: '' }] }] }, headers: {} }
      }
      if (scenario === 'fallback') {
        if (config.params?.source === 'mikan') throw new Error('mikan down')
        return { data: { days: [] }, headers: {} }
      }
      if (scenario === 'retry_fail') {
        if (authAttempts === 0) {
          authAttempts++
          const err = new Error('unauth')
          err.response = { status: 401 }
          throw err
        }
        throw new Error('retry failed')
      }
      return { data: { days: [] }, headers: {} }
    },
  }

  const mod = loadTranspiledTs(
    'src/composables/useScheduleData.ts',
    {
      vue: { ref, computed },
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/viewCache': {
        extractETag: () => undefined,
        getViewCache: () => null,
        setViewCache: () => {},
      },
    },
    { window: { showToast() {} } },
  )

  const sch = mod.useScheduleData({
    t: (k) => k,
    isAuthenticated: ref(true),
    checkAuth: async () => true,
    hydrateMissingCovers: async () => {},
  })

  sch.setScheduleSource('bangumi')
  await Promise.resolve()
  await Promise.resolve()
  assert.equal(calls[0].url, '/schedule')
  assert.equal(calls[0].params.source, 'bangumi')

  calls.length = 0
  scenario = 'fallback'
  sch.scheduleSource.value = 'mikan'
  await sch.fetchSchedule(true, false)
  assert.equal(calls[0].url, '/schedule')
  assert.equal(calls[0].params.source, 'mikan')
  assert.equal(calls[1].url, '/schedule')
  assert.equal(calls[1].params.source, 'bangumi')
  assert.equal(sch.scheduleSource.value, 'bangumi')

  scenario = 'retry_fail'
  sch.scheduleSource.value = 'bangumi'
  await sch.fetchSchedule(false, true)
  assert.equal(sch.error.value, 'schedule.error.failed')
  assert.equal(sch.loading.value, false)
})

test('Phase 84B: 通知设置与渠道中心对 qqbot 支持及日志/统计刷新路径完整', () => {
  const notifyTab = read('src/components/settings/SettingsNotifyTab.vue')
  assert.match(notifyTab, /<option value="qqbot">/)
  assert.match(notifyTab, /ctx\.fetchNotifyLogs\(\);\s*ctx\.fetchNotifyStats\(\)/)
  assert.match(notifyTab, /data-testid="notify-stats-error"/)
  assert.match(notifyTab, /data-testid="notify-logs-error"/)

  const pageState = read('src/composables/useSettingsPageState.ts')
  assert.match(pageState, /else if \(tab === 'notify'\)\s*\{\s*fetchNotifyLogs\(\)\s*fetchNotifyStats\(\)\s*\}/)

  const center = read('src/composables/useNotificationCenter.ts')
  assert.match(center, /export const CHANNEL_TYPES: ChannelType\[\] = \['qqbot'/)
  assert.match(center, /request\.post\('\/notifications\/channels', body\)/)
  assert.match(center, /request\.put\(`\/notifications\/channels\/\$\{ch\.id\}`, \{ enabled: !ch\.enabled \}\)/)
})
