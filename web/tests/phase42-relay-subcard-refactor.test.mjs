import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')
const lineCount = src => src.trimEnd().split('\n').length

test('Phase 42: RemoteRelayTransferForm 拆分行数、热区与移动端内边距适配', () => {
  assert.ok(
    existsSync(new URL('../src/components/RemoteRelayTransferModeFields.vue', import.meta.url)),
    '缺少子组件 RemoteRelayTransferModeFields.vue',
  )

  const formSrc = read('src/components/RemoteRelayTransferForm.vue')
  const modeFieldsSrc = read('src/components/RemoteRelayTransferModeFields.vue')
  const formLines = lineCount(formSrc)
  assert.ok(formLines < 180, `RemoteRelayTransferForm.vue 应瘦身至 <180 行，当前 ${formLines}`)

  assert.ok(formSrc.includes('<RemoteRelayTransferModeFields'), 'RemoteRelayTransferForm 应挂载 RemoteRelayTransferModeFields')
  assert.ok(formSrc.includes('p-4 sm:p-6'), 'RemoteRelayTransferForm 卡片内边距应为 p-4 sm:p-6')
  assert.equal(formSrc.includes('p-5 sm:p-6'), false, 'RemoteRelayTransferForm 不应残留 p-5 sm:p-6')

  // 密码显隐按钮最小热区 >= 32px
  const nodeFieldsSrc = read('src/components/RemoteRelayNodeFields.vue')
  assert.ok((formSrc + '\n' + nodeFieldsSrc).includes('min-w-8 min-h-8'), 'RemoteRelayTransferForm/NodeFields 密码显隐按钮应包含 min-w-8 min-h-8')
  assert.ok(modeFieldsSrc.includes('min-w-8 min-h-8'), 'RemoteRelayTransferModeFields 密码显隐按钮应包含 min-w-8 min-h-8')

  const formTpl = parse(formSrc).descriptor.template?.content ?? ''
  const fieldsTpl = parse(modeFieldsSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(formTpl)), false, 'RemoteRelayTransferForm 模板不得含硬编码中文')
  assert.equal(hasChinese(stripHtmlComments(fieldsTpl)), false, 'RemoteRelayTransferModeFields 模板不得含硬编码中文')
})

test('Phase 42: SubscriptionCard 抽离 useSubscriptionCover、瘦身与 375px/触屏端适配', () => {
  assert.ok(
    existsSync(new URL('../src/composables/useSubscriptionCover.ts', import.meta.url)),
    '缺少 composable: src/composables/useSubscriptionCover.ts',
  )

  const cardSrc = read('src/components/SubscriptionCard.vue')
  const cardLines = lineCount(cardSrc)
  assert.ok(cardLines < 225, `SubscriptionCard.vue 应瘦身至 <225 行，当前 ${cardLines}`)

  assert.ok(cardSrc.includes('useSubscriptionCover'), 'SubscriptionCard 应使用 useSubscriptionCover')
  assert.ok(cardSrc.includes('max-sm:opacity-100'), 'SubscriptionCard 触屏端操作按钮在移动端应默认可见')
  assert.ok(cardSrc.includes('w-8 h-8 sm:w-7 sm:h-7'), 'SubscriptionCard 移动端操作按钮热区应增大至 32px')
  assert.ok(cardSrc.includes('flex-wrap items-center gap-x-1.5 gap-y-1'), 'SubscriptionCard 底部元信息条应支持窄屏换行防挤压')
  assert.ok(cardSrc.includes('max-w-full'), 'SubscriptionCard 字幕组徽标应包含 max-w-full 防溢出')
  assert.ok(cardSrc.includes('whitespace-nowrap shrink-0'), 'SubscriptionCard stalled 徽标应防截断')

  const cardTpl = parse(cardSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(cardTpl)), false, 'SubscriptionCard 模板不得含硬编码中文')
})
