import assert from 'node:assert/strict'
import { test } from 'node:test'
import { view } from './view.mjs'

function subscriptionList(t, { token } = {}) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const sources = []
  class EventSource {
    closed = false
    url
    constructor(url) {
      this.url = url
      sources.push(this)
    }
    close() { this.closed = true }
    open() { this.onopen?.() }
    disconnect() { this.onerror?.() }
  }
  const storage = new Map()
  if (token) storage.set('token', token)
  const { mounted, unmounted } = view('views/Subscriptions', { get: async () => ({ data: [] }) }, {
    storage,
    globals: { document: new EventTarget(), EventSource, setTimeout, clearTimeout },
  })
  mounted.forEach(fn => fn())
  return { sources, leave: () => unmounted.forEach(fn => fn()) }
}

test('留在订阅页时断开的事件流会在五秒后重连一次', t => {
  const { sources, leave } = subscriptionList(t)
  assert.equal(sources.length, 1)
  sources[0].disconnect()
  assert.ok(sources[0].closed)
  t.mock.timers.tick(4999)
  assert.equal(sources.length, 1)
  t.mock.timers.tick(1)
  assert.equal(sources.length, 2)
  t.mock.timers.tick(5000)
  assert.equal(sources.length, 2)
  leave()
  assert.ok(sources[1].closed)
})

test('事件流断开后离开订阅页会取消尚未触发的重连', t => {
  const { sources, leave } = subscriptionList(t)
  sources[0].disconnect()
  t.mock.timers.tick(4999)
  leave()
  t.mock.timers.tick(10001)
  assert.equal(sources.length, 1, '离开后不应发起新的事件流连接')
})

test('连续断线按指数退避 5s -> 10s -> 20s -> 30s 上限，且 onopen 后归零并对 token 做 URL 编码', t => {
  const rawToken = 'abc+123/foo=bar&baz=1'
  const { sources, leave } = subscriptionList(t, { token: rawToken })
  assert.equal(sources.length, 1)
  assert.ok(
    sources[0].url.endsWith(`/api/events/stream?token=${encodeURIComponent(rawToken)}`),
    `期望 token 被正确 encodeURIComponent，实际: ${sources[0].url}`,
  )

  // 1st disconnect -> 5000ms
  sources[0].disconnect()
  t.mock.timers.tick(4999)
  assert.equal(sources.length, 1)
  t.mock.timers.tick(1)
  assert.equal(sources.length, 2)

  // 2nd disconnect -> 10000ms
  sources[1].disconnect()
  t.mock.timers.tick(9999)
  assert.equal(sources.length, 2)
  t.mock.timers.tick(1)
  assert.equal(sources.length, 3)

  // 3rd disconnect -> 20000ms
  sources[2].disconnect()
  t.mock.timers.tick(19999)
  assert.equal(sources.length, 3)
  t.mock.timers.tick(1)
  assert.equal(sources.length, 4)

  // 4th disconnect -> capped at 30000ms
  sources[3].disconnect()
  t.mock.timers.tick(29999)
  assert.equal(sources.length, 4)
  t.mock.timers.tick(1)
  assert.equal(sources.length, 5)

  // onopen resets backoff back to 5000ms
  sources[4].open()
  sources[4].disconnect()
  t.mock.timers.tick(4999)
  assert.equal(sources.length, 5)
  t.mock.timers.tick(1)
  assert.equal(sources.length, 6)

  leave()
  assert.ok(sources[5].closed)
})
