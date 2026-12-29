import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'
import {
  proxyImage,
  extractQualityTags,
  formatSize,
  sourceBadgeClass,
} from '../src/utils/searchResultFormat.ts'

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

test('Phase 52A: SearchResultItemRow 拆分至 <130L 并抽离 searchResultFormat 与 SearchResultItemActions', () => {
  const rowRel = 'src/components/search/SearchResultItemRow.vue'
  const actionsRel = 'src/components/search/SearchResultItemActions.vue'
  const fmtRel = 'src/utils/searchResultFormat.ts'

  const row = read(rowRel)
  const actions = read(actionsRel)
  const fmt = read(fmtRel)

  assert.ok(row.split(/\r?\n/).length < 130, `SearchResultItemRow.vue 应 <130 行，当前 ${row.split(/\r?\n/).length} 行`)
  assert.ok(actions.split(/\r?\n/).length < 160, `SearchResultItemActions.vue 应 <160 行`)
  assert.ok(fmt.split(/\r?\n/).length < 160, `searchResultFormat.ts 应 <160 行`)

  assert.ok(row.includes('<SearchResultItemActions'))
  assert.match(row, /max-w-full truncate/)
  assert.match(row, /w-full lg:w-auto justify-start sm:justify-end/)
  assert.match(row, /break-words/)
  assert.doesNotMatch(row, /break-all/)
  assert.match(row, /t\('search\.quality\.chinese'\)/)

  assert.match(actions, /:aria-label="\$t\('search\.plugin\.open'\)"/)
  assert.match(actions, /:aria-label="\$t\('search\.action\.openSource'\)"/)

  assert.equal(proxyImage(''), '')
  assert.equal(proxyImage('/local.png'), '/local.png')
  assert.equal(proxyImage('//cdn.example.com/a.jpg'), '/api/proxy/image?url=https%3A%2F%2Fcdn.example.com%2Fa.jpg')
  assert.deepEqual(extractQualityTags('[Group] Anime 1080p HEVC 简日', 'CN'), ['1080P', 'HEVC', 'CN'])
  assert.equal(formatSize(0), '0 B')
  assert.equal(formatSize(512 * 1024 * 1024), '512.0 MB')
  assert.equal(formatSize(2 * 1024 * 1024 * 1024), '2.00 GB')
  assert.match(sourceBadgeClass('Mikan'), /v2-accent/)
  assert.match(sourceBadgeClass('Unknown'), /v2-surface-2/)
})

test('Phase 52A: MediaSyncCleanupPanel 拆分至 <150L 并抽离 MediaSyncBgmHeader', () => {
  const panelRel = 'src/components/MediaSyncCleanupPanel.vue'
  const headerRel = 'src/components/MediaSyncBgmHeader.vue'

  const panel = read(panelRel)
  const header = read(headerRel)

  assert.ok(panel.split(/\r?\n/).length < 150, `MediaSyncCleanupPanel.vue 应 <150 行，当前 ${panel.split(/\r?\n/).length} 行`)
  assert.ok(header.split(/\r?\n/).length < 160, `MediaSyncBgmHeader.vue 应 <160 行`)

  for (const marker of [
    '<MediaSyncBgmHeader',
    'useMediaSyncCleanup',
    'defineExpose',
    'data-testid="media-sync-retry"',
    'data-testid="media-sync-skeleton"',
    'v2-panel-muted',
    'animate-pulse',
    '<MediaSyncSection',
    '<SeedCleanupSection',
    "$t('settings.syncCleanup.cleanupEmpty')",
  ]) {
    assert.ok(panel.includes(marker), `MediaSyncCleanupPanel.vue 必须保留 ${marker}`)
  }

  assert.match(header, /inline-block break-all/)
  assert.ok(header.includes("bgmStatus.status === 'expired'"))
  assert.ok(header.includes("emit('check-bgm')"))
})

test('Phase 52A: LayoutDesktopNav aria-expanded、SubscriptionDetail flex-wrap 与模板零硬编码中文', () => {
  const nav = read('src/components/v2/LayoutDesktopNav.vue')
  const userMenu = read('src/components/v2/LayoutUserMenu.vue')
  const detail = read('src/views/SubscriptionDetail.vue') + '\n' + read('src/components/subscription/SubscriptionDetailStatusBar.vue')

  assert.match(userMenu, /:aria-expanded="isUserMenuOpen"/)
  assert.match(nav, /:title="t\('nav\.engineOnline'\)"/)
  assert.match(detail, /v2-panel border-red-500\/35 bg-red-500\/10 text-red-400 p-4 flex flex-wrap items-start gap-3/)

  for (const rel of [
    'src/components/search/SearchResultItemRow.vue',
    'src/components/search/SearchResultItemActions.vue',
    'src/components/MediaSyncCleanupPanel.vue',
    'src/components/MediaSyncBgmHeader.vue',
  ]) {
    const tpl = parse(read(rel)).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
