import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import { view } from './view.mjs'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)

function stripHtmlComments(src) {
  return src.replace(/<!--[\s\S]*?-->/g, '')
}

test('Phase 20: NotificationCenterPanel 抽离 useNotificationCenter 且保留全部契约与 defineExpose', () => {
  assert.ok(existsSync(new URL('../src/composables/useNotificationCenter.ts', import.meta.url)))
  const panelSrc = read('src/components/NotificationCenterPanel.vue')
  const lineCount = panelSrc.trimEnd().split('\n').length
  assert.ok(lineCount < 420, `NotificationCenterPanel.vue 应瘦身至 <420 行，当前 ${lineCount}`)
  assert.ok(panelSrc.includes('useNotificationCenter'), '应复用 useNotificationCenter composable')
  assert.ok(panelSrc.includes('defineExpose('), '应保留 defineExpose')
  assert.ok(panelSrc.includes('NotificationEditorModal'), '应保留 NotificationEditorModal 挂载')
  assert.ok(panelSrc.includes('data-testid="notify-center-retry"'), '应保留重试按钮标记')
  assert.ok(panelSrc.includes('data-testid="notify-center-skeleton"'), '应保留骨架屏标记')
  assert.ok(panelSrc.includes('stopQQBindPolling(true)'), '卸载时应清理 QQ 绑定轮询')

  const tpl = parse(panelSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(tpl)), false, 'NotificationCenterPanel 模板不得含硬编码中文')
})

const flush = () => new Promise(resolve => setImmediate(resolve))

test('Phase 20: useNotificationCenter 挂载/卸载时正确清理 QQ 轮询与构建 payload', async () => {
  let cleared = 0
  let intervalCb = null
  const req = {
    async get() {
      return { data: { channels: [], cooldown_seconds: 900, event_types: [] } }
    },
    async post(path) {
      if (path === '/notifications/qq/bind/start') {
        return { data: { session_id: 's1', qr_image: 'data:image/png;base64,abc', qr_url: 'https://example.com/qr' } }
      }
      return { data: { state: 'waiting' } }
    },
  }

  const { component, mounted, unmounted } = view('components/NotificationCenterPanel', req, {
    globals: {
      setInterval: fn => {
        intervalCb = fn
        return 42
      },
      clearInterval: id => {
        if (id === 42) cleared += 1
      },
    },
  })
  await Promise.all(mounted.map(fn => fn()))
  await flush()
  assert.equal(component.cooldownSeconds.value, 900)

  await component.startQQBind()
  assert.equal(component.qqBindPhase.value, 'waiting')
  assert.equal(typeof intervalCb, 'function')

  component.onChannelTypeChange('webhook')
  assert.equal(component.qqBindPhase.value, 'idle')
  assert.ok(cleared >= 1, '切换渠道类型应清理轮询定时器')

  component.formName.value = 'Hook'
  component.formConfig.value.url = 'https://example.com/hook'
  component.addHeaderRow()
  component.formHeaders.value[0].key = 'X-Test'
  component.formHeaders.value[0].value = 'ok'
  const payload = component.buildConfigPayload()
  assert.equal(payload.url, 'https://example.com/hook')
  assert.equal(payload.headers['X-Test'], 'ok')
  assert.equal(Object.keys(payload.headers).length, 1)

  await component.startQQBind()
  unmounted.forEach(fn => fn())
  assert.ok(cleared >= 2, '卸载组件应清理轮询定时器')
})

test('Phase 20: SubscriptionDetail 抽离 3 个子区块组件且模板零硬编码中文、无破坏契约', () => {
  const children = [
    'src/components/subscription/SubscriptionDetailCover.vue',
    'src/components/subscription/SubscriptionDetailStalledBanner.vue',
    'src/components/subscription/SubscriptionDetailFilters.vue',
  ]
  for (const rel of children) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }

  const coverSrc = read('src/components/subscription/SubscriptionDetailCover.vue')
  assert.ok(coverSrc.includes('@error="imgFailed = true"'), '封面组件应支持加载失败降级')
  assert.ok(coverSrc.includes('data-testid="subscription-detail-cover-fallback"'), '封面组件应包含占位 fallback')

  const detailSrc = read('src/views/SubscriptionDetail.vue')
  for (const tag of [
    '<SubscriptionDetailCover',
    '<SubscriptionDetailStalledBanner',
    '<SubscriptionDetailFilters',
  ]) {
    assert.ok(detailSrc.includes(tag), `SubscriptionDetail.vue 应挂载 ${tag}`)
  }
  const tpl = parse(detailSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(tpl)), false, 'SubscriptionDetail.vue 模板不得含硬编码中文')
})
