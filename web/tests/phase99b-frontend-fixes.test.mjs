import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { computed, nextTick, reactive, ref } from 'vue'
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
    URL,
    AbortController,
    ...globals,
  })
  return modExports
}

test('Phase 99B P1-1: useSubscriptionCover uses request.get(/schedule/hd-cover) with params instead of bare fetch', async () => {
  const calls = []
  let fetchCalled = false
  const requestMock = {
    get: async (url, config) => {
      calls.push({ url, config })
      return { data: { cover_url: 'https://cdn.example/hd.jpg' } }
    },
  }
  const { useSubscriptionCover } = loadTranspiledTs(
    'src/composables/useSubscriptionCover.ts',
    { '../utils/request': { __esModule: true, default: requestMock } },
    {
      window: { location: { origin: 'https://anigo.example' } },
      fetch: async () => {
        fetchCalled = true
        throw new Error('bare fetch must not be called')
      },
    },
  )

  const sub = reactive({
    id: 1,
    title_cn: '葬送的芙莉莲',
    title_en: 'Frieren',
    title_jp: '',
    cover_url: '',
  })
  const cover = useSubscriptionCover(() => sub)
  await nextTick()
  await new Promise((r) => setTimeout(r, 10))

  assert.equal(fetchCalled, false)
  assert.equal(calls.length, 1)
  assert.equal(calls[0].url, '/schedule/hd-cover')
  assert.deepEqual(JSON.parse(JSON.stringify(calls[0].config)), { params: { title: '葬送的芙莉莲' } })
  assert.ok(cover.coverSrc.value.includes(encodeURIComponent('https://cdn.example/hd.jpg')))
})

test('Phase 99B P1-1: useSubscriptionCover ignores request errors gracefully', async () => {
  const requestMock = {
    get: async () => {
      throw new Error('401 Unauthorized')
    },
  }
  const { useSubscriptionCover } = loadTranspiledTs(
    'src/composables/useSubscriptionCover.ts',
    { '../utils/request': { __esModule: true, default: requestMock } },
    { window: { location: { origin: 'https://anigo.example' } } },
  )

  const sub = reactive({
    id: 2,
    title_cn: 'Test Anime',
    title_en: '',
    title_jp: '',
    cover_url: '',
  })
  const cover = useSubscriptionCover(() => sub)
  await nextTick()
  await new Promise((r) => setTimeout(r, 10))

  assert.equal(cover.coverSrc.value, '')
})

test('Phase 99B P2-1: exportTaskStrm forwards file_id and writes strmError when all items fail', async () => {
  const posts = []
  let nextPostData = {}
  const requestMock = {
    get: async () => ({ data: { auto_status: null } }),
    post: async (url, payload) => {
      posts.push({ url, payload })
      return { data: nextPostData }
    },
  }
  const { useCloud115Strm } = loadTranspiledTs('src/composables/useCloud115Strm.ts', {
    '../utils/request': { __esModule: true, default: requestMock },
  })
  const strm = useCloud115Strm({
    isCloud115: computed(() => true),
    busy: ref(false),
    t: (key, params) => `${key}:${JSON.stringify(params || {})}`,
  })

  // All failed -> strmError set, strmNotice empty, file_id forwarded
  nextPostData = {
    dry_run: false,
    total: 2,
    generated: 0,
    skipped: 0,
    failed: 2,
    items: [],
  }
  await strm.exportTaskStrm({ info_hash: 'hash1', file_id: ' fid-123 ', name: 'Show' }, false)
  assert.equal(posts.length, 1)
  assert.equal(posts[0].url, '/plugins/cloud-115/strm/export')
  assert.equal(posts[0].payload.file_id, 'fid-123')
  assert.equal(strm.strmNotice.value, '')
  assert.ok(strm.strmError.value.includes('settings.cloud115.strmExportDone'))

  // Partial / success without file_id -> omits file_id, sets strmNotice
  nextPostData = {
    dry_run: false,
    total: 2,
    generated: 1,
    skipped: 0,
    failed: 1,
    items: [],
  }
  await strm.exportTaskStrm({ info_hash: 'hash2', name: 'Show 2' }, false)
  assert.equal(posts.length, 2)
  assert.equal('file_id' in posts[1].payload, false)
  assert.ok(strm.strmNotice.value.includes('settings.cloud115.strmExportDone'))
  assert.equal(strm.strmError.value, '')
})

test('Phase 99B P2-3 & P2-5: toggleEnabled shows error toast; triggerHealCovers surfaces timed_out warning', async () => {
  const toasts = []
  let nextPut = async () => ({ data: {} })
  let nextPost = async () => ({ data: {} })
  const requestMock = {
    get: async () => ({ data: { total_subscriptions: 10, missing_count: 0, mikan_count: 0, total_needs_heal: 0 } }),
    put: async (...args) => nextPut(...args),
    post: async (...args) => nextPost(...args),
  }
  const { useSubscriptionsActions } = loadTranspiledTs(
    'src/composables/useSubscriptionsActions.ts',
    { '../utils/request': { __esModule: true, default: requestMock } },
    {
      window: {
        showToast: (msg, type) => toasts.push({ msg, type }),
      },
    },
  )

  const subs = ref([{ id: 7, enabled: true }])
  const error = ref('')
  const actions = useSubscriptionsActions({
    subs,
    error,
    t: (key, params) => `${key}${params ? ':' + JSON.stringify(params) : ''}`,
    fetchSubscriptions: async () => {},
    fetchDeletedSubscriptions: async () => {},
  })

  // P2-3: toggleEnabled failure triggers error toast
  nextPut = async () => {
    const err = new Error('Boom')
    err.response = { data: { error: '切换失败' } }
    throw err
  }
  await actions.toggleEnabled(subs.value[0])
  assert.equal(error.value, '切换失败')
  assert.equal(subs.value[0].enabled, true)
  assert.deepEqual(toasts[0], { msg: '切换失败', type: 'error' })

  // P2-5: triggerHealCovers surfaces timed_out warning
  nextPost = async () => ({
    data: { checked: 5, healed: 2, failed: 0, remaining: 3, timed_out: true },
  })
  await actions.triggerHealCovers()
  assert.equal(actions.coverHealResult.value.timed_out, true)
  assert.ok(toasts[1].msg.includes('subs.healCovers.timedOutWarning'))
  assert.equal(toasts[1].type, 'info')

  // Banner template & locales include timedOutWarning
  assert.ok(read('src/components/subscription/SubscriptionsStatusBanners.vue').includes('subs.healCovers.timedOutWarning'))
  assert.ok(read('src/locales/zh.ts').includes('timedOutWarning:'))
  assert.ok(read('src/locales/en.ts').includes('timedOutWarning:'))
})

test('Phase 99B P2-6: applySyncConfigView stores env_overridden and MediaSyncSection renders notice', () => {
  const { applySyncConfigView } = loadTranspiledTs('src/composables/useMediaSyncCleanup.ts', {
    '../utils/request': { __esModule: true, default: {} },
    'vue-i18n': { useI18n: () => ({ t: (k) => k }) },
  })

  const syncForm = reactive({
    adapter: 'disabled',
    url: '',
    token: '',
    token_configured: false,
    username: '',
    password: '',
    password_configured: false,
    user_id: '',
    sqlite_path: '',
    watched_threshold: 85,
    sync_enabled: false,
    sync_direction: 'bidirectional',
    sync_interval: '30m',
    bgm_token_check_interval: '6h',
    history_count: 0,
    env_overridden: [],
  })

  applySyncConfigView(syncForm, { adapter: 'emby', env_overridden: ['url', 'token', ''] })
  assert.deepEqual(syncForm.env_overridden, ['url', 'token'])

  applySyncConfigView(syncForm, { adapter: 'emby' })
  assert.deepEqual(JSON.parse(JSON.stringify(syncForm.env_overridden)), [])

  const section = read('src/components/MediaSyncSection.vue')
  assert.ok(section.includes('media-sync-env-overridden-banner'))
  assert.ok(section.includes('settings.syncCleanup.envOverriddenNotice'))
  assert.ok(read('src/locales/zh.ts').includes('envOverriddenNotice:'))
  assert.ok(read('src/locales/en.ts').includes('envOverriddenNotice:'))
})
