import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length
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

test('Phase 43A: ScheduleDetailModal <= 185L 且拆出 ScheduleDetailSubgroups 补骨架与 375px 防挤压', () => {
  const modalRel = 'src/components/schedule/ScheduleDetailModal.vue'
  const subRel = 'src/components/schedule/ScheduleDetailSubgroups.vue'
  assert.ok(lineCount(modalRel) <= 185, `ScheduleDetailModal.vue 应 <= 185L，当前 ${lineCount(modalRel)}L`)

  const modal = read(modalRel)
  const sub = read(subRel)
  assert.match(modal, /import ScheduleDetailSubgroups from '\.\/ScheduleDetailSubgroups\.vue'/)
  assert.match(modal, /data-testid="schedule-detail-skeleton"/)
  assert.match(modal, /max-h-\[90d?vh\] overflow-y-auto/)
  assert.match(modal, /onEscape:|@cancel\.prevent/)
  assert.match(sub, /data-testid="schedule-subgroups-skeleton"/)
  assert.match(sub, /animate-pulse/)
  assert.match(sub, /min-w-0 flex-1 truncate/)
})

test('Phase 43A: PluginPanel <= 185L 且拆出 PluginPanelActionList 补骨架与 STRM 滚动上限', () => {
  const panelRel = 'src/components/PluginPanel.vue'
  const listRel = 'src/components/PluginPanelActionList.vue'
  assert.ok(lineCount(panelRel) <= 185, `PluginPanel.vue 应 <= 185L，当前 ${lineCount(panelRel)}L`)

  const panel = read(panelRel)
  const list = read(listRel)
  assert.match(panel, /import PluginPanelActionList from '\.\/PluginPanelActionList\.vue'/)
  assert.match(panel + '\n' + read('src/composables/usePluginPanel.ts'), /from '\.(?:\.\/composables)?\/useCloud115Strm'/)
  assert.match(panel, /from '\.\/Cloud115StrmConfigCard\.vue'/)
  assert.match(list, /data-testid="plugin-panel-action-skeleton"/)
  assert.match(list, /max-h-60 overflow-y-auto/)
  assert.match(list, /break-all/)
  assert.match(list, /\[overflow-wrap:anywhere\]/)
})

test('Phase 43A: 拆分组件模板零硬编码中文且 zh/en 叶子键 100% 对称', () => {
  const files = [
    'src/components/schedule/ScheduleDetailModal.vue',
    'src/components/schedule/ScheduleDetailSubgroups.vue',
    'src/components/PluginPanel.vue',
    'src/components/PluginPanelActionList.vue',
  ]
  const privateIpRe = /\b(?:192\.168|10\.\d+|172\.(?:1[6-9]|2\d|3[01]))\.\d+\.\d+\b/
  for (const rel of files) {
    const src = read(rel)
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得硬编码私有 IP`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
