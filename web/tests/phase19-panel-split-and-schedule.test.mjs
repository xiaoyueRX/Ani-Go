import test from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { view } from './view.mjs'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))
const root = resolve(__dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

function extractTemplate(src) {
  const m = src.match(/<template>([\s\S]*?)<\/template>/)
  return m ? m[1] : ''
}

function stripHtmlComments(tpl) {
  return tpl.replace(/<!--[\s\S]*?-->/g, '')
}

test('Phase 19: MediaSyncCleanupPanel 瘦身至 <500 行、拆分子组件与 composable 并保留契约', () => {
  const panel = read('src/components/MediaSyncCleanupPanel.vue')
  const cleanupSec = read('src/components/SeedCleanupSection.vue')
  const composable = read('src/composables/useMediaSyncCleanup.ts')

  const lines = panel.split('\n').length
  assert.ok(lines < 500, `MediaSyncCleanupPanel.vue 应 <500 行，当前 ${lines} 行`)
  assert.ok(panel.includes('useMediaSyncCleanup'), '应引入 useMediaSyncCleanup')
  assert.ok(panel.includes('MediaSyncSection'), '应挂载 MediaSyncSection')
  assert.ok(panel.includes('SeedCleanupSection'), '应挂载 SeedCleanupSection')
  assert.ok(composable.includes('Promise.allSettled'), 'loadAll 应使用 Promise.allSettled 局部降级')
  assert.ok(cleanupSec.includes('cleanupForm.max_batch'), 'SeedCleanupSection 应暴露 cleanupForm.max_batch 输入框')
  assert.equal(typeof zh.settings.syncCleanup.maxBatch, 'string')
  assert.equal(typeof en.settings.syncCleanup.maxBatch, 'string')

  for (const marker of ['v2-panel-muted', 'animate-pulse', 'data-testid="media-sync-retry"', "$t('settings.syncCleanup.cleanupEmpty')"]) {
    assert.ok(panel.includes(marker), `MediaSyncCleanupPanel.vue 必须保留 ${marker}`)
  }
})

test('Phase 19: useMediaSyncCleanup 支持 Promise.allSettled 局部降级、独立重试与 Escape 关闭确认条', async () => {
  let failSync = true
  const req = {
    get: async (url) => {
      if (url === '/bgm/token/status') {
        return { data: { status: 'valid', configured: true, username: 'tester' } }
      }
      if (url === '/mediasync/config') {
        if (failSync) throw { response: { data: { error: 'mediasync offline' } } }
        return { data: { adapter: 'emby', url: 'http://emby:8096', sync_enabled: true } }
      }
      if (url === '/seedcleanup/config') {
        return { data: { enabled: true, dry_run: true, max_batch: 35 } }
      }
      throw new Error(`unexpected GET ${url}`)
    },
  }

  const { component: c, mounted } = view('components/MediaSyncCleanupPanel', req)
  for (const fn of mounted) await fn()

  assert.equal(c.bgmStatus.value.status, 'valid')
  assert.equal(c.cleanupForm.max_batch, 35)
  assert.equal(c.syncError.value, 'mediasync offline')
  assert.equal(c.panelError.value, 'mediasync offline')

  failSync = false
  await c.fetchSyncConfig()
  assert.equal(c.syncError.value, '')
  assert.equal(c.panelError.value, '')
  assert.equal(c.syncForm.adapter, 'emby')

  c.showExecuteConfirm.value = true
  c.handleExecuteConfirmKeydown({ key: 'Enter' })
  assert.equal(c.showExecuteConfirm.value, true)
  c.handleExecuteConfirmKeydown({ key: 'Escape' })
  assert.equal(c.showExecuteConfirm.value, false)
})

test('Phase 19: AutoWashPanel 瘦身至 <550 行、拆分子组件与 composable 且模板零硬编码中文', () => {
  const panel = read('src/components/AutoWashPanel.vue')
  const tester = read('src/components/AutoWashScoreTester.vue')
  const auditPanel = read('src/components/AutoWashAuditPanel.vue')
  const composable = read('src/composables/useAutoWash.ts')

  const lines = panel.split('\n').length
  assert.ok(lines < 550, `AutoWashPanel.vue 应 <550 行，当前 ${lines} 行`)
  assert.ok(panel.includes('useAutoWash'), '应引入 useAutoWash')
  assert.ok(panel.includes('AutoWashScoreTester'), '应挂载 AutoWashScoreTester')
  assert.ok(panel.includes('AutoWashAuditPanel'), '应挂载 AutoWashAuditPanel')
  assert.ok(tester.includes('testerGroupLabel'), 'AutoWashScoreTester 应暴露 testGroupName 输入框')
  assert.ok(auditPanel.includes('data-testid="auto-wash-audits-skeleton"'), 'AutoWashAuditPanel 应含首次加载骨架屏')
  assert.ok(composable.includes('onUnmounted'), 'useAutoWash 应在卸载时清理定时器')

  for (const [name, src] of [
    ['AutoWashPanel.vue', panel],
    ['AutoWashScoreTester.vue', tester],
    ['AutoWashAuditPanel.vue', auditPanel],
  ]) {
    const tpl = stripHtmlComments(extractTemplate(src))
    const cjk = tpl.match(/[\u4e00-\u9fff]+/g) || []
    assert.deepEqual(cjk, [], `${name} 模板不应包含硬编码中文，发现: ${cjk.join(', ')}`)
  }

  const panelBundle = panel + '\n' + read('src/components/AutoWashStates.vue')
  for (const marker of [
    'v2-panel-muted',
    'animate-pulse',
    'auto-wash-config-retry',
    'auto-wash-audits-retry',
    "t('settings.washTab.auditEmpty')",
    "t('settings.washTab.rulesEmpty')",
  ]) {
    assert.ok(panelBundle.includes(marker), `AutoWashPanel.vue 必须保留 ${marker}`)
  }
})

test('Phase 19: useAutoWash 卸载时清理 configSaved 定时器、moveSubgroup 边界安全且支持两步确认', async () => {
  let clearedId = null
  const fakeTimerId = 4242
  const posts = []
  const { component: c, unmounted } = view('components/AutoWashPanel', {
    put: async (_url, payload) => ({ data: { config: payload } }),
    post: async (url) => {
      posts.push(url)
      return { data: { id: 9, status: 'cleaned' } }
    },
    get: async () => ({ data: { items: [], total: 0, pending_cleanup_count: 0, stats: {} } }),
  }, {
    globals: {
      setTimeout: () => fakeTimerId,
      clearTimeout: (id) => { clearedId = id },
    },
  })

  await c.saveConfig()
  assert.equal(c.configSaved.value, true)
  for (const fn of unmounted) fn()
  assert.equal(clearedId, fakeTimerId, '卸载时应清理 configSaved 定时器')

  const firstBefore = c.config.value.subgroup_weights[0].name
  c.moveSubgroup(0, -1)
  assert.equal(c.config.value.subgroup_weights[0].name, firstBefore)
  c.moveSubgroup(0, 1)
  assert.equal(c.config.value.subgroup_weights[1].name, firstBefore)

  await c.requestImmediateCleanup(9)
  assert.equal(c.confirmingCleanupId.value, 9)
  assert.equal(posts.length, 0)
  await c.requestImmediateCleanup(9)
  assert.equal(c.confirmingCleanupId.value, null)
  assert.equal(posts[0], '/wash/audits/9/cleanup')
})

test('Phase 19: Schedule.vue 支持强制刷新、偶数骨架屏双行占位与 375px 防挤压', () => {
  const src = read('src/views/Schedule.vue') + '\n' + read('src/components/schedule/ScheduleToolbar.vue') + '\n' + read('src/components/schedule/ScheduleSkeleton.vue')
  assert.ok(src.includes('fetchSchedule(false, true)'), '顶部刷新按钮应支持强制刷新 fetchSchedule(false, true)')
  assert.ok(src.includes('v-for="j in 6"'), '骨架屏在 grid-cols-2 下应对齐偶数张')
  assert.ok(src.includes('max-w-full') && src.includes('truncate'), '默认字幕组按钮应防 375px 溢出')
  assert.ok(src.includes('flex-col sm:flex-row'), '批量订阅底栏与错误提示条应适配 375px 折行')
  assert.ok(existsSync(resolve(root, 'src/composables/useMediaSyncCleanup.ts')))
  assert.ok(existsSync(resolve(root, 'src/composables/useAutoWash.ts')))
})
