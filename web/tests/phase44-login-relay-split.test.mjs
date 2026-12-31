import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parse } from '@vue/compiler-sfc'

const __dirname = dirname(fileURLToPath(import.meta.url))
const root = resolve(__dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')
const stripHtmlComments = (tpl) => tpl.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = (s) => /[\u4e00-\u9fff]/.test(s)
const privateIPPattern = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/

test('Phase 44: Login.vue 瘦身 <180L 并拆出 useLoginForm.ts 与 LoginBrandPanel.vue', () => {
  const loginSrc = read('src/views/Login.vue')
  const brandSrc = read('src/components/LoginBrandPanel.vue')
  const composableSrc = read('src/composables/useLoginForm.ts')

  assert.ok(loginSrc.split('\n').length < 180, `Login.vue 应 <180L，当前 ${loginSrc.split('\n').length}`)
  assert.ok(loginSrc.includes("from '../composables/useLoginForm'"), 'Login.vue 应引入 useLoginForm')
  assert.ok(loginSrc.includes('<LoginBrandPanel'), 'Login.vue 应挂载 LoginBrandPanel')
  assert.ok(loginSrc.includes('w-full max-w-[390px]'), 'Login.vue 应保留 w-full max-w-[390px]')
  assert.ok((loginSrc.includes('pt-20') || loginSrc.includes('pt-[calc(5rem+env(safe-area-inset-top,0px))]')), 'Login.vue 移动端应预留顶部安全间距 pt-20 避免右上角按钮遮挡标题')
  assert.ok(composableSrc.includes('loginHighlights'), 'useLoginForm.ts 应导出 loginHighlights')
  assert.ok(composableSrc.includes('handleLogin'), 'useLoginForm.ts 应包含 handleLogin')
  assert.ok(composableSrc.includes('toggleLanguage'), 'useLoginForm.ts 应包含 toggleLanguage')

  for (const [name, src] of [['Login.vue', loginSrc], ['LoginBrandPanel.vue', brandSrc]]) {
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${name} 模板不得含非注释硬编码中文`)
    assert.equal(privateIPPattern.test(src), false, `${name} 不得含私有 IP 字面量`)
  }
})

test('Phase 44: RemoteRelayPanel.vue 瘦身 <180L 并拆出 RemoteRelayTestResultCard.vue', () => {
  const relaySrc = read('src/components/RemoteRelayPanel.vue')
  const cardSrc = read('src/components/RemoteRelayTestResultCard.vue')

  assert.ok(relaySrc.split('\n').length < 180, `RemoteRelayPanel.vue 应 <180L，当前 ${relaySrc.split('\n').length}`)
  assert.ok(relaySrc.includes('<RemoteRelayTestResultCard'), 'RemoteRelayPanel.vue 应挂载 RemoteRelayTestResultCard')
  assert.ok(relaySrc.includes("from '../utils/remoteRelayFormat'"), 'RemoteRelayPanel.vue 应保留 remoteRelayFormat 引入')
  assert.ok(relaySrc.includes('animate-pulse'), 'RemoteRelayPanel.vue 应保留 animate-pulse 骨架屏')
  assert.ok(cardSrc.includes('min-w-0') && cardSrc.includes('truncate'), 'RemoteRelayTestResultCard.vue 应使用 min-w-0 + truncate 防止 375px 撑宽')

  for (const [name, src] of [['RemoteRelayPanel.vue', relaySrc], ['RemoteRelayTestResultCard.vue', cardSrc]]) {
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${name} 模板不得含非注释硬编码中文`)
    assert.equal(privateIPPattern.test(src), false, `${name} 不得含私有 IP 字面量`)
  }
})
