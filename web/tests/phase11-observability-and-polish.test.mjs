import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')

function loadLocaleObject(relPath) {
  const source = read(relPath)
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      esModuleInterop: true,
    },
  })
  const exports = {}
  runInNewContext(outputText, { exports })
  return exports.default
}

function collectLeafKeys(obj, prefix = '', out = []) {
  for (const [k, v] of Object.entries(obj || {})) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      collectLeafKeys(v, full, out)
    } else {
      out.push(full)
    }
  }
  return out.sort()
}

test('Phase 11 i18n 词条 100% 对称且包含新增缓存层、熔断状态与运行时间词条', () => {
  const zhKeys = collectLeafKeys(loadLocaleObject('src/locales/zh.ts'))
  const enKeys = collectLeafKeys(loadLocaleObject('src/locales/en.ts'))
  assert.deepEqual(zhKeys, enKeys, 'zh.ts 与 en.ts 叶子键必须 100% 对称')
  for (const key of [
    'cacheStats.layers.mikan_source',
    'cacheStats.uptime',
    'cacheStats.sourceHealthActive',
    'cacheStats.sourceHealthIdle',
  ]) {
    assert.ok(zhKeys.includes(key), `缺失词条键: ${key}`)
  }
})

test('Phase 11 CacheStatsCard 支持 mikan_source、熔断状态徽标、uptime 与 375px updatedLabel 可见', () => {
  const card = [read('src/components/v2/CacheStatsCard.vue'), read('src/components/v2/CacheStatsHeader.vue'), read('src/components/v2/CacheSourceHealthBadge.vue'), read('src/components/v2/CacheLayerCard.vue'), read('src/components/v2/cacheStatsFormat.ts')].join(' ')
  assert.ok(card.includes('mikan_source'), 'CacheStatsCard 应支持 mikan_source')
  assert.ok(card.includes('grid-cols-1 sm:grid-cols-2 xl:grid-cols-4'), '4 卡应自动使用 xl:grid-cols-4')
  assert.ok(card.includes('animetosho_cooldown_active'), 'CacheStatsCard 应渲染 AnimeTosho 熔断状态')
  assert.ok(card.includes('animetosho_cooldown_remaining_sec'), 'CacheStatsCard 应展示剩余冷却秒数')
  assert.ok(card.includes('animetosho_cooldown_skipped'), 'CacheStatsCard 应展示累计跳过请求数')
  assert.ok(card.includes('uptime_seconds'), 'CacheStatsCard 应展示运行时间')
  assert.ok(!card.includes('hidden sm:inline'), '375px 移动端 updatedLabel 不应被 hidden sm:inline 隐藏')
  for (const id of [
    'data-testid="cache-stats-card"',
    'data-testid="cache-stats-refresh"',
    'data-testid="cache-stats-error"',
    'data-testid="cache-stats-skeleton"',
    'data-testid="cache-stats-empty"',
  ]) {
    assert.ok(card.includes(id), `CacheStatsCard 必须保留既有契约 ${id}`)
  }
})

test('Phase 11 SettingsPage 瘦身至 <700 行且抽离 useSettingsCore / useSettingsIntegrations', () => {
  const settings = read('src/views/SettingsPage.vue')
  const lineCount = settings.split('\n').length
  assert.ok(lineCount < 700, `SettingsPage.vue 应 <700 行，当前 ${lineCount} 行`)
  assert.ok(fs.existsSync(path.join(webRoot, 'src/composables/useSettingsCore.ts')), '缺少 useSettingsCore.ts')
  assert.ok(fs.existsSync(path.join(webRoot, 'src/composables/useSettingsIntegrations.ts')), '缺少 useSettingsIntegrations.ts')
  assert.ok(settings.includes('useSettingsCore'), 'SettingsPage 应引入 useSettingsCore')
  assert.ok(settings.includes('useSettingsIntegrations'), 'SettingsPage 应引入 useSettingsIntegrations')
})

test('Phase 11 NotificationEditorModal 抽离、弹窗无障碍/ESC 清理与三面板首次加载骨架屏守卫', () => {
  assert.ok(
    fs.existsSync(path.join(webRoot, 'src/components/notification/NotificationEditorModal.vue')),
    '缺少 NotificationEditorModal.vue'
  )
  const ncp = read('src/components/NotificationCenterPanel.vue')
  const modal = read('src/components/notification/NotificationEditorModal.vue')
  const qb = read('src/components/QBHealthPanel.vue') + '\n' + read('src/components/QBOrphanCleanupModal.vue')
  const subs = read('src/views/Subscriptions.vue') + '\n' + read('src/components/subscription/SubscriptionDeleteDialog.vue')
  const mediaSync = read('src/components/MediaSyncCleanupPanel.vue')
  const autoWash = read('src/components/AutoWashPanel.vue') + '\n' + read('src/components/AutoWashStates.vue')

  assert.ok(ncp.includes('NotificationEditorModal'), 'NotificationCenterPanel 应挂载 NotificationEditorModal')

  for (const [name, src] of [
    ['NotificationEditorModal.vue', modal],
    ['QBHealthPanel.vue', qb],
    ['Subscriptions.vue', subs],
  ]) {
    assert.ok(src.includes('Escape'), `${name} 应支持 Escape 关闭弹窗`)
    assert.ok(src.includes('onBeforeUnmount'), `${name} 应在 onBeforeUnmount 清理键盘监听`)
    assert.ok(src.includes('role="dialog"'), `${name} 弹窗应包含 role="dialog"`)
    assert.ok(src.includes('aria-modal="true"'), `${name} 弹窗应包含 aria-modal="true"`)
    assert.ok(src.includes('max-h-[90dvh] overflow-y-auto'), `${name} 弹窗应限制 max-h-[90dvh] overflow-y-auto`)
  }

  for (const [name, src] of [
    ['NotificationCenterPanel.vue', ncp],
    ['MediaSyncCleanupPanel.vue', mediaSync],
    ['AutoWashPanel.vue', autoWash],
  ]) {
    assert.ok(src.includes('v2-panel-muted') && src.includes('animate-pulse'), `${name} 应补齐 v2-panel-muted animate-pulse 骨架屏`)
  }
})
