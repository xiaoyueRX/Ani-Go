import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  formatEpisodeLabel,
  formatHumanTaskTitle,
  formatEta,
  sortDownloadTasks,
  groupDownloadsByAnime,
} from '../src/utils/downloadFormat.ts'

const readSrc = rel => readFileSync(new URL('../src/' + rel, import.meta.url), 'utf8')

test('Phase 35A: Downloads/Layout/AlertCenterDrawer 行数瘦身达标且保留核心契约', () => {
  const dl = readSrc('views/Downloads.vue') + '\n' + readSrc('components/downloads/DownloadsContent.vue')
  assert.ok(readSrc('views/Downloads.vue').split('\n').length <= 320, `Downloads.vue 应 <=320L，当前 ${dl.split('\n').length}L`)
  assert.ok(dl.includes('<DownloadAnimeGroupList'), 'Downloads.vue 应挂载 DownloadAnimeGroupList')
  assert.ok(dl.includes('<DownloadFilterToolbar'), 'Downloads.vue 应挂载 DownloadFilterToolbar')

  const layout = readSrc('views/Layout.vue')
  assert.ok(layout.split('\n').length <= 420, `Layout.vue 应 <=420L，当前 ${layout.split('\n').length}L`)
  assert.ok(layout.includes('<LayoutMobileBottomNav'), 'Layout.vue 应挂载 LayoutMobileBottomNav')
  const bottomNav = readSrc('components/v2/LayoutMobileBottomNav.vue')
  assert.ok(bottomNav.includes('max-w-[72px] truncate'), 'LayoutMobileBottomNav 应包含 375px 防溢出类名')

  const drawer = readSrc('components/AlertCenterDrawer.vue')
  const drawerBundle = drawer + '\n' + readSrc('components/notification/AlertCenterFilterBar.vue')
  assert.ok(drawer.split('\n').length <= 310, `AlertCenterDrawer.vue 应 <=310L，当前 ${drawer.split('\n').length}L`)
  assert.ok(drawerBundle.includes('<AlertListItem'), 'AlertCenterDrawer 应挂载 AlertListItem')
  assert.ok(drawerBundle.includes('v-for="idx in 3"') && drawerBundle.includes('animate-pulse'), 'AlertCenterDrawer 应保留 3 条骨架屏')
  assert.ok(drawerBundle.includes('flex-wrap'), 'AlertCenterDrawer 工具栏应支持 flex-wrap')
})

test('Phase 35: downloadFormat 番剧分组、人话标题、ETA 与活跃优先排序正确', () => {
  assert.equal(formatEpisodeLabel(8), 'EP08')
  assert.equal(formatEpisodeLabel(12.5), 'EP12.5')
  assert.equal(formatEpisodeLabel(0), '')

  assert.equal(
    formatHumanTaskTitle({ name: '[LoliHouse] Frieren - 08.mkv', episode_number: 8, release_group: 'LoliHouse', resolution: '1080p' }),
    'EP08 · LoliHouse · 1080p'
  )
  assert.equal(formatHumanTaskTitle({ name: 'raw-file.mkv' }), 'raw-file.mkv')

  assert.equal(formatEta({ complete: false, speed_down: 1000, size: 10000, done: 5000 }), '5s')
  assert.equal(formatEta({ complete: true, speed_down: 1000, size: 10000, done: 10000 }), '')

  const tasks = [
    { hash: 'h1', name: 'unlinked.iso', save_path: '/dl', status: 'uploading', display_status: 'seeding', can_pause: true, can_resume: false, complete: true, progress: 1, speed_down: 0, speed_up: 100, size: 500, done: 500, pipeline_status: 'unlinked' },
    { hash: 'h2', name: 'imported.mkv', save_path: '/dl', status: 'uploading', display_status: 'seeding', can_pause: true, can_resume: false, complete: true, progress: 1, speed_down: 0, speed_up: 200, size: 1000, done: 1000, subscription_id: 2, anime_title: '迷宫饭', episode_number: 3, pipeline_status: 'imported' },
    { hash: 'h3', name: 'active.mkv', save_path: '/dl', status: 'downloading', display_status: 'downloading', can_pause: true, can_resume: false, complete: false, progress: 0.4, speed_down: 5000, speed_up: 0, size: 2000, done: 800, subscription_id: 1, anime_title: '葬送的芙莉莲', episode_number: 8, release_group: 'ANi', resolution: '1080p', pipeline_status: 'downloading' },
  ]

  const sortedBySize = sortDownloadTasks(tasks, 'size')
  assert.equal(sortedBySize[0].hash, 'h3')

  const groups = groupDownloadsByAnime(tasks, 'active')
  assert.equal(groups.length, 3)
  assert.equal(groups[0].subscriptionId, 1, '活跃番剧分组应置顶')
  assert.equal(groups[0].defaultExpanded, true, '活跃番剧分组默认展开')
  assert.equal(groups[1].subscriptionId, 2, '纯做种已入库分组次之')
  assert.equal(groups[1].defaultExpanded, false, '纯做种已入库分组默认折叠')
  assert.equal(groups[2].isUnlinked, true, '未关联任务应归入底部')
})

test('Phase 35: 新增与重构模板零硬编码中文', () => {
  const cjk = /[\u4e00-\u9fff]/
  for (const rel of [
    'views/Downloads.vue',
    'views/Layout.vue',
    'components/AlertCenterDrawer.vue',
    'components/notification/AlertListItem.vue',
    'components/v2/LayoutMobileBottomNav.vue',
    'components/downloads/DownloadAnimeGroupList.vue',
    'components/downloads/DownloadFilterToolbar.vue',
    'components/downloads/DownloadTaskList.vue',
  ]) {
    const src = readSrc(rel)
    const tmplStart = src.indexOf('<template>')
    const tmplEnd = src.lastIndexOf('</template>')
    assert.ok(tmplStart !== -1 && tmplEnd > tmplStart, `Missing template in ${rel}`)
    const offenders = src.slice(tmplStart, tmplEnd).split('\n').filter(line => {
      const s = line.trim()
      if (!s || s.startsWith('<!--')) return false
      if (rel === 'views/Layout.vue' && s.includes("locale === 'zh'") && s.includes("'中文'")) return false
      return cjk.test(s)
    })
    assert.deepEqual(offenders, [], `${rel} 模板存在硬编码中文:\n${offenders.join('\n')}`)
  }
})
