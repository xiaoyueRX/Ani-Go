import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const readSrc = rel => readFileSync(new URL('../src/' + rel, import.meta.url), 'utf8')
const lineCount = rel => readSrc(rel).trimEnd().split('\n').length
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')
const cjk = /[\u4e00-\u9fff]/

function collectLeafKeys(obj, prefix = '') {
  const keys = []
  for (const [k, v] of Object.entries(obj)) {
    const next = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      keys.push(...collectLeafKeys(v, next))
    } else {
      keys.push(next)
    }
  }
  return keys.sort()
}

test('Phase 41A: SubscriptionDetail 瘦身 <=230L、抽离 SubscriptionFileReportCard 并保留锚点与 375px 布局', () => {
  const detailLines = lineCount('views/SubscriptionDetail.vue')
  assert.ok(detailLines <= 230, `SubscriptionDetail.vue 应 <=230L，当前 ${detailLines}L`)

  assert.ok(existsSync(new URL('../src/components/subscription/SubscriptionFileReportCard.vue', import.meta.url)))
  const detailSrc = readSrc('views/SubscriptionDetail.vue')
  for (const anchor of [
    '<SubscriptionFileReportCard',
    'v-if="fileReport"',
    'v-if="recheckResults.length"',
    'break-all',
  ]) {
    assert.ok(detailSrc.includes(anchor), `SubscriptionDetail.vue 必须保留 ${anchor}`)
  }

  const reportSrc = readSrc('components/subscription/SubscriptionFileReportCard.vue')
  assert.ok(
    reportSrc.includes('flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5'),
    'SubscriptionFileReportCard 应包含 375px 移动端报告行响应布局'
  )
  assert.ok(reportSrc.includes('v-if="fileReport"'), 'SubscriptionFileReportCard 应包含 fileReport 区块')
  assert.ok(reportSrc.includes('v-if="recheckResults.length"'), 'SubscriptionFileReportCard 应包含 recheckResults 区块')
})

test('Phase 41A: AlertCenterDrawer 瘦身 <=230L、抽离 useAlertCenter 并保留锚点与 375px 工具栏样式', () => {
  const drawerLines = lineCount('components/AlertCenterDrawer.vue')
  assert.ok(drawerLines <= 230, `AlertCenterDrawer.vue 应 <=230L，当前 ${drawerLines}L`)

  assert.ok(existsSync(new URL('../src/composables/useAlertCenter.ts', import.meta.url)))
  const drawerSrc = readSrc('components/AlertCenterDrawer.vue') + '\n' + readSrc('components/notification/AlertCenterFilterBar.vue')
  for (const anchor of [
    'useAlertCenter',
    '<AlertListItem',
    'v-for="idx in 3"',
    'animate-pulse',
    'flex-wrap',
    'px-2 py-1 text-[11px] min-w-0 whitespace-nowrap',
  ]) {
    assert.ok(drawerSrc.includes(anchor), `AlertCenterDrawer.vue 必须保留 ${anchor}`)
  }

  const composableSrc = readSrc('composables/useAlertCenter.ts')
  for (const fn of ['hasAuthToken', 'fetchUnreadCount', 'fetchAlerts', 'markRead', 'markAllRead', 'anigo-alerts-unread-updated']) {
    assert.ok(composableSrc.includes(fn), `useAlertCenter.ts 应包含 ${fn}`)
  }
})

test('Phase 41A: 涉及模板零硬编码中文且中英文 i18n 键集完全一致', () => {
  for (const rel of [
    'views/SubscriptionDetail.vue',
    'components/subscription/SubscriptionFileReportCard.vue',
    'components/AlertCenterDrawer.vue',
  ]) {
    const tpl = parse(readSrc(rel)).descriptor.template?.content ?? ''
    assert.equal(cjk.test(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en), 'zh.ts 与 en.ts i18n 键集应完全一致')
})
