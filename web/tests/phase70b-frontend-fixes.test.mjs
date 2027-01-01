import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { computed, ref } from 'vue'
import ts from 'typescript'
import { view } from './view.mjs'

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

test('Phase 70B P0-1: connectBangumi 读取 BANGUMI_CLIENT_ID 而非误用的 BGMTV_CLIENT_ID', async () => {
  const toasts = []
  const opened = []
  const requested = []

  const mockRequest = {
    async get(url) {
      requested.push(url)
      if (url === '/bangumi/auth/link') {
        return { data: { url: 'https://bgm.tv/oauth/authorize?client_id=bgm123' } }
      }
      return { data: [] }
    },
    async post() { return { data: {} } },
    async delete() { return { data: {} } },
  }

  const mockWindow = {
    open(url) {
      const tab = { location: { href: url || '' }, closed: false, close() { this.closed = true } }
      opened.push(tab)
      return tab
    },
    showToast(msg, type) {
      toasts.push({ msg, type })
    },
    URL,
  }

  const { useSettingsIntegrations } = loadTranspiledTs(
    'src/composables/useSettingsIntegrations.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
      'lucide-vue-next': {},
    },
    { window: mockWindow },
  )

  // 即使旧误用键 BGMTV_CLIENT_ID 有值，只要 BANGUMI_CLIENT_ID 为空就应拦截
  const settings = ref({ BGMTV_CLIENT_ID: 'legacy-wrong-key', BANGUMI_CLIENT_ID: '   ' })
  const activeTab = ref('bangumi')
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

  await integrations.connectBangumi()
  assert.equal(opened.length, 0)
  assert.equal(requested.length, 0)
  assert.equal(error.value, 'settings.p10.bgmClientIdRequired')
  assert.deepEqual(toasts, [{ msg: 'settings.p10.bgmClientIdRequired', type: 'error' }])

  // 填写正确的 BANGUMI_CLIENT_ID 后应请求授权链接并打开新标签
  settings.value.BANGUMI_CLIENT_ID = 'bgm123'
  error.value = ''
  await integrations.connectBangumi()
  assert.deepEqual(requested, ['/bangumi/auth/link'])
  assert.equal(opened.length, 1)
  assert.equal(opened[0].location.href, 'https://bgm.tv/oauth/authorize?client_id=bgm123')
  assert.equal(opened[0].closed, false)

  // 确保源码中已无 BGMTV_CLIENT_ID 残留
  assert.doesNotMatch(read('src/composables/useSettingsIntegrations.ts'), /BGMTV_CLIENT_ID/)
})

test('Phase 70B P1-2: 剪贴板复制支持 execCommand 降级，失败时绝不弹假成功提示', async () => {
  // 1) writeText 失败时降级到 execCommand('copy')
  let execCopied = true
  const clipboardMod = loadTranspiledTs(
    'src/utils/clipboard.ts',
    {},
    {
      navigator: {
        clipboard: {
          async writeText() { throw new Error('NotAllowedError') },
        },
      },
      document: {
        createElement() {
          return {
            value: '',
            style: {},
            setAttribute() {},
            select() {},
            remove() {},
          }
        },
        body: { appendChild() {} },
        execCommand() { return execCopied },
      },
    },
  )

  assert.equal(await clipboardMod.copyToClipboard('hello'), true)
  execCopied = false
  assert.equal(await clipboardMod.copyToClipboard('hello'), false)

  // 2) useSettingsIntegrations 中 copyText / copyAllLogs 失败时不置 saved 且弹 error toast
  const toasts = []
  let copySucceeds = false
  const { useSettingsIntegrations } = loadTranspiledTs(
    'src/composables/useSettingsIntegrations.ts',
    {
      '../utils/request': { __esModule: true, default: {} },
      '../utils/clipboard': { copyToClipboard: async () => copySucceeds },
      'lucide-vue-next': {},
    },
    {
      window: {
        showToast(msg, type) { toasts.push({ msg, type }) },
      },
    },
  )

  const settings = ref({})
  const activeTab = ref('logs')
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

  integrations.logs.value = ['line 1', 'line 2']
  assert.equal(await integrations.copyText('secret-token'), false)
  assert.equal(saved.value, false)
  assert.equal(await integrations.copyAllLogs(), false)
  assert.deepEqual(toasts, [
    { msg: 'settings.p10.copyFailed', type: 'error' },
    { msg: 'settings.p10.copyFailed', type: 'error' },
  ])

  // 成功时才弹 success toast
  toasts.length = 0
  copySucceeds = true
  assert.equal(await integrations.copyText('secret-token'), true)
  assert.equal(saved.value, true)
  assert.equal(await integrations.copyAllLogs(), true)
  assert.deepEqual(toasts, [
    { msg: 'settings.p10.copiedClipboard', type: 'success' },
    { msg: 'settings.p10.allLogsCopied', type: 'success' },
  ])
})

test('Phase 70B P1-3: SubscriptionEditForm 清空字段显式传空串/0、stall_timeout_hours 非负校验，且详情保存保留停滞集数', async () => {
  const src = read('src/components/SubscriptionEditForm.vue')
  assert.match(src, /id="sub-edit-stall-timeout"[^>]*min="0"/)

  // 1) 清空字段发送空串 / 0，而非 null
  const { component, emitted } = view('components/SubscriptionEditForm', {}, {
    props: {
      sub: {
        title_cn: '葬送的芙莉莲',
        title_en: 'Frieren',
        title_jp: 'フリーレン',
        year: 2023,
        season: 1,
        bangumi_id: '400602',
        subgroup_name: 'LoliHouse',
        anime_type: 'TV',
        stall_timeout_hours: 12,
      },
    },
  })

  component.titleEN.value = ''
  component.titleJP.value = ''
  component.year.value = ''
  component.bangumiId.value = ''
  component.subgroupName.value = ''
  component.animeType.value = ''
  component.handleSubmit()

  assert.equal(emitted.length, 1)
  assert.equal(emitted[0][0], 'save')
  assert.deepEqual({ ...emitted[0][1] }, {
    title_en: '',
    title_jp: '',
    year: 0,
    bangumi_id: '',
    subgroup_name: '',
    anime_type: '',
  })

  // 2) stall_timeout_hours 为负数时阻止提交并展示错误
  emitted.length = 0
  component.stallTimeoutHours.value = -5
  component.handleSubmit()
  assert.equal(emitted.length, 0)
  assert.equal(component.stallTimeoutError.value, 'edit.error.stallTimeoutNegative')

  // 改为 0 后可通过校验并清空错误
  component.stallTimeoutHours.value = 0
  component.handleSubmit()
  assert.equal(component.stallTimeoutError.value, '')
  assert.equal(emitted.length, 1)
  assert.equal(emitted[0][1].stall_timeout_hours, 0)

  // 3) useSubscriptionDetailActions.handleSaveEdit 不因响应缺省字段把 stalled_episodes/current_episodes 清零
  let fetchDetailCalled = 0
  let savedMarked = false
  let dialogClosed = false
  const { useSubscriptionDetailActions } = loadTranspiledTs(
    'src/composables/useSubscriptionDetailActions.ts',
    {
      '../utils/request': {
        __esModule: true,
        default: {
          async put() {
            return { data: { id: 7, title_cn: '新标题' } }
          },
        },
      },
    },
  )

  const sub = ref({ id: 7, title_cn: '旧标题', current_episodes: 8, stalled_episodes: 3, stall_timeout_hours: 24 })
  const actions = useSubscriptionDetailActions({
    id: 7,
    routeParamId: computed(() => '7'),
    sub,
    episodes: ref([]),
    updatingEps: ref(new Set()),
    selectedEpisodes: ref(new Set()),
    showBulkActions: ref(false),
    bulkActionLoading: ref(false),
    actionError: ref(''),
    t: (k) => k,
    router: { push() {} },
    fetchDetail: async () => { fetchDetailCalled++ },
    clearSelection: () => {},
    episodeLabel: () => '',
    closeEditDialog: () => { dialogClosed = true },
    markDetailSaved: () => { savedMarked = true },
    confirmFn: () => true,
  })

  const ok = await actions.handleSaveEdit({ title_cn: '新标题' })
  assert.equal(ok, true)
  assert.equal(savedMarked, true)
  assert.equal(dialogClosed, true)
  assert.equal(sub.value.title_cn, '新标题')
  assert.equal(sub.value.current_episodes, 8)
  assert.equal(sub.value.stalled_episodes, 3)
  assert.equal(fetchDetailCalled, 1)
})

test('Phase 70B P1-4a: useSearchEngine 跨关键词搜索结果不含旧字幕组时自动回落为 all', async () => {
  const storage = new Map([['anigo_search_filter_pref', 'LoliHouse']])
  let responseItems = [
    { title: '[ANi] Frieren - 01 [1080P]', magnet: 'magnet:?xt=urn:btih:1', source: 'Mikan' },
  ]

  const { useSearchEngine } = loadTranspiledTs(
    'src/composables/useSearchEngine.ts',
    {
      '../utils/request': {
        __esModule: true,
        default: {
          async get() { return { data: responseItems } },
        },
      },
      '../utils/clipboard': { copyToClipboard: async () => true },
    },
    {
      window: { showToast() {} },
      localStorage: {
        getItem: (k) => storage.get(k) ?? null,
        setItem: (k, v) => storage.set(k, v),
        removeItem: (k) => storage.delete(k),
      },
    },
  )

  const engine = useSearchEngine({
    t: (k) => k,
    locale: ref('zh'),
    batchProcessing: ref(false),
    exitBatchMode: () => {},
    focusSearchInput: () => {},
  })

  assert.equal(engine.selectedSubgroup.value, 'LoliHouse')
  engine.query.value = 'Frieren'
  await engine.handleSearch()
  assert.equal(engine.selectedSubgroup.value, 'all')
  assert.equal(storage.get('anigo_search_filter_pref'), 'all')
  assert.equal(engine.filteredResults.value.length, 1)

  // 若新结果中包含当前所选字幕组，则保持筛选不重置
  engine.selectSubgroup('ANi')
  await engine.handleSearch()
  assert.equal(engine.selectedSubgroup.value, 'ANi')
  assert.equal(engine.filteredResults.value.length, 1)
})

test('Phase 70B P1-4b/4c: 正则沙盒未保存改动提醒与镜像测速/切换透传后端具体错误', async () => {
  const toasts = []
  const mockRequest = {
    async get(url) {
      if (url === '/settings/custom-regex') return { data: { patterns: ['^saved$'], compiled: ['^saved$'] } }
      return { data: {} }
    },
    async post(url) {
      if (url === '/settings/custom-regex/test') {
        return { data: { title: 'Test', season: 1, episode: 1, is_batch: false, is_special: false } }
      }
      if (url === '/mikan/test-mirrors') {
        const err = new Error('fail')
        err.response = { data: { error: '镜像测速被上游限流 (429)' } }
        throw err
      }
      if (url === '/bgm/select-mirror') {
        const err = new Error('fail')
        err.response = { data: { error: '域名不在 Bangumi 允许白名单内' } }
        throw err
      }
      return { data: {} }
    },
    async put() { return { data: {} } },
  }

  const { useSettingsCore } = loadTranspiledTs(
    'src/composables/useSettingsCore.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/setupDownloader': { downloaderForms: () => ({}), downloaderProbe: () => ({ type: '' }) },
      '../views/settingsTabs': { buildSettingsSections: () => ({}) },
      './useVersion': {
        currentVersion: ref('1.0.0'),
        useVersion: () => ({
          latestVersion: ref(''),
          hasNewVersion: ref(false),
          checkGitHubUpdate: async () => {},
          updating: ref(false),
          triggerUpdate: async () => {},
          canSelfUpdate: ref(false),
        }),
      },
    },
    {
      window: {
        showToast(msg, type) { toasts.push({ msg, type }) },
      },
      localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    },
  )

  const activeTab = ref('mikan')
  const core = useSettingsCore({
    t: (k) => k,
    activeTab,
    settings: ref({}),
    showPasswords: ref(new Set()),
    isPluginActive: () => false,
    logout: () => {},
    router: { push() {} },
  })

  await core.fetchCustomRegex()
  assert.equal(core.hasUnsavedRegexChanges.value, false)

  // 修改正则但未保存时，执行沙盒测试应弹出未保存提示
  core.customRegexList.value[0] = '^unsaved-edit$'
  assert.equal(core.hasUnsavedRegexChanges.value, true)
  core.regexTestTitle.value = '[LoliHouse] Anime - 01.mkv'
  await core.runRegexTest()
  assert.deepEqual(toasts, [{ msg: 'settings.p10.regexUnsavedHint', type: 'info' }])

  // 镜像测速错误透传
  toasts.length = 0
  await core.testMirrors()
  assert.equal(core.error.value, '镜像测速被上游限流 (429)')
  assert.deepEqual(toasts, [{ msg: '镜像测速被上游限流 (429)', type: 'error' }])

  // 镜像切换错误透传
  toasts.length = 0
  activeTab.value = 'bangumi'
  await core.selectMirror('evil.example.com')
  assert.equal(core.error.value, '域名不在 Bangumi 允许白名单内')
  assert.deepEqual(toasts, [{ msg: '域名不在 Bangumi 允许白名单内', type: 'error' }])
})

test('Phase 70B i18n: 新增双语 key 在 zh.ts 与 en.ts 中完整对齐', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  for (const key of ['copyFailed', 'regexUnsavedHint', 'stallTimeoutNegative']) {
    assert.ok(zh.includes(`${key}:`), `zh.ts missing key ${key}`)
    assert.ok(en.includes(`${key}:`), `en.ts missing key ${key}`)
  }
})
