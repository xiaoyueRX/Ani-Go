import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import {
  formatSize,
  formatSpeed,
  formatDuration,
  calcPercent,
} from '../src/utils/downloadFormat.ts'

const readSrc = rel => readFileSync(new URL('../src/' + rel, import.meta.url), 'utf8')

test('Phase 26: Downloads.vue 拆解后严格小于 400 行且保留核心契约挂载', () => {
  const dl = readSrc('views/Downloads.vue') + '\n' + readSrc('components/downloads/DownloadsContent.vue') + '\n' + readSrc('components/downloads/DownloadsDialogs.vue')
  const lineCount = readSrc('views/Downloads.vue').split('\n').length
  assert.ok(lineCount < 400, `Downloads.vue 应 < 400L，当前 ${lineCount}L`)

  for (const marker of [
    '<DownloadTelemetryBar',
    '<DownloadTaskList',
    '<DownloadDeleteDialog',
    '<DownloadAddDialog',
    'ref="healthPanel"',
    'locateTaskByHash',
    'handleDownloadModalKeydown',
    'isDownloaderUnavailableError',
  ]) {
    assert.ok(dl.includes(marker), `Downloads.vue 必须保留 ${marker}`)
  }
})

test('Phase 26: downloadFormat.ts 纯函数边界值正确', () => {
  assert.equal(formatSize(0), '0 B')
  assert.equal(formatSize(-100), '0 B')
  assert.equal(formatSize(Number.NaN), '0 B')
  assert.equal(formatSize(500_000), '500 KB')
  assert.equal(formatSize(2_500_000), '2.5 MB')
  assert.equal(formatSize(1_500_000_000), '1.50 GB')

  assert.equal(formatSpeed(0), '0 B/s')
  assert.equal(formatSpeed(-1), '0 B/s')
  assert.equal(formatSpeed(512_000), '512 KB/s')
  assert.equal(formatSpeed(3_200_000), '3.2 MB/s')

  assert.equal(formatDuration(undefined), '0s')
  assert.equal(formatDuration(0), '0s')
  assert.equal(formatDuration(-5), '0s')
  assert.equal(formatDuration(45), '45s')
  assert.equal(formatDuration(125), '2m 5s')
  assert.equal(formatDuration(3661), '1h 1m')
  assert.equal(formatDuration(90061), '1d 1h')

  assert.equal(calcPercent({ complete: true, progress: 0.2, size: 100, done: 20 }), 100)
  assert.equal(calcPercent({ complete: false, progress: 1, size: 100, done: 100 }), 99)
  assert.equal(calcPercent({ complete: false, progress: -0.2, size: 100, done: 0 }), 0)
  assert.equal(calcPercent({ complete: false, progress: Number.NaN, size: 200, done: 50 }), 25)
  assert.equal(calcPercent({ complete: false, progress: Number.NaN, size: 0, done: 0 }), 0)
})

test('Phase 26: 拆出的子组件零硬编码中文且保留 tabular-nums 与 36px 触控热区', () => {
  const cjk = /[\u4e00-\u9fff]/
  for (const rel of [
    'views/Downloads.vue',
    'components/downloads/DownloadTelemetryBar.vue',
    'components/downloads/DownloadTaskList.vue',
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
    assert.deepEqual(offenders, [], `${rel} 模板中存在硬编码中文:\n${offenders.join('\n')}`)
  }

  const telemetry = readSrc('components/downloads/DownloadTelemetryBar.vue')
  assert.ok((telemetry.match(/tabular-nums/g) || []).length >= 4, 'DownloadTelemetryBar 应保留 4 处 tabular-nums')

  const taskList = readSrc('components/downloads/DownloadTaskList.vue') + '\n' + readSrc('components/downloads/DownloadTaskRow.vue') + '\n' + readSrc('components/downloads/DownloadTaskRowActions.vue')
  const hitTargets = taskList.match(/w-9 h-9 min-w-\[36px\] min-h-\[36px\]/g) || []
  assert.equal(hitTargets.length, 3, 'DownloadTaskList 应保留恢复/暂停/删除 3 个 36px 触控热区按钮')
})
