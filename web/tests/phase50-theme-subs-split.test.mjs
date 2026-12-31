import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { parse } from '@vue/compiler-sfc'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')
const lineCount = (src) => src.replace(/\r\n/g, '\n').split('\n').length
const stripHtmlComments = (s) => s.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = (s) => /[\u4e00-\u9fff]/.test(s)
const privateIpRe = /\b(?:10|127|192\.168|172\.(?:1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}(?:\.\d{1,3})?\b/

test('Phase 50A: ThemeStudioDrawer 与 ThemePackCard 拆分瘦身 (<160L) 及 i18n aria-label', () => {
  const drawerRel = 'src/components/v2/ThemeStudioDrawer.vue'
  const cardRel = 'src/components/v2/ThemePackCard.vue'
  const drawer = read(drawerRel)
  const card = read(cardRel)

  assert.ok(lineCount(drawer) < 160, `ThemeStudioDrawer.vue 应 <160L，当前 ${lineCount(drawer)}L`)
  assert.ok(lineCount(card) < 160, `ThemePackCard.vue 应 <160L，当前 ${lineCount(card)}L`)
  assert.match(drawer, /import ThemePackCard from '\.\/ThemePackCard\.vue'/)
  assert.match(drawer, /:aria-label="\$t\('themeStudio\.title'\)"/)
  assert.match(drawer, /:aria-label="\$t\('common\.close'\)"/)
  assert.doesNotMatch(drawer, /aria-label="Theme Studio"/)
  assert.doesNotMatch(drawer, /aria-label="Close"/)
  assert.match(card, /emit\('select-style',/)
  assert.match(card, /grid-cols-2 sm:grid-cols-4/)

  for (const [rel, src] of [[drawerRel, drawer], [cardRel, card]]) {
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得含私有 IP 字面量`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
})

test('Phase 50A: SubscriptionsHeader 与 SubscriptionsActionBar 拆分瘦身 (<160L) 及 RSS 输入行 min-w-0', () => {
  const headerRel = 'src/components/subscription/SubscriptionsHeader.vue'
  const barRel = 'src/components/subscription/SubscriptionsActionBar.vue'
  const formFieldsRel = 'src/components/subscription/SubscriptionFormFields.vue'
  const header = read(headerRel)
  const bar = read(barRel)
  const formFields = read(formFieldsRel)

  assert.ok(lineCount(header) < 160, `SubscriptionsHeader.vue 应 <160L，当前 ${lineCount(header)}L`)
  assert.ok(lineCount(bar) < 160, `SubscriptionsActionBar.vue 应 <160L，当前 ${lineCount(bar)}L`)
  assert.match(header, /import SubscriptionsActionBar from '\.\/SubscriptionsActionBar\.vue'/)
  assert.match(bar, /batchDeleteMode/)
  assert.match(bar, /trigger-heal-covers/)
  assert.match(bar, /trigger-merge-collections/)
  assert.match(bar, /new-subscription/)
  assert.match(formFields, /flex gap-2 min-w-0/)
  assert.match(formFields, /v2-input flex-1 min-w-0 font-mono text-xs/)
  assert.doesNotMatch(formFields, privateIpRe, `${formFieldsRel} 不得含私有 IP 字面量`)

  for (const [rel, src] of [[headerRel, header], [barRel, bar]]) {
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得含私有 IP 字面量`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
})
