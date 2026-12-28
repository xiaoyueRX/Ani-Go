import assert from 'node:assert/strict'
import { test } from 'node:test'
import { view } from './view.mjs'
import { isDownloaderUnavailableError } from '../src/composables/useDownloadsPolling.ts'

function mountSubscriptionsWithSSE(t) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const sources = []
  const warnings = []
  let getCalls = 0
  class EventSource {
    closed = false
    onmessage = null
    onerror = null
    constructor() { sources.push(this) }
    close() { this.closed = true }
    emitMessage(data) { this.onmessage?.({ data }) }
    disconnect() { this.onerror?.() }
  }
  const doc = new EventTarget()
  doc.hidden = false
  const { component, mounted, unmounted } = view('views/Subscriptions', {
    get: async () => {
      getCalls++
      return { data: [] }
    },
  }, {
    globals: {
      document: doc,
      EventSource,
      setTimeout,
      clearTimeout,
      console: { ...console, warn: (...args) => warnings.push(args.join(' ')) },
    },
  })
  mounted.forEach(fn => fn())
  return {
    component,
    sources,
    warnings,
    getCalls: () => getCalls,
    leave: () => unmounted.forEach(fn => fn()),
  }
}

test('Phase 24: malformed SSE JSON is ignored without throwing', t => {
  const { component, sources, warnings, leave } = mountSubscriptionsWithSSE(t)
  assert.equal(sources.length, 1)
  assert.doesNotThrow(() => sources[0].emitMessage('{not valid json'))
  assert.doesNotThrow(() => sources[0].emitMessage('null'))
  assert.equal(component.taskCenter.value.logs.length, 0)
  assert.equal(warnings.length, 1)
  leave()
})

test('Phase 24: unmount guard blocks late setupEventStream and reconnect', t => {
  const { component, sources, leave } = mountSubscriptionsWithSSE(t)
  assert.equal(sources.length, 1)
  leave()
  assert.ok(sources[0].closed)
  component.setupEventStream()
  assert.equal(sources.length, 1, 'setupEventStream after unmount must not open a new EventSource')
  t.mock.timers.tick(15000)
  assert.equal(sources.length, 1)
})

const flush = () => new Promise(resolve => setImmediate(resolve))

test('Phase 24: supplement.progress relies only on structured stage field', async t => {
  const { component, sources, getCalls, leave } = mountSubscriptionsWithSSE(t)
  await flush()
  const baselineCalls = getCalls()

  // Unstructured Chinese-only messages without stage must be ignored
  sources[0].emitMessage(JSON.stringify({
    Type: 'supplement.progress',
    Payload: { title: 'Test A', message: '已添加下载: EP01' },
  }))
  sources[0].emitMessage(JSON.stringify({
    Type: 'supplement.progress',
    Payload: { title: 'Test B', message: '获取到 3 个历史种子' },
  }))
  await flush()
  assert.equal(component.taskCenter.value.logs.length, 0)
  assert.equal(getCalls(), baselineCalls)

  // Structured fetched stage logs without triggering a list refresh
  sources[0].emitMessage(JSON.stringify({
    Type: 'supplement.progress',
    Payload: { title: 'Test C', stage: 'fetched', message: 'Found 3 candidates' },
  }))
  await flush()
  assert.equal(component.taskCenter.value.logs.length, 1)
  assert.equal(getCalls(), baselineCalls)

  // Structured added stage logs and triggers a list refresh
  sources[0].emitMessage(JSON.stringify({
    Type: 'supplement.progress',
    Payload: { title: 'Test D', stage: 'added', message: 'Added EP01' },
  }))
  await flush()
  assert.equal(component.taskCenter.value.logs.length, 2)
  assert.equal(getCalls(), baselineCalls + 1)

  // Structured download_added alias also refreshes
  sources[0].emitMessage(JSON.stringify({
    Type: 'supplement.progress',
    Payload: { title: 'Test E', stage: 'download_added', message: 'Added EP02' },
  }))
  await flush()
  assert.equal(component.taskCenter.value.logs.length, 3)
  assert.equal(getCalls(), baselineCalls + 2)

  leave()
})

test('Phase 24: downloader error classifier prioritizes status/code with legacy fallback', () => {
  assert.equal(isDownloaderUnavailableError('', null, ''), false)
  assert.equal(isDownloaderUnavailableError('Bad gateway', 502, ''), true)
  assert.equal(isDownloaderUnavailableError('Unavailable', 503, ''), true)
  assert.equal(isDownloaderUnavailableError('Offline', 500, 'DOWNLOADER_UNCONFIGURED'), true)
  assert.equal(isDownloaderUnavailableError('Offline', 500, 'DOWNLOADER_UNREACHABLE'), true)
  assert.equal(isDownloaderUnavailableError('connection refused', 500, ''), true)
  assert.equal(isDownloaderUnavailableError('下载器未配置', 500, ''), true)
  assert.equal(isDownloaderUnavailableError('Invalid query parameter', 400, 'BAD_REQUEST'), false)
})

test('Phase 24: Downloads polling cleans up interval and visibility listener on unmount', async t => {
  t.mock.timers.enable({ apis: ['setInterval'] })
  let calls = 0
  const doc = new EventTarget()
  doc.hidden = false
  const { mounted, unmounted } = view('views/Downloads', {
    get: async () => {
      calls++
      return { data: [] }
    },
  }, {
    globals: {
      document: doc,
      setInterval,
      clearInterval,
    },
  })

  mounted.forEach(fn => fn())
  await flush()
  assert.equal(calls, 1)

  t.mock.timers.tick(4000)
  await flush()
  assert.equal(calls, 2)

  doc.hidden = true
  t.mock.timers.tick(4000)
  await flush()
  assert.equal(calls, 2, 'hidden document must skip polling')

  doc.hidden = false
  unmounted.forEach(fn => fn())
  t.mock.timers.tick(12000)
  await flush()
  assert.equal(calls, 2, 'unmounted view must stop polling')
})
