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
    if (spec === './useAuth') return { useAuth: () => ({ setToken() {}, logout() {} }) }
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

test('Phase 83B: useSettingsIntegrations 暴露并更新 notifyStatsError / notifyLogsError / logsError 且触发 Toast', async () => {
  const toasts = []
  let failMode = true
  const mockRequest = {
    get: async (url) => {
      if (failMode) {
        const err = new Error('boom')
        err.response = { data: { error: `${url} failed` } }
        throw err
      }
      if (url === '/notifications/stats') return { data: { total: 3, success: 2, failed: 1, dlq: 0, channel_stats: {} } }
      if (url === '/notifications/logs') return { data: { logs: [{ ID: 1 }], total: 1 } }
      if (url.startsWith('/logs')) return { data: { lines: ['ok'], total: 1, truncated: false } }
      return { data: {} }
    },
  }

  const mod = loadTranspiledTs(
    'src/composables/useSettingsIntegrations.ts',
    {
      vue: { ref, computed, watch: () => {} },
      'lucide-vue-next': {
        Bell: {}, Database: {}, Calendar: {},
        Link2: {}, FolderCheck: {}, Film: {}, CloudDownload: {}, Puzzle: {},
      },
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
    },
    {
      window: {
        location: { origin: 'http://localhost', protocol: 'http:', host: 'localhost' },
        showToast: (msg, type) => toasts.push({ msg, type }),
      },
    },
  )

  const ctx = mod.useSettingsIntegrations({
    t: (k) => k,
    locale: ref('zh-CN'),
    settings: ref({}),
    activeTab: ref('notify'),
    error: ref(''),
    saved: ref(false),
    getVal: () => '',
    setVal: () => {},
  })

  await ctx.fetchNotifyStats()
  assert.equal(ctx.notifyStatsError.value, '/notifications/stats failed')
  assert.equal(toasts.at(-1)?.type, 'error')

  await ctx.fetchNotifyLogs()
  assert.equal(ctx.notifyLogsError.value, '/notifications/logs failed')
  assert.equal(ctx.notifyLogsLoading.value, false)
  assert.equal(toasts.at(-1)?.type, 'error')

  await ctx.fetchLogs()
  assert.equal(ctx.logsError.value, '/logs?lines=300 failed')
  assert.equal(ctx.logLoading.value, false)
  assert.equal(toasts.at(-1)?.type, 'error')

  // 恢复成功后错误状态必须清空
  failMode = false
  await ctx.fetchNotifyStats()
  await ctx.fetchNotifyLogs()
  await ctx.fetchLogs()
  assert.equal(ctx.notifyStatsError.value, '')
  assert.equal(ctx.notifyLogsError.value, '')
  assert.equal(ctx.logsError.value, '')
})

test('Phase 83B: useSettingsCore.fetchCustomRegex 失败时写入 customRegexError 并触发 Toast', async () => {
  const toasts = []
  let shouldFail = true
  const mod = loadTranspiledTs(
    'src/composables/useSettingsCore.ts',
    {
      vue: { ref, computed, watch: () => {} },
      '../utils/request': {
        __esModule: true,
        default: {
          get: async (url) => {
            if (shouldFail) throw new Error('network down')
            if (url === '/settings/custom-regex') return { data: { patterns: ['(.*)'], compiled: ['(.*)'] } }
            return { data: {} }
          },
        },
      },
      '../utils/setupDownloader': {
        downloaderForms: {},
        downloaderProbe: {},
      },
      './useVersion': {
        currentVersion: ref('1.0.0'),
        useVersion: () => ({ checkVersion: async () => {} }),
      },
    },
    {
      window: { showToast: (msg, type) => toasts.push({ msg, type }) },
    },
  )

  const core = mod.useSettingsCore({
    t: (k) => k,
    router: { push() {} },
    settings: ref({}),
    activeTab: ref('customRegex'),
    isPluginActive: () => false,
    defaultMediaPaths: { anime: './anime', movie: './movie' },
  })

  await core.fetchCustomRegex()
  assert.equal(core.customRegexError.value, 'settings.p10.fetchRegexFailed')
  assert.deepEqual(toasts.at(-1), { msg: 'settings.p10.fetchRegexFailed', type: 'error' })

  shouldFail = false
  await core.fetchCustomRegex()
  assert.equal(core.customRegexError.value, '')
})

test('Phase 83B: useSubscriptionsData.fetchDeletedSubscriptions 失败时写入 deletedError 并触发 Toast', async () => {
  const toasts = []
  let shouldFail = true
  const mod = loadTranspiledTs(
    'src/composables/useSubscriptionsData.ts',
    {
      vue: { ref, computed, nextTick: async () => {} },
      '../utils/request': {
        __esModule: true,
        default: {
          get: async (url) => {
            if (shouldFail && url.includes('deleted=true')) {
              const err = new Error('recycle fail')
              err.response = { data: { error: '回收站接口 500' } }
              throw err
            }
            return { data: [] }
          },
        },
      },
      '../utils/subscriptionListHistory': { listEntry: () => undefined, listView: () => null },
      '../utils/viewCache': { getViewCache: () => null, setViewCache: () => {}, extractETag: () => undefined },
    },
    {
      window: {
        history: {},
        scrollTo() {},
        scrollBy() {},
        showToast: (msg, type) => toasts.push({ msg, type }),
      },
    },
  )

  const data = mod.useSubscriptionsData({ t: (k) => k, isClosed: () => false })
  await data.fetchDeletedSubscriptions()
  assert.equal(data.deletedError.value, '回收站接口 500')
  assert.equal(data.deletedLoading.value, false)
  assert.deepEqual(toasts.at(-1), { msg: '回收站接口 500', type: 'error' })

  shouldFail = false
  await data.fetchDeletedSubscriptions()
  assert.equal(data.deletedError.value, '')
})

test('Phase 83B: useScheduleModal 拉取 Bangumi 元数据失败时写入 metaError 并触发 Toast', async () => {
  const toasts = []
  const mod = loadTranspiledTs(
    'src/composables/useScheduleModal.ts',
    {
      vue: { ref },
      '../utils/request': {
        __esModule: true,
        default: {
          get: async (url) => {
            if (url.startsWith('/bangumi/subject/')) throw new Error('bgm 502')
            return { data: [] }
          },
        },
      },
      '../utils/subscriptionRules': {
        evaluateSubgroupSubmission: () => ({ action: 'submit', groups: [] }),
        resolveMikanSelectionPayload: () => null,
      },
    },
    {
      window: { showToast: (msg, type) => toasts.push({ msg, type }) },
    },
  )

  const modal = mod.useScheduleModal({
    t: (k) => k,
    router: { push() {} },
    isAuthenticated: ref(false),
    defaultSubgroups: ref([]),
    subscribedIds: ref(new Set()),
    currentSubgroupSet: ref(new Set()),
    customSubgroupInput: ref(''),
    defaultSubgroupPickerOpen: ref(false),
    resolveSubscribedId: () => null,
    registerSubId: () => {},
  })

  await modal.handleItemClick({ title: 'Test', bangumi_id: '12345', source: 'Bangumi' })
  assert.equal(modal.metaLoading.value, false)
  assert.equal(modal.metaError.value, 'schedule.modal.metadataFailed')
  assert.deepEqual(toasts.at(-1), { msg: 'schedule.modal.metadataFailed', type: 'error' })

  // 切换到无 bangumi_id 的条目时必须清空 metaError
  await modal.handleItemClick({ title: 'No BGM', source: 'Bangumi' })
  assert.equal(modal.metaError.value, '')
})

test('Phase 83B: 对应模板与中英文 i18n 均已补齐错误状态提示', () => {
  assert.match(read('src/components/settings/SettingsNotifyTab.vue'), /data-testid="notify-stats-error"/)
  assert.match(read('src/components/settings/SettingsNotifyTab.vue'), /data-testid="notify-logs-error"/)
  assert.match(read('src/components/settings/SettingsLogsTab.vue'), /data-testid="logs-fetch-error"/)
  assert.match(read('src/components/settings/SettingsCustomRegexTab.vue'), /data-testid="custom-regex-error"/)
  assert.match(read('src/components/subscription/SubscriptionsContent.vue'), /data-testid="recycle-load-error"/)
  assert.match(read('src/components/schedule/ScheduleDetailModal.vue'), /data-testid="schedule-detail-meta-error"/)

  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  for (const key of [
    'retry',
    'fetchNotifyStatsFailed',
    'fetchNotifyLogsFailed',
    'fetchLogsFailed',
    'fetchRegexFailed',
    'loadFailed',
    'metadataFailed',
  ]) {
    assert.ok(zh.includes(`${key}:`), `zh.ts 缺少 ${key}`)
    assert.ok(en.includes(`${key}:`), `en.ts 缺少 ${key}`)
  }
  assert.match(zh, /common:\s*\{[\s\S]*?retry:\s*'重试'/)
  assert.match(en, /common:\s*\{[\s\S]*?retry:\s*'Retry'/)
})
