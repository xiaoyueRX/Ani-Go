import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createSSRApp } from 'vue'
import { parse } from 'vue/compiler-sfc'
import { renderToString } from 'vue/server-renderer'
import { createI18n } from 'vue-i18n'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'
import { view } from './view.mjs'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const stripHtmlComments = (s) => s.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = (s) => /[\u4e00-\u9fff]/.test(s)
const collectLeafKeys = (obj, prefix = '') => {
  const out = []
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...collectLeafKeys(v, p))
    else out.push(p)
  }
  return out.sort()
}

test('Phase 31A: PluginPanel.vue <= 280L 且拆出 useCloud115Strm 与 Cloud115StrmConfigCard', () => {
  const src = read('src/components/PluginPanel.vue')
  const actionList = read('src/components/PluginPanelActionList.vue')
  const card = read('src/components/Cloud115StrmConfigCard.vue')
  const comp = read('src/composables/useCloud115Strm.ts')
  const combined = src + '\n' + actionList

  const lines = src.split('\n').length
  assert.ok(lines <= 280, `PluginPanel.vue 应 <= 280 行，当前 ${lines} 行`)
  assert.match(src + '\n' + read('src/composables/usePluginPanel.ts'), /from '\.(?:\.\/composables)?\/useCloud115Strm'/)
  assert.match(src, /from '\.\/Cloud115StrmConfigCard\.vue'/)
  assert.match(src, /v2-panel-muted animate-pulse/)
  assert.match(combined, /flex-col sm:flex-row sm:items-center/)
  assert.match(combined, /w-full sm:w-auto/)
  assert.match(combined, /justify-between/)
  assert.match(combined, /strmMoreItems/)
  assert.match(combined, /break-all/)
  assert.match(comp, /export function useCloud115Strm/)
  assert.match(card, /data-testid="cloud115-strm-skeleton"/)
  assert.match(card, /v2-panel-muted animate-pulse/)
  assert.match(card, /data-testid="cloud115-strm-retry"/)
  assert.match(card, /update:config/)
  assert.doesNotMatch(card, /v-model="config\./, 'Cloud115StrmConfigCard 不得直接变异 config prop')
})

test('Phase 31A: QBHealthPanel.vue <= 350L 且拆出 QBAbnormalTasksSection 与 QBLastCleanupBanner', () => {
  const src = read('src/components/QBHealthPanel.vue')
  const abnormal = read('src/components/QBAbnormalTasksSection.vue')
  const banner = read('src/components/QBLastCleanupBanner.vue')

  const lines = src.split('\n').length
  assert.ok(lines <= 350, `QBHealthPanel.vue 应 <= 350 行，当前 ${lines} 行`)
  for (const token of [
    'useQBHealthPanel',
    'export type',
    'defineExpose',
    'fetchHealth',
    'scanOrphans',
    'QBHealthStatsGrid',
    'QBAbnormalTasksSection',
    'QBLastCleanupBanner',
    'QBOrphanSection',
    'QBOrphanCleanupModal',
    'data-testid="qb-health-skeleton"',
    'data-testid="qb-health-retry"',
    'break-words line-clamp-2',
  ]) {
    assert.ok(src.includes(token), `QBHealthPanel.vue 应保留 ${token}`)
  }
  assert.match(src, /sm:hidden/)
  assert.match(abnormal, /min-w-0 max-w-full sm:max-w-xs truncate/)
  assert.match(banner, /downloads\.orphans\.lastResultTitle/)
})

test('Phase 31A: PluginPanel 按需加载 115 .strm 配置支持失败重试及 >10 条剩余提示', async () => {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
  const plugin = {
    id: 'cloud-115',
    is_builtin: true,
    origin: 'official',
    panel: {
      credential: { label: 'settings.cloud115.accessToken', required: true },
      actions: [{ id: 'tasks', label: 'settings.cloud115.tasks', result: 'tasks' }],
    },
  }
  let configAttempts = 0
  const calls = []
  const req = {
    get: async (path) => {
      calls.push(path)
      if (path === '/plugins/cloud-115/strm/config') {
        configAttempts++
        if (configAttempts === 1) throw new Error('network error')
        if (configAttempts === 2) {
          return {
            data: {
              enabled: true,
              preset: 'openlist',
              base_prefix: 'http://127.0.0.1:5244/d/115',
              auto_status: {
                last_scanned: 0,
                last_exported: 0,
                last_refreshed: false,
                total_exported: 0,
                exported_tasks: 0,
                failed_tasks: 0,
                retry_exhausted: 0,
              },
            },
          }
        }
        return {
          data: {
            enabled: true,
            preset: 'openlist',
            base_prefix: 'http://127.0.0.1:5244/d/115',
            auto_status: {
              last_scanned: 1,
              last_exported: 12,
              last_refreshed: true,
              last_refresh_at: '2026-12-31T10:00:00Z',
              total_exported: 1,
              exported_tasks: 1,
              failed_tasks: 0,
              retry_exhausted: 0,
            },
          },
        }
      }
      return { data: { configured: true, source: 'stored' } }
    },
    post: async (path) => {
      if (path === '/plugins/cloud-115/strm/export') {
        const items = Array.from({ length: 12 }, (_, idx) => ({
          source_name: `EP${idx + 1}.mkv`,
          cloud_path: `/dl/EP${idx + 1}.mkv`,
          strm_path: `/media/EP${idx + 1}.strm`,
          target_url: `http://127.0.0.1:5244/d/115/EP${idx + 1}.mkv`,
          status: 'generated',
        }))
        return { data: { dry_run: false, total: 12, generated: 12, skipped: 0, failed: 0, items } }
      }
      return { data: { page: 1, page_count: 1, tasks: [] } }
    },
  }

  const { component, mounted } = view('components/PluginPanel', req, {
    props: { plugin },
    translate: (key, params) => (params ? i18n.global.t(key, { ...params }) : i18n.global.t(key)),
    translationExists: i18n.global.te,
  })
  for (const fn of mounted) await fn()
  assert.deepEqual(calls, ['/plugins/cloud-115/panel/credential'])

  await component.toggleStrmPanel()
  assert.equal(component.strmOpen.value, true)
  assert.equal(component.strmLoaded.value, false)
  assert.ok(component.strmError.value.length > 0)

  await component.loadStrmConfig()
  assert.equal(component.strmLoaded.value, true)
  assert.equal(component.strmError.value, '')

  await component.exportTaskStrm({ info_hash: 'h12', name: 'Batch' }, false)
  assert.equal(configAttempts, 3, '非 dryRun 手动导出成功后应刷新 auto_status 摘要')
  assert.equal(component.strmAutoStatus.value?.total_exported, 1)
  assert.equal(component.strmAutoStatus.value?.last_refreshed, true)
  assert.equal(component.strmAutoStatus.value?.last_refresh_at, '2026-12-31T10:00:00Z')
  assert.ok(component.strmNotice.value.length > 0, '刷新 auto_status 不应清空导出成功提示')
  const tpl = parse(read('src/components/PluginPanel.vue')).descriptor.template.content
  const actionListTpl = parse(read('src/components/PluginPanelActionList.vue')).descriptor.template.content
  const PluginPanelActionList = {
    name: 'PluginPanelActionList',
    props: ['actions', 'inputs', 'busy', 'activeActionId', 'isCloud115', 'official', 'strmBusy', 'strmNotice', 'strmError', 'strmExportResult'],
    template: actionListTpl,
    setup(p) {
      return {
        t: i18n.global.t,
        label: (v) => (p.official && i18n.global.te(v) ? i18n.global.t(v) : v),
        copy: (k) => i18n.global.t('settings.pluginPanel.' + k),
        emit: () => {},
      }
    },
  }
  const html = await renderToString(createSSRApp({
    components: { PluginPanelActionList },
    template: tpl,
    setup: () => ({ ...component, plugin, t: i18n.global.t }),
  }).use(i18n))
  assert.match(html, /其余 2 条已省略/)
})

test('Phase 31A: 新旧组件模板零硬编码中文、无私有 IP 且 zh/en 叶子键 100% 对称', () => {
  const files = [
    'src/components/PluginPanel.vue',
    'src/components/Cloud115StrmConfigCard.vue',
    'src/components/QBHealthPanel.vue',
    'src/components/QBAbnormalTasksSection.vue',
    'src/components/QBLastCleanupBanner.vue',
  ]
  const privateIpRe = /\b(?:192\.168|10\.\d+|172\.(?:1[6-9]|2\d|3[01]))\.\d+\.\d+\b/
  for (const rel of files) {
    const src = read(rel)
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得硬编码私有 IP`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
