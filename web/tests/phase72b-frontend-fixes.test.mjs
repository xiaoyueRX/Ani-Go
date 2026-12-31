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

test('Phase 72B #5: sendTestNotify 在返回失败或请求异常时均触发 error toast', async () => {
  const toasts = []
  let mode = 'fail_payload'
  const mockRequest = {
    async post(url) {
      assert.equal(url, '/notify/test')
      if (mode === 'fail_payload') return { data: { success: false, error: 'channel not configured' } }
      if (mode === 'throw') throw { response: { data: { error: 'network timeout' } } }
      return { data: { success: true } }
    },
  }
  const { useSettingsIntegrations } = loadTranspiledTs(
    'src/composables/useSettingsIntegrations.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
      'lucide-vue-next': {},
    },
    {
      window: {
        showToast(msg, type) { toasts.push({ msg, type }) },
      },
    },
  )

  const settings = ref({})
  const activeTab = ref('notify')
  const error = ref('')
  const saved = ref(false)
  const integrations = useSettingsIntegrations({
    t: (k) => k,
    settings,
    activeTab,
    error,
    saved,
    getVal: (k) => settings.value[k] || '',
    setVal: (k, v) => { settings.value[k] = v },
  })

  await integrations.sendTestNotify('WeCom')
  assert.equal(error.value, 'channel not configured')
  assert.deepEqual(toasts, [{ msg: 'channel not configured', type: 'error' }])

  toasts.length = 0
  error.value = ''
  mode = 'throw'
  await integrations.sendTestNotify('Telegram')
  assert.equal(error.value, 'network timeout')
  assert.deepEqual(toasts, [{ msg: 'network timeout', type: 'error' }])

  toasts.length = 0
  error.value = ''
  mode = 'ok'
  await integrations.sendTestNotify('Signal')
  assert.equal(error.value, '')
  assert.equal(saved.value, true)
  assert.deepEqual(toasts, [{ msg: 'settings.p10.testNotifySent', type: 'success' }])
})

test('Phase 72B #7: SettingsNotifyTab 筛选下拉包含全部渠道并修正 WeCom 大小写', () => {
  const src = read('src/components/settings/SettingsNotifyTab.vue')
  for (const channel of ['OneBot', 'LINE', 'WhatsApp', 'Signal', 'WeCom']) {
    assert.match(src, new RegExp(`<option value="${channel}">`))
  }
  assert.doesNotMatch(src, /<option value="wecom">/)
})

test('Phase 72B #8: restoreBackup 使用非阻塞 Toast 并刷新备份列表，失败也触发 error toast', async () => {
  const toasts = []
  const calls = []
  let alertCalled = false
  let failRestore = false

  const mockRequest = {
    async post(url, payload) {
      calls.push(['POST', url, payload?.name])
      if (failRestore) throw { response: { data: { error: 'restore failed' } } }
      return { data: { ok: true } }
    },
    async get(url) {
      calls.push(['GET', url])
      return { data: [{ name: 'backup-1.zip', size: 1024, mod_time: '2026-12-31T00:00:00Z' }] }
    },
  }

  const { useSettingsIntegrations } = loadTranspiledTs(
    'src/composables/useSettingsIntegrations.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
      'lucide-vue-next': {},
    },
    {
      confirm: () => true,
      alert: () => { alertCalled = true },
      window: {
        showToast(msg, type) { toasts.push({ msg, type }) },
      },
    },
  )

  const settings = ref({})
  const activeTab = ref('backup')
  const error = ref('')
  const saved = ref(false)
  const integrations = useSettingsIntegrations({
    t: (k) => k,
    settings,
    activeTab,
    error,
    saved,
    getVal: (k) => settings.value[k] || '',
    setVal: (k, v) => { settings.value[k] = v },
  })

  await integrations.restoreBackup('backup-1.zip')
  assert.equal(alertCalled, false)
  assert.equal(saved.value, true)
  assert.deepEqual(toasts, [{ msg: 'settings.p10.restoreSuccessAlert', type: 'success' }])
  assert.deepEqual(calls, [
    ['POST', '/backup/restore', 'backup-1.zip'],
    ['GET', '/backup/list'],
  ])
  assert.equal(integrations.backupList.value.length, 1)

  toasts.length = 0
  error.value = ''
  failRestore = true
  await integrations.restoreBackup('backup-bad.zip')
  assert.equal(alertCalled, false)
  assert.equal(error.value, 'restore failed')
  assert.deepEqual(toasts, [{ msg: 'restore failed', type: 'error' }])
})

test('Phase 72B #9: useAuth checkAuth 区分 401、5xx 与网络异常并暴露明确状态', async () => {
  const storage = new Map([['token', 'tok-1'], ['username', 'admin']])
  let nextFetch = async () => ({ ok: false, status: 503 })

  const mod = loadTranspiledTs(
    'src/composables/useAuth.ts',
    {
      vue: require('vue'),
      'vue-router': { useRouter: () => ({ push() {} }) },
    },
    {
      localStorage: {
        getItem: (k) => storage.get(k) ?? null,
        setItem: (k, v) => storage.set(k, v),
        removeItem: (k) => storage.delete(k),
      },
      fetch: (...args) => nextFetch(...args),
    },
  )

  const auth = mod.useAuth()

  // 5xx -> unavailable, token retained for retry
  assert.equal(await auth.checkAuth(), false)
  assert.equal(auth.isAuthenticated.value, false)
  assert.equal(auth.authStatus.value, 'unavailable')
  assert.equal(auth.authError.value, 'auth.serviceUnavailable')
  assert.equal(storage.get('token'), 'tok-1')

  // network error -> unavailable
  nextFetch = async () => { throw new Error('offline') }
  assert.equal(await auth.checkAuth(), false)
  assert.equal(auth.authStatus.value, 'unavailable')
  assert.equal(auth.authError.value, 'auth.networkUnavailable')
  assert.equal(storage.get('token'), 'tok-1')

  // 401 -> unauthenticated, token & username cleared
  nextFetch = async () => ({ ok: false, status: 401 })
  assert.equal(await auth.checkAuth(), false)
  assert.equal(auth.authStatus.value, 'unauthenticated')
  assert.equal(auth.authError.value, 'auth.sessionExpired')
  assert.equal(storage.has('token'), false)
  assert.equal(storage.has('username'), false)
})

test('Phase 72B #2: TMDB_API_KEY 配置项渲染兜底映射提示且中英文 i18n 齐全', () => {
  const coreSrc = read('src/composables/useSettingsCore.ts')
  assert.match(coreSrc, /key:\s*'TMDB_API_KEY'[\s\S]*hint:\s*t\('settings\.p10\.hintTmdbApiKeyFallback'\)/)

  const genericSrc = read('src/components/settings/SettingsGenericSections.vue')
  const hintCount = (genericSrc.match(/v-if="field\.hint"/g) || []).length
  assert.ok(hintCount >= 2, `expected field.hint rendered in both switch and regular branches, got ${hintCount}`)

  for (const locale of ['src/locales/zh.ts', 'src/locales/en.ts']) {
    const text = read(locale)
    for (const key of [
      'channelOneBot:',
      'hintTmdbApiKeyFallback:',
      'sessionExpired:',
      'serviceUnavailable:',
      'networkUnavailable:',
      'verifyFailed:',
      'retryVerify:',
      'reLogin:',
    ]) {
      assert.ok(text.includes(key), `${locale} missing key ${key}`)
    }
  }
})
