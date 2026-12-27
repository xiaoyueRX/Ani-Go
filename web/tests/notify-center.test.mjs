import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { view } from './view.mjs'

const flush = () => new Promise(resolve => setImmediate(resolve))

test('NotificationCenterPanel 支持渠道 CRUD、热切换开关、测试推送与冷却窗口热更新', async () => {
  const calls = []
  let channels = [
    {
      id: 1,
      name: 'Ops Webhook',
      type: 'webhook',
      enabled: true,
      config: { url: 'https://example.com/hook', secret: '********' },
      configured_secrets: ['secret'],
      endpoint_hint: 'https://example.com',
      events: ['media.imported', 'fault.bgm_token_401'],
    },
  ]

  const req = {
    async get(path) {
      calls.push(['GET', path])
      if (path === '/notifications/channels') {
        return {
          data: {
            channels,
            cooldown_seconds: 1800,
            event_types: [
              { type: 'media.imported', category: 'media', default_severity: 'info', label_zh: '新番入库', label_en: 'Media Imported' },
              { type: 'media.washed', category: 'media', default_severity: 'info', label_zh: '自动洗版替换', label_en: 'Auto Wash Replaced' },
              { type: 'relay.transferred', category: 'relay', default_severity: 'info', label_zh: '慢种中转回传', label_en: 'Relay Transferred' },
              { type: 'fault.bgm_token_401', category: 'fault', default_severity: 'error', label_zh: 'BGM Token 失效 (401)', label_en: 'BGM Token Invalid (401)' },
              { type: 'fault.not_in_qb', category: 'fault', default_severity: 'warning', label_zh: '推送种子不在 qB', label_en: 'Torrent Missing in qB' },
              { type: 'fault.queue_stalled', category: 'fault', default_severity: 'warning', label_zh: '队列堵塞 / 死种', label_en: 'Queue Stalled / Dead Torrent' },
              { type: 'system.test', category: 'system', default_severity: 'info', label_zh: '测试事件', label_en: 'Test Event' },
            ],
          },
        }
      }
      throw new Error('unexpected GET ' + path)
    },
    async post(path, body) {
      calls.push(['POST', path, body])
      if (path === '/notifications/channels') {
        const created = { id: 2, ...body, configured_secrets: ['bot_token'], endpoint_hint: 'https://api.telegram.org' }
        channels = [...channels, created]
        return { data: created }
      }
      if (path === '/notifications/channels/1/test') {
        return {
          data: {
            success: true,
            channel_id: 1,
            channel_name: 'Ops Webhook',
            channel_type: 'webhook',
            event_type: 'system.test',
            latency_ms: 18,
          },
        }
      }
      throw new Error('unexpected POST ' + path)
    },
    async put(path, body) {
      calls.push(['PUT', path, body])
      if (path === '/notifications/channels/1') {
        channels = channels.map(ch => (ch.id === 1 ? { ...ch, ...body } : ch))
        return { data: channels.find(ch => ch.id === 1) }
      }
      if (path === '/notifications/config') {
        return { data: { cooldown_seconds: body.cooldown_seconds } }
      }
      throw new Error('unexpected PUT ' + path)
    },
    async delete(path) {
      calls.push(['DELETE', path])
      channels = channels.filter(ch => ch.id !== 2)
      return { data: { deleted: true, id: 2 } }
    },
  }

  const { component, mounted, notices } = view('components/NotificationCenterPanel', req)
  await Promise.all(mounted.map(fn => fn()))
  await flush()

  assert.equal(component.channels.value.length, 1)
  assert.equal(component.cooldownSeconds.value, 1800)

  // 热切换关闭渠道 1
  await component.toggleChannel(component.channels.value[0])
  assert.equal(component.channels.value[0].enabled, false)

  // 发送测试推送
  await component.testChannel(component.channels.value[0])
  assert.equal(component.testFeedback.value[1].success, true)
  assert.equal(component.testFeedback.value[1].latency_ms, 18)

  // 热更新冷却窗口为 600s
  component.cooldownSeconds.value = 600
  await component.saveCooldown()
  assert.equal(component.cooldownSeconds.value, 600)

  // 新增 Telegram 渠道
  component.openCreateModal()
  component.formName.value = 'Personal TG'
  component.onChannelTypeChange('telegram')
  component.formConfig.value.bot_token = '123:mock'
  component.formConfig.value.chat_id = '-100123'
  component.selectEventPreset('faults')
  await component.submitChannel()
  assert.equal(component.channels.value.length, 2)
  assert.equal(component.channels.value[1].type, 'telegram')
  assert.deepEqual(component.channels.value[1].events, ['fault.bgm_token_401', 'fault.not_in_qb', 'fault.queue_stalled'])

  // 删除新增渠道
  await component.removeChannel(component.channels.value[1])
  assert.equal(component.channels.value.length, 1)
  assert.ok(notices.some(n => n.type === 'success'))
  assert.ok(calls.some(c => c[0] === 'POST' && c[1] === '/notifications/channels/1/test'))
})

test('AlertCenterDrawer 拉取未读数、站内告警列表并支持单条与全部标记已读', async () => {
  const storage = new Map([['token', 'mock-jwt-token']])
  let alerts = [
    { id: 10, event_type: 'fault.bgm_token_401', severity: 'error', title: 'BGM 401', message: 'token expired', is_read: false, created_at: '2026-12-27T09:00:00Z' },
    { id: 9, event_type: 'media.imported', severity: 'info', title: 'Imported', message: 'ep 1', is_read: false, created_at: '2026-12-27T08:00:00Z' },
  ]
  const req = {
    async get(path) {
      if (path === '/notifications/alerts/unread-count') {
        return { data: { unread_count: alerts.filter(a => !a.is_read).length } }
      }
      if (path.startsWith('/notifications/alerts?')) {
        const unreadOnly = path.includes('unread_only=true')
        const list = unreadOnly ? alerts.filter(a => !a.is_read) : alerts
        return { data: { alerts: list, total: list.length, unread_count: alerts.filter(a => !a.is_read).length } }
      }
      throw new Error('unexpected GET ' + path)
    },
    async post(path) {
      if (path === '/notifications/alerts/10/read') {
        alerts = alerts.map(a => (a.id === 10 ? { ...a, is_read: true } : a))
        return { data: { id: 10, is_read: true, unread_count: alerts.filter(a => !a.is_read).length } }
      }
      if (path === '/notifications/alerts/read-all') {
        alerts = alerts.map(a => ({ ...a, is_read: true }))
        return { data: { updated: 1, unread_count: 0 } }
      }
      throw new Error('unexpected POST ' + path)
    },
  }

  const { component, mounted, emitted } = view('components/AlertCenterDrawer', req, {
    storage,
    props: { open: true },
  })
  await Promise.all(mounted.map(fn => fn()))
  await flush()
  assert.equal(component.unreadCount.value, 2)

  await component.fetchAlerts()
  assert.equal(component.alerts.value.length, 2)

  await component.markRead(component.alerts.value[0])
  assert.equal(component.unreadCount.value, 1)
  assert.equal(component.alerts.value[0].is_read, true)

  await component.markAllRead()
  assert.equal(component.unreadCount.value, 0)
  assert.ok(component.alerts.value.every(a => a.is_read))
  assert.ok(emitted.some(e => e[0] === 'unread-change' && e[1] === 0))
})

test('中英文 i18n 包含全部 7 类事件、5 类渠道及设置与告警抽屉键', () => {
  const zh = readFileSync(new URL('../src/locales/zh.ts', import.meta.url), 'utf8')
  const en = readFileSync(new URL('../src/locales/en.ts', import.meta.url), 'utf8')
  const requiredTokens = [
    'notifications:',
    'notifyCenter:',
    'media.imported',
    'media.washed',
    'relay.transferred',
    'fault.bgm_token_401',
    'fault.not_in_qb',
    'fault.queue_stalled',
    'system.test',
    'webhook:',
    'telegram:',
    'wecom:',
    'feishu:',
    'bark:',
    'qqbot:',
  ]
  for (const token of requiredTokens) {
    assert.ok(zh.includes(token), `zh.ts missing ${token}`)
    assert.ok(en.includes(token), `en.ts missing ${token}`)
  }
})
