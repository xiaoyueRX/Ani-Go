import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')

test('Phase 8: Search.vue 拆分为 4 个展示子组件且行数收敛至 < 550', () => {
  const children = [
    'src/components/search/SearchSourceBar.vue',
    'src/components/search/SearchResultList.vue',
    'src/components/search/SearchIdlePanel.vue',
    'src/components/search/SearchGroupModal.vue',
  ]
  for (const rel of children) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
  }

  const searchSrc = read('src/views/Search.vue')
  const searchBundle = searchSrc + '\n' + read('src/components/search/SearchEmptyErrorState.vue')
  const lineCount = searchSrc.split(/\r?\n/).length
  assert.ok(lineCount < 550, `Search.vue 行数应 < 550，当前为 ${lineCount}`)

  for (const tag of ['<SearchSourceBar', '<SearchResultList', '<SearchIdlePanel', '<SearchGroupModal']) {
    assert.ok(searchBundle.includes(tag), `Search.vue 应挂载 ${tag}`)
  }

  // 核心契约保留
  assert.ok(searchSrc.includes('data-testid="search-loading-skeleton"'), '骨架屏应保留在 Search.vue')
  assert.ok(searchSrc.includes('animate-pulse'), '骨架屏应保留 animate-pulse')
  assert.ok(searchSrc.includes('handleSearchModalKeydown'), 'ESC 快捷键处理应保留在 Search.vue')
  assert.ok(searchSrc.includes('to="/subscriptions/new"'), '手动添加订阅入口应保留在 Search.vue header')
})

test('Phase 8: Search 子组件具备 375px 移动端防溢出与紧凑布局类', () => {
  const sourceBar = read('src/components/search/SearchSourceBar.vue') + '\n' + read('src/components/search/SearchSourceToggles.vue')
  assert.match(sourceBar, /overflow-x-auto/, '多源开关条窄屏应支持横向平滑滚动')
  assert.match(sourceBar, /flex-nowrap sm:flex-wrap/, '多源开关条窄屏应不换行横滑、桌面端可换行')

  const resultList = read('src/components/search/SearchResultList.vue') + '\n' + read('src/components/search/SearchFilterToolbar.vue')
  assert.match(resultList, /w-full sm:w-52/, '筛选输入框在 375px 窄屏应占满一行避免错位')
  assert.match(resultList, /sticky top-\[calc\(3\.5rem\+env\(safe-area-inset-top,0px\)\)\] lg:top-18/, '批量浮动栏应适配移动端紧凑吸顶位置')

  const groupModal = read('src/components/search/SearchGroupModal.vue')
  assert.match(groupModal, /max-h-\[90d?vh\] overflow-y-auto/, '字幕组弹窗应限制最大高度并允许滚动')
})

test('Phase 8: Search 新增中英文 i18n 词条 100% 对称', () => {
  const keys = [
    'sourcesLabel',
    'builtIn',
    'sourceEnabledToast',
    'sourceDisabledToast',
    'sourceToggleFailed',
  ]
  for (const k of keys) {
    assert.equal(typeof zh.search[k], 'string', `zh.search.${k} 缺失`)
    assert.equal(typeof en.search[k], 'string', `en.search.${k} 缺失`)
  }
  assert.deepEqual(Object.keys(zh.search.sourceTags).sort(), Object.keys(en.search.sourceTags).sort())
  assert.equal(typeof zh.search.error.rawDetails, 'string')
  assert.equal(typeof en.search.error.rawDetails, 'string')
  assert.equal(typeof zh.search.empty.noHistory, 'string')
  assert.equal(typeof en.search.empty.noHistory, 'string')
})
