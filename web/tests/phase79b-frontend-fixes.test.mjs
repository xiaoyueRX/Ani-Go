import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { ref } from 'vue'
import ts from 'typescript'
import { parse } from 'vue/compiler-sfc'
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

test('Phase 79B #1: SearchPluginDialog 导入 Loader2 且 busy=true 时正常渲染加载态', async () => {
  const src = read('src/components/SearchPluginDialog.vue')
  const { descriptor } = parse(src)
  const scriptContent = descriptor.scriptSetup?.content ?? ''
  const templateContent = descriptor.template?.content ?? ''

  assert.match(scriptContent, /import\s*\{[^}]*\bLoader2\b[^}]*\}\s*from\s*['"]lucide-vue-next['"]/)
  assert.match(templateContent, /<Loader2\s+v-if="busy"/)

  let resolvePost
  const props = {
    item: { title: 'Test Anime', magnet: 'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567' },
    targets: [{ id: 'p1', name: 'Plugin 1', action: 'send', label: 'Send', url: 'https://example.org', official: false }],
  }
  const { component: c } = view(
    'components/SearchPluginDialog',
    { post: () => new Promise((done) => { resolvePost = done }) },
    { props },
  )
  const pending = c.send()
  assert.equal(c.busy.value, true)
  resolvePost({ data: { message: 'queued' } })
  await pending
  assert.equal(c.busy.value, false)
  assert.equal(c.message.value, 'queued')
})

test('Phase 79B #2: SubscriptionEditForm 归一化空数字字段并对 titleCN 做 trim 校验', () => {
  const src = read('src/components/SubscriptionEditForm.vue')
  assert.ok(src.split('\n').length < 200, 'SubscriptionEditForm.vue 应保持 < 200 行')
  assert.match(src, /data-testid="title-error"/)

  // 1) 清空 year / season / totalEpisodes 提交 0 而非 ""
  const baseSub = {
    title_cn: '葬送的芙莉莲',
    year: 2023,
    season: 1,
    total_episodes: 28,
    stall_timeout_hours: 0,
  }
  const { component: c1, emitted: e1 } = view(
    'components/SubscriptionEditForm',
    {},
    { props: { sub: baseSub }, translate: (k) => k },
  )
  c1.year.value = ''
  c1.season.value = ''
  c1.totalEpisodes.value = ''
  c1.handleSubmit()
  assert.equal(e1.length, 1)
  assert.equal(e1[0][0], 'save')
  assert.equal(e1[0][1].year, 0)
  assert.equal(e1[0][1].season, 0)
  assert.equal(e1[0][1].total_episodes, 0)

  // 2) 纯空格 titleCN 被拦截且不 emit save
  const { component: c2, emitted: e2 } = view(
    'components/SubscriptionEditForm',
    {},
    { props: { sub: baseSub }, translate: (k) => k },
  )
  c2.titleCN.value = '   \t  '
  c2.handleSubmit()
  assert.equal(c2.titleError.value, 'form.error.titleEmpty')
  assert.equal(e2.length, 0)

  // 3) 带首尾空格 titleCN 会 trim 后提交
  const { component: c3, emitted: e3 } = view(
    'components/SubscriptionEditForm',
    {},
    { props: { sub: baseSub }, translate: (k) => k },
  )
  c3.titleCN.value = '  芙莉莲 第二季  '
  c3.handleSubmit()
  assert.equal(c3.titleError.value, '')
  assert.equal(e3.length, 1)
  assert.equal(e3[0][0], 'save')
  assert.equal(e3[0][1].title_cn, '芙莉莲 第二季')
})

test('Phase 79B #3: SubscriptionFormFields rss_url 使用 type="text" 并统一 trim + i18n 校验', () => {
  const fieldsSrc = read('src/components/subscription/SubscriptionFormFields.vue')
  assert.match(fieldsSrc, /id="sub-form-rss-url"[^>]*type="text"/)
  assert.doesNotMatch(fieldsSrc, /id="sub-form-rss-url"[^>]*type="url"/)

  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  assert.match(zh, /invalidUrl:\s*'RSS 链接格式无效，仅支持 http:\/\/ 或 https:\/\/ 开头'/)
  assert.match(en, /invalidUrl:\s*'Invalid URL scheme; only http:\/\/ and https:\/\/ are supported'/)

  const { isValidHttpUrl } = loadTranspiledTs('src/composables/useSubscriptionFormPreviews.ts', {
    '../utils/request': { __esModule: true, default: {} },
    '../utils/subscriptionRules': { parseRuleState: () => ({}), serializeRuleState: () => ({}), dedupeTags: (x) => x },
  })
  assert.equal(isValidHttpUrl('  https://mikanani.me/RSS/Bangumi?bangumiId=123  '), true)
  assert.equal(isValidHttpUrl('  http://example.com/feed.xml '), true)
  assert.equal(isValidHttpUrl('ftp://example.com/feed.xml'), false)
  assert.equal(isValidHttpUrl('javascript:alert(1)'), false)
  assert.equal(isValidHttpUrl('   '), true)
})

test('Phase 79B #4: SettingsMigrateModal path 模式空值/纯空格禁用提交按钮并显示提示', () => {
  const src = read('src/components/settings/SettingsMigrateModal.vue')
  assert.match(src, /ctx\.migrateMode === 'path' && !ctx\.migratePath\?\.trim\(\)/)
  assert.match(src, /data-testid="migrate-path-hint"/)
  assert.match(src, /settings\.p10\.enterSourceDbPath/)

  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')
  assert.match(zh, /enterSourceDbPath:/)
  assert.match(en, /enterSourceDbPath:/)
})

test('Phase 79B #5: request.ts 收到并发 401 时仅清除一次凭据并仅跳转一次登录页，支持 AxiosHeaders.get', async () => {
  let rejectResponse
  const storage = new Map([['token', 'stale-jwt'], ['username', 'admin']])
  const redirects = []
  const location = {
    pathname: '/subscriptions',
    search: '?tab=active',
    hash: '#list',
    replace: (url) => redirects.push(url),
  }
  loadTranspiledTs(
    'src/utils/request.ts',
    {
      axios: {
        create: () => ({
          interceptors: {
            request: { use() {} },
            response: { use(_res, rej) { rejectResponse = rej } },
          },
        }),
      },
    },
    {
      window: { location },
      localStorage: {
        getItem: (k) => storage.get(k) ?? null,
        removeItem: (k) => storage.delete(k),
      },
    },
  )

  const errAxiosHeaders = {
    response: { status: 401, data: { error: 'Token 版本不匹配或用户已失效' } },
    config: {
      headers: {
        get: (name) => (name.toLowerCase() === 'authorization' ? 'Bearer stale-jwt' : undefined),
      },
    },
  }
  const errPlainHeaders = {
    response: { status: 401, data: { error: 'JWT signature invalid' } },
    config: {
      headers: { Authorization: 'Bearer stale-jwt' },
    },
  }

  await assert.rejects(rejectResponse(errAxiosHeaders))
  await assert.rejects(rejectResponse(errPlainHeaders))
  await assert.rejects(rejectResponse(errPlainHeaders))

  assert.equal(storage.has('token'), false)
  assert.equal(storage.has('username'), false)
  assert.equal(redirects.length, 1)
  assert.equal(redirects[0], '/login?redirect=' + encodeURIComponent('/subscriptions?tab=active#list'))
})

test('Phase 79B #6: 智能搜索读取响应体 warnings 与 X-Source-Warnings 响应头并去重展示', async () => {
  let smartResp = {
    data: {
      items: [{ title: 'Frieren 01', magnet: 'magnet:?xt=urn:btih:abc', source: 'Mikan' }],
      expanded_queries: ['Frieren', '葬送的芙莉莲'],
      used_ai: true,
      warnings: ['Nyaa: cooldown', { source: 'ACG.RIP', reason: 'timeout' }],
    },
    headers: {
      'x-source-warnings': encodeURIComponent(JSON.stringify(['Nyaa: cooldown', 'AnimeTosho: 502'])),
    },
  }
  const mockRequest = {
    async post(url) {
      assert.equal(url, '/search/smart')
      return smartResp
    },
    async get() {
      return { data: [] }
    },
  }
  const { useSearchEngine } = loadTranspiledTs(
    'src/composables/useSearchEngine.ts',
    {
      '../utils/request': { __esModule: true, default: mockRequest },
      '../utils/clipboard': { copyToClipboard: async () => true },
    },
    {
      localStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
    },
  )
  const engine = useSearchEngine({
    t: (k) => k,
    locale: ref('zh'),
    batchProcessing: ref(false),
    exitBatchMode: () => {},
    focusSearchInput: () => {},
  })
  engine.smartSearch.value = true
  engine.query.value = 'Frieren'
  await engine.handleSearch()
  assert.equal(engine.results.value.length, 1)
  assert.deepEqual(
    [...engine.sourceWarnings.value],
    ['Nyaa: cooldown', 'ACG.RIP: timeout', 'AnimeTosho: 502'],
  )

  // 仅 X-Source-Warnings 头也可解析
  smartResp = {
    data: { items: [], expanded_queries: ['Frieren'], used_ai: false },
    headers: { 'X-Source-Warnings': '["Mikan: timeout"]' },
  }
  await engine.handleSearch()
  assert.deepEqual([...engine.sourceWarnings.value], ['Mikan: timeout'])

  // 清空查询时清空 warnings
  engine.clearQuery()
  assert.deepEqual([...engine.sourceWarnings.value], [])
})
