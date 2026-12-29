import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')

test('Phase 33A: SubscriptionDetail.vue 与 AutoWashPanel.vue 均瘦身至 <320L、零硬编码中文并保留契约', () => {
  const detailSrc = read('src/views/SubscriptionDetail.vue')
  const washSrc = read('src/components/AutoWashPanel.vue')

  const detailLines = detailSrc.trimEnd().split('\n').length
  const washLines = washSrc.trimEnd().split('\n').length
  assert.ok(detailLines < 320, `SubscriptionDetail.vue 应 <320L，当前 ${detailLines}L`)
  assert.ok(washLines < 320, `AutoWashPanel.vue 应 <320L，当前 ${washLines}L`)

  const newFiles = [
    'src/composables/useSubscriptionDetailState.ts',
    'src/components/subscription/SubscriptionDetailSkeleton.vue',
    'src/components/subscription/SubscriptionDetailLogsHeader.vue',
    'src/components/AutoWashPolicyCard.vue',
    'src/components/AutoWashWeightsCard.vue',
  ]
  for (const rel of newFiles) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少拆分文件 ${rel}`)
  }

  for (const rel of [
    'src/views/SubscriptionDetail.vue',
    'src/components/subscription/SubscriptionDetailSkeleton.vue',
    'src/components/subscription/SubscriptionDetailLogsHeader.vue',
    'src/components/AutoWashPanel.vue',
    'src/components/AutoWashPolicyCard.vue',
    'src/components/AutoWashWeightsCard.vue',
  ]) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }

  // 375px 防溢出与表单骨架互斥
  assert.ok(detailSrc.includes('break-all'), 'SubscriptionDetail.vue 报告列表应含 break-all')
  const logsHeaderSrc = read('src/components/subscription/SubscriptionDetailLogsHeader.vue')
  assert.ok(logsHeaderSrc.includes('flex-wrap items-center gap-2'), 'SubscriptionDetailLogsHeader 应含 flex-wrap gap-2')

  const weightsSrc = read('src/components/AutoWashWeightsCard.vue')
  assert.ok(weightsSrc.includes('name="rules-empty"'), 'AutoWashWeightsCard 应暴露 #rules-empty slot')
  assert.ok(weightsSrc.includes('justify-between md:justify-start'), 'AutoWashWeightsCard 移动端字幕组工具条应合并顶行')

  assert.ok(washSrc.includes('<AutoWashPolicyCard') && washSrc.includes('v-else'), 'AutoWashPanel 加载态应与表单互斥')

  // Layout.vue nav.menu i18n
  const layoutSrc = read('src/views/Layout.vue') + '\n' + read('src/components/v2/LayoutMobileHeader.vue')
  assert.ok(!layoutSrc.includes('aria-label="Menu"'), 'Layout.vue 不应再硬编码 aria-label="Menu"')
  assert.ok(layoutSrc.includes(":aria-label=\"t('nav.menu')\""), 'Layout.vue 应使用 t(\'nav.menu\')')
  assert.equal(typeof zh.nav.menu, 'string')
  assert.equal(typeof en.nav.menu, 'string')
})
