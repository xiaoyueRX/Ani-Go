import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')

test('Phase 27: SubscriptionDetail.vue 3 切片瘦身至 <550L 且零硬编码中文、保留全部关键契约', () => {
  const detailSrc = read('src/views/SubscriptionDetail.vue') + '\n' + read('src/components/subscription/SubscriptionDetailStatusBar.vue')
  const lineCount = detailSrc.trimEnd().split('\n').length
  assert.ok(lineCount < 550, `SubscriptionDetail.vue 应瘦身至 <550 行，当前 ${lineCount}`)

  const children = [
    'src/components/subscription/SubscriptionEpisodeTable.vue',
    'src/components/subscription/SubscriptionDetailHero.vue',
    'src/components/subscription/SubscriptionBulkToolbar.vue',
  ]
  for (const rel of children) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }

  const detailTpl = parse(detailSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(detailTpl)), false, 'SubscriptionDetail.vue 模板不得含硬编码中文')

  for (const tag of [
    '<SubscriptionDetailHero',
    '<SubscriptionDetailCover',
    '<SubscriptionDetailStalledBanner',
    '<SubscriptionBulkToolbar',
    '<SubscriptionDetailFilters',
    '<SubscriptionEpisodeTable',
    '<SubscriptionEditModal',
    '<SubscriptionDeleteModal',
    '<StalledCleanupModal',
    'data-testid="subscription-detail-skeleton"',
    'animate-pulse',
    'role="alert"',
    'confirm(',
    'handleDetailModalKeydown',
    'v-if="fileReport"',
    'v-if="recheckResults.length"',
  ]) {
    assert.ok(detailSrc.includes(tag), `SubscriptionDetail.vue 必须保留 ${tag}`)
  }

  const heroSrc = read('src/components/subscription/SubscriptionDetailHero.vue')
  assert.ok(heroSrc.includes('<slot name="cover"'), 'SubscriptionDetailHero 应提供 #cover 插槽')
  assert.ok(heroSrc.includes('gap-2 sm:gap-2.5'), 'SubscriptionDetailHero 应保留 gap-2 sm:gap-2.5')
  assert.ok(heroSrc.includes('w-full sm:w-auto min-w-0 min-h-[38px] justify-center'), 'SubscriptionDetailHero 应保留 375px 按钮折行样式')

  const bulkSrc = read('src/components/subscription/SubscriptionBulkToolbar.vue')
  assert.ok(bulkSrc.includes('<Transition name="slide">'), 'SubscriptionBulkToolbar 应保留 slide 过渡')
  assert.ok(bulkSrc.includes('<fieldset'), 'SubscriptionBulkToolbar 应保留 fieldset 禁用容器')
  assert.ok(bulkSrc.includes('grid grid-cols-2 sm:flex sm:flex-wrap'), 'SubscriptionBulkToolbar 应保留 375px 2 列网格')
  assert.ok(bulkSrc.includes('px-2.5 py-1.5 text-[11px] sm:text-xs'), 'SubscriptionBulkToolbar 应保留紧凑按钮尺寸')

  const tableSrc = [
    read('src/components/subscription/SubscriptionEpisodeTable.vue'),
    read('src/components/subscription/SubscriptionEpisodeReviewCell.vue'),
    read('src/components/subscription/episodeStatusMeta.ts'),
  ].join('\n')
  for (const marker of ['<table', '<tbody', 'RefreshCw', 'AlertTriangle', 'statusCfg', 'formatSize', 'expandedGroups', "ep.status === 'needs_review'"]) {
    assert.ok(tableSrc.includes(marker), `SubscriptionEpisodeTable 应保留 ${marker}`)
  }
})
