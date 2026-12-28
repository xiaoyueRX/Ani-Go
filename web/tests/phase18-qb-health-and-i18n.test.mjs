import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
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

test('Phase 18: QBHealthPanel.vue 瘦身至 <600 行、抽离 useQBHealthPanel 与骨架屏/重试按钮且模板零硬编码中文', () => {
  const panel = read('src/components/QBHealthPanel.vue')
  const statsGrid = read('src/components/QBHealthStatsGrid.vue')
  const composable = read('src/composables/useQBHealthPanel.ts')

  const lineCount = panel.split('\n').length
  assert.ok(lineCount < 600, `QBHealthPanel.vue 应 <600 行，当前 ${lineCount} 行`)
  assert.ok(panel.includes('useQBHealthPanel'), 'QBHealthPanel.vue 应引入 useQBHealthPanel')
  assert.ok(panel.includes('QBHealthStatsGrid'), 'QBHealthPanel.vue 应挂载 QBHealthStatsGrid')
  assert.ok(panel.includes('data-testid="qb-health-skeleton"'), 'QBHealthPanel.vue 应包含首次加载骨架屏')
  assert.ok(panel.includes('data-testid="qb-health-retry"'), 'QBHealthPanel.vue 应包含失败重试按钮')
  assert.ok(composable.includes('export function useQBHealthPanel'), 'useQBHealthPanel.ts 应导出 composable')

  for (const [name, src] of [
    ['QBHealthPanel.vue', panel],
    ['QBHealthStatsGrid.vue', statsGrid],
  ]) {
    const tpl = stripHtmlComments(extractTemplate(src))
    const cjk = tpl.match(/[\u4e00-\u9fff]+/g) || []
    assert.deepEqual(cjk, [], `${name} 模板不应包含硬编码中文，发现: ${cjk.join(', ')}`)
  }

  assert.equal(typeof zh.downloads.health.retry, 'string')
  assert.equal(typeof en.downloads.health.retry, 'string')
  assert.equal(typeof zh.downloads.health.loading, 'string')
  assert.equal(typeof en.downloads.health.loading, 'string')
})

test('Phase 18: useQBHealthPanel 错误恢复重试与状态徽章分级映射', async () => {
  let attempt = 0
  const { component: c } = view('components/QBHealthPanel', {
    get: async () => {
      attempt++
      if (attempt === 1) {
        throw { response: { status: 502, data: { error: 'qB unreachable' } } }
      }
      return {
        data: {
          downloader: 'qBittorrent',
          connected: true,
          connection_status: 'firewalled',
          version: 'v5.3.1',
          checked_at: '2026-12-28T05:00:00Z',
          download_speed: 0,
          upload_speed: 0,
          dht_nodes: 5,
          stats: {
            total: 2, active: 1, downloading: 1, seeding: 0, paused: 0,
            stalled: 1, stalled_upload: 0, error: 0, missing_files: 0, checking: 0,
            by_state: { downloading: 1, stalleddl: 1 },
          },
          disk: { source: 'local_fs', free_bytes: 5e9, free_gb: 5, threshold_gb: 10, warning: true, level: 'warning' },
          warnings: [],
        },
      }
    },
  })

  await c.fetchHealth()
  assert.equal(c.healthError.value, 'qB unreachable')
  assert.equal(c.health.value, null)

  await c.fetchHealth()
  assert.equal(c.healthError.value, '')
  assert.equal(c.connectionBadge.value.label, 'downloads.health.conn.firewalled')
  assert.equal(c.hasWarningAlert.value, true)
  assert.equal(c.hasCriticalAlert.value, false)
  assert.ok(c.diskBadgeClass.value.includes('amber'))
})

test('Phase 18: Downloads.vue 优先按结构化 HTTP 状态码/错误码识别下载器不可用并保留中文回退', async () => {
  let mode = 'status503'
  const { component: c } = view('views/Downloads', {
    get: async () => {
      if (mode === 'status503') {
        throw { response: { status: 503, data: { error: 'Service temporarily unavailable' } } }
      }
      if (mode === 'code') {
        throw { response: { status: 500, data: { code: 'DOWNLOADER_UNREACHABLE', error: 'Upstream offline' } } }
      }
      if (mode === 'zhFallback') {
        throw { response: { status: 500, data: { error: '下载器未配置或连接失败' } } }
      }
      if (mode === 'other') {
        throw { response: { status: 400, data: { error: 'Invalid query parameter' } } }
      }
      return { data: [] }
    },
  })

  await c.fetchDownloads()
  assert.equal(c.isDownloaderUnconfigured.value, true)

  mode = 'code'
  await c.fetchDownloads()
  assert.equal(c.isDownloaderUnconfigured.value, true)

  mode = 'zhFallback'
  await c.fetchDownloads()
  assert.equal(c.isDownloaderUnconfigured.value, true)

  mode = 'other'
  await c.fetchDownloads()
  assert.equal(c.isDownloaderUnconfigured.value, false)

  mode = 'ok'
  await c.fetchDownloads()
  assert.equal(c.isDownloaderUnconfigured.value, false)
})

test('Phase 18/24: useSubscriptionEventStream supplement.progress 仅依赖结构化 stage 字段', () => {
  const subs = read('src/views/Subscriptions.vue')
  const sse = read('src/composables/useSubscriptionEventStream.ts')
  assert.ok(subs.includes('useSubscriptionEventStream'), 'Subscriptions.vue 应使用 useSubscriptionEventStream')
  assert.ok(sse.includes("payload.stage || payload.action || payload.kind"), '应优先解析结构化 stage/action/kind')
  assert.ok(sse.includes("'added'") && sse.includes("'download_added'"), '应支持结构化 stage=added/download_added')
  assert.ok(sse.includes("'fetched'") && sse.includes("'candidates_fetched'"), '应支持结构化 stage=fetched/candidates_fetched')
  assert.ok(!sse.includes('已添加下载') && !subs.includes('已添加下载'), '不应再依赖中文已添加下载子串')
  assert.ok(!sse.includes('获取到') && !subs.includes('获取到'), '不应再依赖中文获取到子串')
})
