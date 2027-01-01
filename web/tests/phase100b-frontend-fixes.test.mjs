import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { computed, ref } from 'vue'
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

test('Phase 100B-1: Bangumi subject modal preserves episodes_error and renders warning without breaking legacy responses', async () => {
  const responses = [
    {
      anime: { id: '123', title_cn: 'Test Anime', year: 2026, total_eps: 12, description: 'desc', cover_url: '' },
      episodes: [],
      episodes_error: 'upstream timeout',
    },
    {
      anime: { id: '456', title_cn: 'Legacy Anime', year: 2025, total_eps: 12, description: 'legacy', cover_url: '' },
      episodes: [],
    },
  ]
  const requestMock = {
    get: async () => ({ data: responses.shift() }),
    post: async () => ({ data: {} }),
  }
  const { useScheduleModal } = loadTranspiledTs(
    'src/composables/useScheduleModal.ts',
    {
      '../utils/request': { __esModule: true, default: requestMock },
      '../utils/subscriptionRules': {
        __esModule: true,
        evaluateSubgroupSubmission: () => ({ action: 'submit', groups: [], usedDefaults: false }),
        resolveMikanSelectionPayload: () => ({}),
      },
    },
    { window: { showToast: () => {} } },
  )
  const modal = useScheduleModal({
    t: (k) => k,
    router: { push: () => {} },
    isAuthenticated: ref(false),
    defaultSubgroups: ref([]),
    subscribedIds: ref({}),
    currentSubgroupSet: ref(new Set()),
    customSubgroupInput: ref(''),
    defaultSubgroupPickerOpen: ref(false),
    resolveSubscribedId: () => null,
    registerSubId: () => {},
  })

  await modal.handleItemClick({ title: 'Test Anime', bangumi_id: '123', source: 'BGM.tv' })
  assert.equal(modal.selectedMetadata.value?.episodes_error, 'upstream timeout')
  assert.equal(modal.metaError.value, '')

  await modal.handleItemClick({ title: 'Legacy Anime', bangumi_id: '456', source: 'BGM.tv' })
  assert.equal(modal.selectedMetadata.value?.episodes_error, undefined)
  assert.equal(modal.metaError.value, '')

  const modalVue = read('src/components/schedule/ScheduleDetailModal.vue')
  assert.ok(modalVue.includes('schedule-detail-episodes-error'))
  assert.ok(modalVue.includes('selectedMetadata?.episodes_error'))
  assert.ok(modalVue.includes('schedule.modal.episodesLoadFailed'))
  assert.ok(read('src/locales/zh.ts').includes('episodesLoadFailed:'))
  assert.ok(read('src/locales/en.ts').includes('episodesLoadFailed:'))
})

test('Phase 100B-2: SeedCleanupReport supports watched_sync_warning and renders alert banner with i18n', () => {
  const composable = read('src/composables/useMediaSyncCleanup.ts')
  assert.ok(composable.includes('watched_sync_warning?: string'))
  const cardVue = read('src/components/SeedCleanupReportCard.vue')
  assert.ok(cardVue.includes('cleanup-watched-sync-warning'))
  assert.ok(cardVue.includes('report.watched_sync_warning'))
  assert.ok(cardVue.includes('settings.syncCleanup.watchedSyncWarning'))
  assert.ok(read('src/locales/zh.ts').includes('watchedSyncWarning:'))
  assert.ok(read('src/locales/en.ts').includes('watchedSyncWarning:'))
})

test('Phase 100B-3: useSearchSubscribe directDownload and submitBatch emit error toast (never success) on 500/502 with Retry-After', async () => {
  const toasts = []
  let nextError = null
  const requestMock = {
    get: async () => ({ data: [] }),
    post: async () => {
      throw nextError
    },
  }
  const { useSearchSubscribe } = loadTranspiledTs(
    'src/composables/useSearchSubscribe.ts',
    {
      '../utils/request': { __esModule: true, default: requestMock },
      '../utils/subscriptionRules': {
        __esModule: true,
        evaluateSubgroupSubmission: () => ({ action: 'submit', groups: [], usedDefaults: false }),
        resolveMikanSelectionPayload: () => ({}),
      },
    },
    {
      window: {
        showToast: (msg, type) => toasts.push({ msg, type }),
      },
    },
  )
  const item = { title: 'Ep 01', magnet: 'magnet:?xt=urn:btih:abc', info_hash: 'abc' }
  const sub = useSearchSubscribe({
    t: (key, params) => `${key}${params ? ':' + JSON.stringify(params) : ''}`,
    filteredResults: computed(() => [item]),
    defaultSubgroups: ref([]),
  })

  // 502 with Retry-After and backend error message
  nextError = Object.assign(new Error('Request failed with status code 502'), {
    response: {
      status: 502,
      headers: { 'retry-after': '15' },
      data: { error: 'qBittorrent upstream bad gateway' },
    },
  })
  await sub.directDownload(item)
  assert.equal(toasts.length, 1)
  assert.equal(toasts[0].type, 'error')
  assert.ok(toasts[0].msg.includes('search.action.downloadDirectFailed'))
  assert.ok(toasts[0].msg.includes('qBittorrent upstream bad gateway'))
  assert.equal(toasts.some((t) => t.type === 'success'), false)

  // 500 in batch download
  toasts.length = 0
  sub.selectedItems.value = [item]
  nextError = Object.assign(new Error('Request failed with status code 500'), {
    response: {
      status: 500,
      headers: { 'retry-after': '30' },
      data: { error: 'internal error' },
    },
  })
  await sub.submitBatch('download')
  assert.equal(toasts.length, 1)
  assert.equal(toasts[0].type, 'error')
  assert.ok(toasts[0].msg.includes('search.action.batchIncomplete'))
  assert.equal(toasts.some((t) => t.type === 'success'), false)
})

test('Phase 100B-3: useDownloadsActions submitNewDownload emits error toast (never success) on 500/502 with Retry-After', async () => {
  const toasts = []
  let fetchCalled = 0
  let nextError = null
  const requestMock = {
    post: async () => {
      throw nextError
    },
    delete: async () => ({ data: {} }),
  }
  const { useDownloadsActions } = loadTranspiledTs(
    'src/composables/useDownloadsActions.ts',
    { '../utils/request': { __esModule: true, default: requestMock } },
    {
      window: {
        showToast: (msg, type) => toasts.push({ msg, type }),
      },
      confirm: () => true,
    },
  )
  const actions = useDownloadsActions({
    fetchDownloads: async () => { fetchCalled += 1 },
    t: (k) => k,
  })

  // 502 with Retry-After and backend error message
  actions.showAddModal.value = true
  actions.addUrl.value = 'magnet:?xt=urn:btih:deadbeef'
  nextError = Object.assign(new Error('Bad Gateway'), {
    response: {
      status: 502,
      headers: { 'retry-after': '10' },
      data: { error: '下载器网关超时' },
    },
  })
  await actions.submitNewDownload()
  assert.equal(actions.addError.value, '下载器网关超时')
  assert.equal(actions.showAddModal.value, true)
  assert.equal(fetchCalled, 0)
  assert.deepEqual(toasts, [{ msg: '下载器网关超时', type: 'error' }])

  // 500 without backend error message -> falls back to downloads.action.addFailed
  toasts.length = 0
  nextError = Object.assign(new Error('Internal Server Error'), {
    response: {
      status: 500,
      headers: { 'retry-after': '5' },
      data: {},
    },
  })
  await actions.submitNewDownload()
  assert.equal(actions.addError.value, 'downloads.action.addFailed')
  assert.deepEqual(toasts, [{ msg: 'downloads.action.addFailed', type: 'error' }])
  assert.equal(toasts.some((t) => t.type === 'success'), false)
})
