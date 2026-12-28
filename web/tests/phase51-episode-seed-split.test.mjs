import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import { parse } from '@vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')
const lineCount = (src) => src.replace(/\r\n/g, '\n').trimEnd().split('\n').length
const stripHtmlComments = (s) => s.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = (s) => /[\u4e00-\u9fff]/.test(s)
const privateIpRe = /\b(?:10|127|192\.168|172\.(?:1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}(?:\.\d{1,3})?\b/

test('Phase 51A: SubscriptionEpisodeTable 拆分瘦身 (<160L) 且保留折叠/全选/渐隐与事件契约', () => {
  const tableRel = 'src/components/subscription/SubscriptionEpisodeTable.vue'
  const reviewRel = 'src/components/subscription/SubscriptionEpisodeReviewCell.vue'
  const metaRel = 'src/components/subscription/episodeStatusMeta.ts'
  const table = read(tableRel)
  const review = read(reviewRel)
  const meta = read(metaRel)

  assert.ok(lineCount(table) < 160, `SubscriptionEpisodeTable.vue 应 <160L，当前 ${lineCount(table)}L`)
  assert.ok(lineCount(review) < 160, `SubscriptionEpisodeReviewCell.vue 应 <160L，当前 ${lineCount(review)}L`)
  assert.ok(lineCount(meta) < 160, `episodeStatusMeta.ts 应 <160L，当前 ${lineCount(meta)}L`)

  assert.match(table, /import SubscriptionEpisodeReviewCell from '\.\/SubscriptionEpisodeReviewCell\.vue'/)
  assert.match(table, /from '\.\/episodeStatusMeta'/)
  assert.match(table, /expandedGroups/)
  assert.match(table, /toggleSelectAll/)
  assert.match(table, /bg-gradient-to-l from-\[var\(--v2-surface\)\] to-transparent sm:hidden/)
  assert.match(review, /retryOrganize\(ep, \{ confirm_movie: true \}\)/)
  assert.match(review, /retryWithAssignment\(ep\)/)
  assert.match(meta, /export function getEpisodeStatusCfg/)
  assert.match(meta, /export function formatEpisodeSize/)

  for (const [rel, src] of [[tableRel, table], [reviewRel, review]]) {
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得含私有 IP 字面量`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
})

test('Phase 51A: SeedCleanupSection 与 SeedCleanupReportCard 拆分瘦身 (<160L)、action i18n 对称与空态兜底', () => {
  const sectionRel = 'src/components/SeedCleanupSection.vue'
  const cardRel = 'src/components/SeedCleanupReportCard.vue'
  const section = read(sectionRel)
  const card = read(cardRel)

  assert.ok(lineCount(section) < 160, `SeedCleanupSection.vue 应 <160L，当前 ${lineCount(section)}L`)
  assert.ok(lineCount(card) < 160, `SeedCleanupReportCard.vue 应 <160L，当前 ${lineCount(card)}L`)
  assert.match(section, /import SeedCleanupReportCard from '\.\/SeedCleanupReportCard\.vue'/)
  assert.match(section, /@update:show-candidate-list="\$emit\('update:showCandidateList', \$event\)"/)
  assert.match(card, /\$t\('settings\.syncCleanup\.cleanupEmpty'\)/)
  assert.match(card, /settings\.syncCleanup\.action\./)
  assert.doesNotMatch(card, /item\.skip_reason[\s\S]*break-all/)
  assert.match(card, /break-words/)

  const actions = ['would_delete', 'deleted', 'rejected', 'failed', 'skipped']
  assert.deepEqual(Object.keys(zh.settings.syncCleanup.action).sort(), [...actions].sort())
  assert.deepEqual(Object.keys(en.settings.syncCleanup.action).sort(), [...actions].sort())
  for (const k of actions) {
    assert.equal(typeof zh.settings.syncCleanup.action[k], 'string')
    assert.equal(typeof en.settings.syncCleanup.action[k], 'string')
  }

  for (const [rel, src] of [[sectionRel, section], [cardRel, card]]) {
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得含私有 IP 字面量`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
})

test('Phase 51A: 清理 SearchResultItemRow 与 LayoutDesktopNav 硬编码文案并保持 i18n 对称', () => {
  const row = read('src/components/search/SearchResultItemRow.vue')
  const nav = read('src/components/v2/LayoutDesktopNav.vue')

  assert.doesNotMatch(row, /'中文'/)
  assert.match(row, /t\('search\.quality\.chinese'\)/)
  assert.equal(typeof zh.search.quality.chinese, 'string')
  assert.equal(typeof en.search.quality.chinese, 'string')

  assert.doesNotMatch(nav, /title="Engine Online"/)
  assert.match(nav, /:title="t\('nav\.engineOnline'\)"/)
  assert.equal(typeof zh.nav.engineOnline, 'string')
  assert.equal(typeof en.nav.engineOnline, 'string')
})
