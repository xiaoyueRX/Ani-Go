import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')

const PRIVATE_IP_RE = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/
const SECRET_RE = /\b(?:sk-[a-zA-Z0-9]{16,}|ghp_[a-zA-Z0-9]{20,}|AKIA[0-9A-Z]{16})\b/

test('Phase 21: 3 个抽离弹窗组件存在、无硬编码中文、无私有 IP/凭据', () => {
  const dialogs = [
    'src/components/subscription/SubscriptionDeleteDialog.vue',
    'src/components/downloads/DownloadDeleteDialog.vue',
    'src/components/downloads/DownloadAddDialog.vue',
  ]
  for (const rel of dialogs) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少弹窗组件 ${rel}`)
    const src = read(rel)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
    assert.equal(PRIVATE_IP_RE.test(src), false, `${rel} 不得硬编码私有 IP`)
    assert.equal(SECRET_RE.test(src), false, `${rel} 不得硬编码凭据`)
  }
})

test('Phase 21/24: Subscriptions.vue 已挂载 SubscriptionDeleteDialog、经 useSubscriptionEventStream 清理 taskResetTimer 且 375px 网格受响应式保护', () => {
  const subsSrc = read('src/views/Subscriptions.vue') + '\n' + read('src/components/subscription/SubscriptionsContent.vue')
  const sseSrc = read('src/composables/useSubscriptionEventStream.ts')
  assert.ok(subsSrc.includes("import SubscriptionDeleteDialog from '../components/subscription/SubscriptionDeleteDialog.vue'"))
  assert.ok(subsSrc.includes('<SubscriptionDeleteDialog'))
  assert.ok(sseSrc.includes('let taskResetTimer:'), 'useSubscriptionEventStream 应声明 taskResetTimer 句柄')
  assert.ok(sseSrc.includes('taskResetTimer = setTimeout('), 'useSubscriptionEventStream 应保存 setTimeout 句柄')
  assert.match(sseSrc, /clearTimeout\(taskResetTimer\)/, 'closeEventStream 中应清理 taskResetTimer')
  assert.match(subsSrc, /onUnmounted\([\s\S]*?closeEventStream\(\)/, 'Subscriptions.vue onUnmounted 中应调用 closeEventStream()')
  assert.equal(/<dialog\b/.test(subsSrc), false, 'Subscriptions.vue 不应保留内联 <dialog>')

  const gridLines = subsSrc.split('\n').filter(line => /grid-cols-[456]/.test(line))
  assert.ok(gridLines.length > 0)
  for (const line of gridLines) {
    assert.match(line, /\bgrid-cols-2\b/, `网格行应以 grid-cols-2 保护 375px 移动端: ${line}`)
    assert.equal(/(?<![:\w-])grid-cols-[456]\b/.test(line), false, `禁止无响应式前缀的 grid-cols-4/5/6: ${line}`)
  }
})

test('Phase 21: Downloads.vue 已挂载 DownloadDeleteDialog 与 DownloadAddDialog 且无内联 <dialog>', () => {
  const dlSrc = read('src/views/Downloads.vue')
  const dialogsSrc = read('src/components/downloads/DownloadsDialogs.vue')
  const combined = dlSrc + '\n' + dialogsSrc
  assert.ok(combined.includes("DownloadDeleteDialog.vue"))
  assert.ok(combined.includes("DownloadAddDialog.vue"))
  assert.ok(combined.includes('<DownloadDeleteDialog'))
  assert.ok(combined.includes('<DownloadAddDialog'))
  assert.equal(/<dialog\b/.test(dlSrc), false, 'Downloads.vue 不应保留内联 <dialog>')
  assert.equal(PRIVATE_IP_RE.test(dlSrc), false, 'Downloads.vue 不得硬编码私有 IP')
  assert.equal(SECRET_RE.test(dlSrc), false, 'Downloads.vue 不得硬编码凭据')
})
