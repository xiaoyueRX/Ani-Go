import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import { ref } from 'vue'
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
    Blob,
    URL,
    ...globals,
  })
  return modExports
}

test('Phase 67B P0-2: ThemePackCard 与 ThemeAppearancePanel / ThemeStudioDrawer 对齐事件名、导出删除按钮与 activeStyleColors', () => {
  const card = read('src/components/v2/ThemePackCard.vue')
  const panel = read('src/components/v2/ThemeAppearancePanel.vue')
  const drawer = read('src/components/v2/ThemeStudioDrawer.vue')

  assert.match(card, /activeStyleColors\?:\s*ThemePack\['styles'\]\[number\]\['colors'\]/)
  assert.match(card, /showActions\?:\s*boolean/)
  assert.match(card, /\(e:\s*'select-style',\s*packId:\s*string,\s*styleId:\s*string\):\s*void/)
  assert.match(card, /\(e:\s*'export',\s*pack:\s*ThemePack\):\s*void/)
  assert.match(card, /\(e:\s*'remove',\s*pack:\s*ThemePack\):\s*void/)
  assert.match(card, /emit\('select-style',\s*pack\.id,\s*styleItem\.id\)/)
  assert.match(card, /emit\('export',\s*pack\)/)
  assert.match(card, /emit\('remove',\s*pack\)/)
  assert.doesNotMatch(card, /pick-style/)

  assert.match(panel, /:active-style-colors="previewColorsFor\(pack\)"/)
  assert.match(panel, /@select-style="pickThemeStyle"/)
  assert.match(panel, /@export="handleExport"/)
  assert.match(panel, /@remove="handleRemove"/)

  assert.match(drawer, /@select-style="handlePickStyle"/)
  assert.match(drawer, /:show-actions="false"/)
  assert.doesNotMatch(drawer, /@pick-style/)
})

test('Phase 67B P1-5 & P2-2: connectBangumi 前置校验、deleteBackup URL 编码、downloadBackup Blob 错误解析', async () => {
  const requests = []
  const toasts = []
  let openCount = 0

  const mockRequest = {
    async get(url, cfg) {
      requests.push({ method: 'GET', url, cfg })
      if (url.startsWith('/backup/download/')) {
        const err = new Error('Request failed with status code 404')
        err.response = {
          status: 404,
          data: new Blob([JSON.stringify({ error: '备份文件不存在' })], { type: 'application/json' }),
        }
        throw err
      }
      return { data: [] }
    },
    async delete(url) {
      requests.push({ method: 'DELETE', url })
      return { data: { ok: true } }
    },
    async post(url, body) {
      requests.push({ method: 'POST', url, body })
      return { data: {} }
    },
  }

  const mockWindow = {
    open() {
      openCount++
      return { location: { href: '' }, close() {} }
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
    {
      window: mockWindow,
      confirm: () => true,
    },
  )

  const settings = ref({ BANGUMI_CLIENT_ID: '   ' })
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

  // P1-5: 未填 BANGUMI_CLIENT_ID 时不打开空白页，弹出友好提示
  await integrations.connectBangumi()
  assert.equal(openCount, 0)
  assert.equal(error.value, 'settings.p10.bgmClientIdRequired')
  assert.deepEqual(toasts, [{ msg: 'settings.p10.bgmClientIdRequired', type: 'error' }])

  // P2-2a: deleteBackup 对名称进行 encodeURIComponent 编码
  await integrations.deleteBackup('ani-go #1/test backup.db')
  const delReq = requests.find((r) => r.method === 'DELETE')
  assert.equal(delReq?.url, `/backup/${encodeURIComponent('ani-go #1/test backup.db')}`)

  // P2-2b: downloadBackup 失败时从 Blob JSON 读取真实错误信息
  error.value = ''
  await integrations.downloadBackup('missing#1.db')
  assert.equal(error.value, '备份文件不存在')
})

test('Phase 67B P1-2: SettingsNotifyTab 解除插件强绑定并补齐 qqbot/webhook/wecom 渠道与双语文案', () => {
  const tab = read('src/components/settings/SettingsNotifyTab.vue')
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')

  assert.match(tab, /<div v-if="ctx\.activeTab === 'notify'" class="v2-panel p-5 sm:p-6 space-y-5">/)
  assert.match(tab, /<option value="qqbot">\{\{ \$t\('settings\.p10\.channelQQBot'\) \}\}<\/option>/)
  assert.match(tab, /<option value="webhook">\{\{ \$t\('settings\.p10\.channelWebhook'\) \}\}<\/option>/)
  assert.match(tab, /<option value="WeCom">\{\{ \$t\('settings\.p10\.channelWeCom'\) \}\}<\/option>/)

  for (const key of ['bgmClientIdRequired', 'channelQQBot', 'channelWebhook', 'channelWeCom', 'listDegraded', 'listDegradedWithCooldown']) {
    assert.ok(zh.includes(`${key}:`), `zh.ts missing key ${key}`)
    assert.ok(en.includes(`${key}:`), `en.ts missing key ${key}`)
  }
})

test('Phase 67B P0-1: QBHealthPanel 降级/冷却态触发告警并展示降级提示而非误报 0 个任务', async () => {
  const grid = read('src/components/QBHealthStatsGrid.vue')
  assert.match(grid, /data-testid="qb-list-degraded-banner"/)
  assert.match(grid, /downloads\.health\.listDegradedWithCooldown/)
  assert.match(grid, /downloads\.health\.listDegraded/)
  assert.match(grid, /isListDegraded\.value \? '--' : props\.healthStats\.active/)
  assert.match(grid, /isListDegraded\.value \? '--' : props\.healthStats\.stalled/)
  assert.match(grid, /isListDegraded\.value \? '--' : props\.healthStats\.missing_files/)
  assert.match(grid, /isListDegraded\.value \? '--' : props\.clientErrorCount/)
  assert.match(grid, /isListDegraded\.value \? '--' : props\.healthStats\.paused/)

  const { useQBHealthPanel } = loadTranspiledTs('src/composables/useQBHealthPanel.ts', {
    '../utils/request': {
      __esModule: true,
      default: {
        async get() {
          return {
            data: {
              downloader: 'qbittorrent',
              connected: true,
              connection_status: 'connected',
              list_degraded: true,
              cooldown_remaining_sec: 18,
              checked_at: '2026-12-31T00:00:00Z',
              download_speed: 0,
              upload_speed: 0,
              dht_nodes: 42,
              stats: { total: 0, active: 0, downloading: 0, seeding: 0, paused: 0, stalled: 0, stalled_upload: 0, error: 0, missing_files: 0, checking: 0, by_state: {} },
              disk: { source: 'qb', free_bytes: 10e9, free_gb: 10, threshold_gb: 5, warning: false, level: 'ok' },
              warnings: [],
            },
          }
        },
      },
    },
    '../utils/dialogSession': { bindDialogSession: () => ({ dispose() {} }) },
  })

  const panel = useQBHealthPanel({ tasks: () => [], t: (k) => k, onRefreshQueue: () => {} })
  await panel.fetchHealth()
  assert.equal(panel.health.value?.list_degraded, true)
  assert.equal(panel.health.value?.cooldown_remaining_sec, 18)
  assert.equal(panel.hasWarningAlert.value, true)
})
