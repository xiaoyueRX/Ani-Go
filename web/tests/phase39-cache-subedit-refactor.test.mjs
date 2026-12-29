import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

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

test('Phase 39A: CacheStatsCard 瘦身至 <200L 并抽离 CacheSourceHealthBadge / CacheLayerCard / cacheStatsFormat', () => {
  const cardSrc = read('src/components/v2/CacheStatsCard.vue')
  const badgeSrc = read('src/components/v2/CacheSourceHealthBadge.vue')
  const layerSrc = read('src/components/v2/CacheLayerCard.vue')
  const fmtSrc = read('src/components/v2/cacheStatsFormat.ts')

  const cardLines = cardSrc.split(/\r?\n/).length
  assert.ok(cardLines < 200, `CacheStatsCard.vue 应 < 200 行，当前 ${cardLines} 行`)
  assert.ok(cardSrc.includes('<CacheSourceHealthBadge'))
  assert.ok(cardSrc.includes('<CacheLayerCard'))
  assert.ok((cardSrc + read('src/components/v2/CacheStatsHeader.vue')).includes('whitespace-nowrap'))
  assert.ok(badgeSrc.includes('cache-stats-cooldown-active'))
  assert.ok(badgeSrc.includes('cache-stats-acgrip-cooldown'))
  assert.ok(badgeSrc.includes('cache-stats-bgm-auth-cooldown'))
  assert.ok(layerSrc.includes('cache-low-hit-badge'))
  assert.ok(layerSrc.includes('cache-stale-hits'))
  assert.ok(fmtSrc.includes('isLowHitRate') && fmtSrc.includes('progressBarClass'))
})

test('Phase 39A: SubscriptionEditForm 瘦身至 <200L 并抽离 SubscriptionWashOverrideForm，修复 375px 网格与占位符 i18n', () => {
  const editSrc = read('src/components/SubscriptionEditForm.vue')
  const washSrc = read('src/components/SubscriptionWashOverrideForm.vue')
  const compSrc = read('src/composables/useWashOverrideForm.ts')

  const editLines = editSrc.split(/\r?\n/).length
  assert.ok(editLines < 200, `SubscriptionEditForm.vue 应 < 200 行，当前 ${editLines} 行`)
  assert.ok(editSrc.includes('<SubscriptionWashOverrideForm'))
  assert.ok(editSrc.includes('id="subscription-download-directory"'))
  assert.ok(editSrc.includes('<SubscriptionRuleEditor'))
  assert.ok(editSrc.includes('grid-cols-1 sm:grid-cols-3'))
  assert.ok(editSrc.includes("t('edit.label.stallTimeoutPlaceholder')"))
  assert.ok(!editSrc.includes('0 = 默认 (24h)'))
  assert.ok(editSrc.includes('value="剧场版"') && editSrc.includes('value="特别篇"'))
  assert.ok(washSrc.includes('defineModel'))
  assert.ok(compSrc.includes('buildWashPolicyJSON'))
})

test('Phase 39A: 新增与拆分组件模板无非枚举硬编码中文且 zh/en 叶子键 100% 对称', () => {
  const strictNoZh = [
    'src/components/v2/CacheStatsCard.vue',
    'src/components/v2/CacheSourceHealthBadge.vue',
    'src/components/v2/CacheLayerCard.vue',
    'src/components/SubscriptionWashOverrideForm.vue',
  ]
  for (const rel of strictNoZh) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  const editTpl = stripHtmlComments(parse(read('src/components/SubscriptionEditForm.vue')).descriptor.template?.content ?? '')
    .replace(/value="剧场版"/g, '')
    .replace(/value="特别篇"/g, '')
  assert.equal(hasChinese(editTpl), false, 'SubscriptionEditForm 除后端枚举值外不得含硬编码中文')

  assert.equal(typeof zh.edit.label.stallTimeoutPlaceholder, 'string')
  assert.equal(typeof en.edit.label.stallTimeoutPlaceholder, 'string')
  assert.equal(typeof zh.cacheStats.acgripCooldownActive, 'string')
  assert.equal(typeof en.cacheStats.acgripCooldownActive, 'string')
  assert.equal(typeof zh.cacheStats.bgmAuthCooldownActive, 'string')
  assert.equal(typeof en.cacheStats.bgmAuthCooldownActive, 'string')
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
