import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'

const readSrc = rel => readFileSync(new URL('../src/' + rel, import.meta.url), 'utf8')

test('Phase 40A: SubscriptionRuleEditor 与 Downloads 瘦身达标且保留移动端热区与无截断错误', () => {
  const ruleEditor = readSrc('components/v2/SubscriptionRuleEditor.vue')
  assert.ok(ruleEditor.split('\n').length < 180, `SubscriptionRuleEditor.vue 应 <180L，当前 ${ruleEditor.split('\n').length}L`)
  assert.ok(ruleEditor.includes('<RuleKeywordTagSection'), '应挂载 RuleKeywordTagSection')
  assert.ok(ruleEditor.includes('<RuleRawJsonDrawer'), '应挂载 RuleRawJsonDrawer')
  assert.ok(ruleEditor.includes('min-w-0'), '输入框应包含 min-w-0')
  assert.ok(ruleEditor.includes('min-h-[34px]'), '按钮热区应达到 min-h-[34px]')

  const tagSection = readSrc('components/v2/RuleKeywordTagSection.vue')
  assert.ok(tagSection.includes('min-w-0'), 'RuleKeywordTagSection 输入框应包含 min-w-0')
  assert.ok(tagSection.includes('min-h-[34px]'), 'RuleKeywordTagSection 预设按钮应包含 min-h-[34px]')

  const dl = readSrc('views/Downloads.vue') + '\n' + readSrc('components/downloads/DownloadsContent.vue')
  assert.ok(readSrc('views/Downloads.vue').split('\n').length < 230, `Downloads.vue 应 <230L，当前 ${dl.split('\n').length}L`)
  assert.ok(dl.includes('<DownloadsHeaderBar'), '应挂载 DownloadsHeaderBar')
  assert.ok(dl.includes('<DownloadsStateView'), '应挂载 DownloadsStateView')

  const stateView = readSrc('components/downloads/DownloadsStateView.vue')
  assert.ok(stateView.includes('animate-pulse'), 'DownloadsStateView 应保留 animate-pulse 骨架屏')
  assert.ok(stateView.includes('break-all'), 'DownloadsStateView 错误横幅应使用 break-all 防止 375px 截断')
})

test('Phase 40A: 新拆分组件模板零硬编码中文', () => {
  const cjk = /[\u4e00-\u9fff]/
  for (const rel of [
    'components/v2/SubscriptionRuleEditor.vue',
    'components/v2/RuleKeywordTagSection.vue',
    'components/v2/RuleRawJsonDrawer.vue',
    'views/Downloads.vue',
    'components/downloads/DownloadsHeaderBar.vue',
    'components/downloads/DownloadsStateView.vue',
  ]) {
    const src = readSrc(rel)
    const tmplStart = src.indexOf('<template>')
    const tmplEnd = src.lastIndexOf('</template>')
    assert.ok(tmplStart !== -1 && tmplEnd > tmplStart, `Missing template in ${rel}`)
    const offenders = src.slice(tmplStart, tmplEnd).split('\n').filter(line => {
      const s = line.trim()
      if (!s || s.startsWith('<!--')) return false
      return cjk.test(s)
    })
    assert.deepEqual(offenders, [], `${rel} 模板存在硬编码中文:\n${offenders.join('\n')}`)
  }
})
