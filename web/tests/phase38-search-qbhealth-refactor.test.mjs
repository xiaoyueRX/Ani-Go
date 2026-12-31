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

test('Phase 38A: SearchResultList 瘦身至 <=210L 并抽离 SearchResultItemRow', () => {
  const listRaw = read('src/components/search/SearchResultList.vue')
  const listSrc = listRaw + '\n' + read('src/components/search/SearchFilterToolbar.vue')
  const rowSrc = read('src/components/search/SearchResultItemRow.vue')

  const listLines = listRaw.split(/\r?\n/).length
  assert.ok(listLines <= 210, `SearchResultList.vue 应 <= 210 行，当前 ${listLines} 行`)
  assert.ok(listSrc.includes('export interface SearchTorrentItem'))
  assert.match(listSrc, /w-full sm:w-52/)
  assert.match(listSrc, /sticky top-\[calc\(3\.5rem\+env\(safe-area-inset-top,0px\)\)\] lg:top-18/)
  assert.ok(listSrc.includes('<SearchResultItemRow'))
  assert.ok(listSrc.includes("search.filterEmpty"))
  assert.ok(listSrc.includes('data-testid="search-filter-empty"'))

  assert.match(rowSrc, /break-words/)
  assert.doesNotMatch(rowSrc, /break-all/)
  assert.match(rowSrc, /w-full lg:w-auto justify-start sm:justify-end/)
})

test('Phase 38A: QBHealthPanel 瘦身至 <=260L 并抽离 QBHealthHeader', () => {
  const panelSrc = read('src/components/QBHealthPanel.vue')
  const headerSrc = read('src/components/QBHealthHeader.vue')

  const panelLines = panelSrc.split(/\r?\n/).length
  assert.ok(panelLines <= 260, `QBHealthPanel.vue 应 <= 260 行，当前 ${panelLines} 行`)
  assert.ok(panelSrc.includes('<QBHealthHeader'))
  assert.ok(panelSrc.includes('useQBHealthPanel'))
  assert.ok(panelSrc.includes('defineExpose'))
  assert.ok(panelSrc.includes('fetchHealth'))
  assert.ok(panelSrc.includes('scanOrphans'))
  assert.ok(panelSrc.includes('data-testid="qb-health-skeleton"'))
  assert.ok(panelSrc.includes('data-testid="qb-health-retry"'))
  assert.ok(panelSrc.includes('break-words line-clamp-2'))
  assert.match(panelSrc, /sm:hidden/)

  assert.match(headerSrc, /whitespace-nowrap/)
  assert.match(headerSrc, /min-w-0 truncate/)
})

test('Phase 38A: 模板零硬编码中文且 zh/en 叶子键 100% 对称', () => {
  const files = [
    'src/components/search/SearchResultList.vue',
    'src/components/search/SearchResultItemRow.vue',
    'src/components/QBHealthPanel.vue',
    'src/components/QBHealthHeader.vue',
  ]
  for (const rel of files) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  assert.equal(typeof zh.search.filterEmpty, 'string')
  assert.equal(typeof en.search.filterEmpty, 'string')
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
