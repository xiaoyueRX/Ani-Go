import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import ts from 'typescript'
import { runInNewContext } from 'node:vm'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')
const privateIPPattern = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/

function loadLocaleObject(rel) {
  const src = read(rel)
  const { outputText } = ts.transpileModule(src, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  })
  const exports = {}
  runInNewContext(outputText, { exports })
  return exports.default
}

function collectLeafKeys(obj, prefix = '', out = new Set()) {
  for (const [k, v] of Object.entries(obj || {})) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      collectLeafKeys(v, key, out)
    } else {
      out.add(key)
    }
  }
  return out
}

test('Phase 28: Subscriptions.vue 与 RemoteRelayPanel.vue 瘦身达标且 3 个新 composable 映射完整', () => {
  const subsSrc = read('src/views/Subscriptions.vue') + '\n' + read('src/components/subscription/SubscriptionsContent.vue')
  const subsLines = subsSrc.trimEnd().split('\n').length
  assert.ok(subsLines < 520, `Subscriptions.vue 应瘦身至 <520 行，当前 ${subsLines}`)

  const relaySrc = read('src/components/RemoteRelayPanel.vue')
  const relayLines = relaySrc.trimEnd().split('\n').length
  assert.ok(relayLines < 300, `RemoteRelayPanel.vue 应瘦身至 <300 行，当前 ${relayLines}`)

  const composables = [
    'src/composables/useSubscriptionsAi.ts',
    'src/composables/useSubscriptionsActions.ts',
    'src/composables/useRemoteRelay.ts',
  ]
  for (const rel of composables) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少 composable: ${rel}`)
    const content = read(rel)
    assert.equal(privateIPPattern.test(content), false, `${rel} 不得含私有 IP 字面量`)
  }

  const viewTestHelper = read('tests/view.mjs')
  for (const mod of [
    '../composables/useSubscriptionsAi',
    '../composables/useSubscriptionsActions',
    '../composables/useRemoteRelay',
  ]) {
    assert.ok(viewTestHelper.includes(mod), `web/tests/view.mjs 应注册 ${mod}`)
  }

  for (const marker of [
    'useSubscriptionsAi',
    'useSubscriptionsActions',
    'useSubscriptionEventStream',
    'handleSubsModalKeydown',
    'onBeforeUnmount',
    'closeEventStream()',
    'v-if="loading"',
    'animate-pulse',
    '<SubscriptionsTrashView',
    '<SubscriptionsTaskCenter',
    '<SubscriptionsBatchDeleteModal',
    '<SubscriptionDeleteDialog',
    'grid-cols-2',
  ]) {
    assert.ok(subsSrc.includes(marker), `Subscriptions.vue 必须保留 ${marker}`)
  }

  for (const marker of [
    'useRemoteRelay',
    "from '../composables/useRemoteRelay'",
    "from '../utils/remoteRelayFormat'",
    'v-if="loading && !loaded"',
    'animate-pulse',
    'w-full sm:w-auto',
    '<RemoteRelayTransferForm',
    '<RemoteRelayTaskTable',
  ]) {
    assert.ok((relaySrc + '\n' + read('src/components/RemoteRelayHeader.vue')).includes(marker), `RemoteRelayPanel.vue 必须保留 ${marker}`)
  }

  const subsTpl = parse(subsSrc).descriptor.template?.content ?? ''
  const relayTpl = parse(relaySrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(subsTpl)), false, 'Subscriptions.vue 模板不得含硬编码中文')
  assert.equal(hasChinese(stripHtmlComments(relayTpl)), false, 'RemoteRelayPanel.vue 模板不得含硬编码中文')
  assert.equal(privateIPPattern.test(relaySrc), false, 'RemoteRelayPanel.vue 不得含私有 IP 字面量')
})

test('Phase 28: PluginPanel.vue 具备骨架屏、零硬编码中文且 zh/en 叶子键 100% 对称', () => {
  const pluginSrc = read('src/components/PluginPanel.vue')
  assert.ok(pluginSrc.includes('v2-panel-muted animate-pulse'), 'PluginPanel.vue 应包含 v2-panel-muted animate-pulse 骨架屏')
  const pluginTpl = parse(pluginSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(pluginTpl)), false, 'PluginPanel.vue 模板不得含硬编码中文')

  const zhKeys = collectLeafKeys(loadLocaleObject('src/locales/zh.ts'))
  const enKeys = collectLeafKeys(loadLocaleObject('src/locales/en.ts'))
  const onlyZh = [...zhKeys].filter(k => !enKeys.has(k))
  const onlyEn = [...enKeys].filter(k => !zhKeys.has(k))
  assert.deepEqual(onlyZh, [], `zh.ts 存在 en.ts 缺失的键: ${onlyZh.join(', ')}`)
  assert.deepEqual(onlyEn, [], `en.ts 存在 zh.ts 缺失的键: ${onlyEn.join(', ')}`)
})
