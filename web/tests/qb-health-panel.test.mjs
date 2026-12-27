import test from 'node:test'
import assert from 'node:assert/strict'
import { view } from './view.mjs'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const HASH_A = 'a'.repeat(40)
const HASH_B = 'b'.repeat(40)
const HASH_C = 'c'.repeat(40)

function leafKeys(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj || {})) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      out.push(...leafKeys(v, full))
    } else {
      out.push(full)
    }
  }
  return out.sort()
}

test('qB 健康巡检正确加载摘要、防止过期响应覆盖并按严重度排序异常任务', async () => {
  const pending = []
  const tasks = [
    { hash: HASH_A, name: 'Normal Downloading', status: 'downloading', display_status: 'downloading', progress: 0.5, size: 1e9, done: 5e8 },
    { hash: HASH_B, name: 'Stalled Anime', status: 'stalledDL', display_status: 'downloading', progress: 0.2, size: 8e8, done: 1.6e8 },
    { hash: HASH_C, name: 'Missing Disk Anime', status: 'missingFiles', display_status: 'error', progress: 1, size: 1.2e9, done: 1.2e9 },
  ]
  const { component: c } = view('components/QBHealthPanel', {
    get: () => new Promise(resolve => pending.push(resolve)),
  }, { props: { tasks } })

  assert.equal(c.abnormalTasks.value.length, 2)
  assert.equal(c.abnormalTasks.value[0].task.hash, HASH_C)
  assert.equal(c.abnormalTasks.value[0].severity, 'critical')
  assert.equal(c.abnormalTasks.value[1].task.hash, HASH_B)
  assert.equal(c.abnormalTasks.value[1].severity, 'warning')

  const older = c.fetchHealth()
  const newer = c.fetchHealth()
  pending[1]({
    data: {
      downloader: 'qBittorrent',
      connected: true,
      connection_status: 'connected',
      version: 'v5.3.1',
      checked_at: '2026-12-27T04:00:00Z',
      download_speed: 1024,
      upload_speed: 2048,
      dht_nodes: 88,
      stats: {
        total: 3, active: 1, downloading: 2, seeding: 0, paused: 0,
        stalled: 1, stalled_upload: 0, error: 1, missing_files: 1, checking: 0,
        by_state: { downloading: 1, stalleddl: 1, missingfiles: 1 },
      },
      disk: { source: 'local_fs', free_bytes: 50e9, free_gb: 50, threshold_gb: 10, warning: false, level: 'ok' },
      warnings: ['检测到 1 个文件缺失种子 (missingFiles)', '检测到 1 个下载停滞或元数据卡住种子'],
    },
  })
  await newer

  pending[0]({
    data: {
      downloader: 'qBittorrent',
      connected: false,
      connection_status: 'unreachable',
      version: 'v4.0.0',
      checked_at: '2026-12-27T03:00:00Z',
      stats: { total: 0, active: 0, downloading: 0, seeding: 0, paused: 0, stalled: 0, stalled_upload: 0, error: 0, missing_files: 0, checking: 0, by_state: {} },
      disk: { source: 'none', free_bytes: 0, free_gb: 0, threshold_gb: 10, warning: false, level: 'unknown' },
      warnings: ['旧错误'],
    },
  })
  await older

  assert.equal(c.health.value.version, 'v5.3.1')
  assert.equal(c.stalledDLCount.value, 1)
  assert.equal(c.clientErrorCount.value, 0)
  assert.equal(c.hasCriticalAlert.value, true)
  assert.equal(c.healthWarnings.value.length, 2)
})

test('扫描孤儿种子仅自动勾选可清理项并阻止选择受保护种子', async () => {
  const getCalls = []
  const { component: c } = view('components/QBHealthPanel', {
    get: async (path, config) => {
      getCalls.push([path, config])
      return {
        data: {
          downloader: 'qBittorrent',
          connection_status: 'connected',
          scanned_at: '2026-12-27T04:01:00Z',
          dry_run: true,
          total_torrents: 5,
          orphan_count: 2,
          protected_count: 1,
          removable_count: 1,
          total_bytes: 1500000000,
          orphans: [
            { hash: HASH_A, name: 'Orphan Removable', status: 'stoppedDL', size: 500000000, progress: 0.1, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false },
            { hash: HASH_B, name: 'Orphan Protected', status: 'uploading', size: 1000000000, progress: 1, speed_down: 0, speed_up: 1024, managed: false, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: true, protected_reasons: ['unmanaged_torrent', 'active_seeding'] },
          ],
        },
      }
    },
  })

  c.checkLocalFiles.value = true
  await c.scanOrphans()

  assert.equal(getCalls.length, 1)
  assert.equal(getCalls[0][0], '/downloads/orphans')
  assert.deepEqual(JSON.parse(JSON.stringify(getCalls[0][1])), { params: { check_local_files: 'true' } })
  assert.deepEqual(Array.from(c.selectedOrphanHashes.value), [HASH_A])

  // 受保护种子无法被勾选
  c.toggleOrphanSelection(HASH_B)
  assert.deepEqual(Array.from(c.selectedOrphanHashes.value), [HASH_A])

  // 可清理种子可取消并重新勾选
  c.toggleOrphanSelection(HASH_A)
  assert.deepEqual(Array.from(c.selectedOrphanHashes.value), [])
  c.selectAllRemovableOrphans()
  assert.deepEqual(Array.from(c.selectedOrphanHashes.value), [HASH_A])
})

test('孤儿清理严格执行两步防误删：先 dry_run=true 预览，二次确认后才 dry_run=false 并刷新', async () => {
  const postCalls = []
  const getCalls = []
  let deletePending = null

  const { component: c, emitted, notices } = view('components/QBHealthPanel', {
    get: async path => {
      getCalls.push(path)
      if (path === '/downloads/qb/health') {
        return { data: { downloader: 'qBittorrent', connected: true, connection_status: 'connected', stats: { total: 1, active: 0, downloading: 0, seeding: 0, paused: 1, stalled: 0, stalled_upload: 0, error: 0, missing_files: 0, checking: 0, by_state: {} }, disk: { source: 'none', free_bytes: 0, free_gb: 0, threshold_gb: 10, warning: false, level: 'unknown' }, warnings: [] } }
      }
      return { data: { downloader: 'qBittorrent', connection_status: 'connected', scanned_at: '2026-12-27T04:05:00Z', dry_run: true, total_torrents: 1, orphan_count: 0, protected_count: 0, removable_count: 0, total_bytes: 0, orphans: [] } }
    },
    post: async (path, body) => {
      postCalls.push({ path, body: JSON.parse(JSON.stringify(body)) })
      if (body.dry_run === true) {
        return {
          data: {
            dry_run: true,
            delete_files: Boolean(body.delete_files),
            connection_status: 'connected',
            scanned_at: '2026-12-27T04:04:00Z',
            total_torrents: 3,
            orphan_count: 2,
            deleted: [],
            skipped: [{ hash: HASH_B, name: 'Protected', reason: 'unmanaged_torrent,active_seeding' }],
            failed: [],
            candidates: [
              { hash: HASH_A, name: 'Removable Orphan', status: 'stoppedDL', size: 734003200, progress: 0.1, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false },
              { hash: HASH_B, name: 'Protected', status: 'uploading', size: 104857600, progress: 1, speed_down: 0, speed_up: 100, managed: false, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: true, protected_reasons: ['unmanaged_torrent', 'active_seeding'] },
            ],
            message: 'dry-run 预览完成：共检测到 2 个孤儿种子，候选 2 个，预计拦截跳过 1 个（未执行任何删除）',
          },
        }
      }
      return new Promise(resolve => { deletePending = resolve })
    },
  })

  // Step 1: 打开预览必须只发送 dry_run: true，且只包含后端允许字段
  await c.openCleanupPreview()
  assert.equal(postCalls.length, 1)
  assert.equal(postCalls[0].path, '/downloads/orphans/cleanup')
  assert.equal(postCalls[0].body.dry_run, true)
  assert.equal(postCalls[0].body.delete_files, false)
  assert.equal(c.showCleanupModal.value, true)
  assert.deepEqual(Array.from(c.executableHashes.value), [HASH_A])
  assert.equal(c.executableBytes.value, 734003200)
  assert.equal(c.canConfirmCleanup.value, true)

  // 开启 delete_files 时必须重新 dry-run 预览，且未勾选二次确认前禁用实删按钮
  c.deleteFiles.value = true
  await c.onDeleteFilesToggle()
  assert.equal(postCalls.length, 2)
  assert.equal(postCalls[1].body.dry_run, true)
  assert.equal(postCalls[1].body.delete_files, true)
  assert.equal(postCalls[1].body.confirm_delete_files, true)
  assert.equal(c.canConfirmCleanup.value, false)

  // 显式确认删除文件后允许执行 Step 2，且阻止重复提交
  c.confirmDeleteFiles.value = true
  assert.equal(c.canConfirmCleanup.value, true)

  const exec1 = c.confirmCleanup()
  const exec2 = c.confirmCleanup()
  assert.equal(postCalls.length, 3)
  assert.deepEqual(postCalls[2].body, {
    dry_run: false,
    hashes: [HASH_A],
    delete_files: true,
    confirm_delete_files: true,
    check_local_files: false,
  })

  deletePending({
    data: {
      dry_run: false,
      delete_files: true,
      connection_status: 'connected',
      scanned_at: '2026-12-27T04:05:00Z',
      total_torrents: 3,
      orphan_count: 1,
      deleted: [{ hash: HASH_A, name: 'Removable Orphan', status: 'stoppedDL', reasons: ['untracked'] }],
      skipped: [],
      failed: [],
      message: '孤儿清理完成：删除 1 个，跳过 0 个，失败 0 个 (delete_files=true)',
    },
  })
  await Promise.all([exec1, exec2])

  assert.equal(c.showCleanupModal.value, false)
  assert.equal(c.lastCleanupResult.value.deleted.length, 1)
  assert.equal(notices[0].type, 'success')
  assert.deepEqual(emitted, [['refresh-queue']])
  assert.ok(getCalls.includes('/downloads/qb/health'))
  assert.ok(getCalls.includes('/downloads/orphans'))
})

test('断网状态或无可执行孤儿时禁用二次确认按钮，拒绝发送 dry_run=false', async () => {
  const postCalls = []
  const { component: c } = view('components/QBHealthPanel', {
    post: async (path, body) => {
      postCalls.push({ path, body })
      return {
        data: {
          dry_run: true,
          delete_files: false,
          connection_status: 'disconnected',
          scanned_at: '2026-12-27T04:04:00Z',
          total_torrents: 1,
          orphan_count: 1,
          deleted: [],
          skipped: [],
          failed: [],
          candidates: [
            { hash: HASH_A, name: 'Orphan', status: 'stoppedDL', size: 1024, progress: 0, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false },
          ],
          message: 'dry-run 预览完成',
        },
      }
    },
  })

  await c.openCleanupPreview()
  assert.equal(c.isPreviewDisconnected.value, true)
  assert.equal(c.canConfirmCleanup.value, false)
  await c.confirmCleanup()
  assert.equal(postCalls.length, 1)
  assert.equal(postCalls[0].body.dry_run, true)
})

test('中英文国际化文案在 downloads.health 与 downloads.orphans 键集完全对齐', () => {
  assert.deepEqual(leafKeys(zh.downloads.health), leafKeys(en.downloads.health))
  assert.deepEqual(leafKeys(zh.downloads.orphans), leafKeys(en.downloads.orphans))
  assert.ok(leafKeys(zh.downloads.health).length >= 15)
  assert.ok(leafKeys(zh.downloads.orphans).length >= 30)
})

test('会话令牌变更后取消孤儿清理弹窗并拒绝提交 dry_run=false', async () => {
  const storage = new Map([['token', 'sess-1']])
  const postCalls = []
  const { component: c } = view('components/QBHealthPanel', {
    post: async (path, body, options) => {
      postCalls.push({ path, body: JSON.parse(JSON.stringify(body)), options })
      return {
        data: {
          dry_run: true,
          delete_files: false,
          connection_status: 'connected',
          scanned_at: '2026-12-27T04:06:00Z',
          total_torrents: 1,
          orphan_count: 1,
          deleted: [],
          skipped: [],
          failed: [],
          candidates: [
            { hash: HASH_A, name: 'Session Guard Orphan', status: 'stoppedDL', size: 1024, progress: 0.1, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false },
          ],
          message: 'dry-run 预览完成',
        },
      }
    },
  }, { storage })

  await c.openCleanupPreview()
  assert.equal(postCalls.length, 1)
  assert.equal(postCalls[0].options.confirmedSession, 'sess-1')
  assert.equal(postCalls[0].options.signal.aborted, false)
  assert.equal(c.showCleanupModal.value, true)
  assert.equal(c.canConfirmCleanup.value, true)

  // 切换登录态后点击二次确认必须中止并关闭弹窗，不得发出实删请求
  storage.set('token', 'sess-2')
  await c.confirmCleanup()
  assert.equal(postCalls.length, 1)
  assert.equal(c.showCleanupModal.value, false)
  assert.equal(postCalls[0].options.signal.aborted, true)
})

test('切换 delete_files 或关闭弹窗时忽略过期 dry-run 预览响应并翻译复合拦截原因', async () => {
  const pending = []
  const { component: c } = view('components/QBHealthPanel', {
    post: (_path, body) => new Promise(resolve => pending.push({ body: JSON.parse(JSON.stringify(body)), resolve })),
  })

  const firstPreview = c.openCleanupPreview()
  assert.equal(pending.length, 1)
  assert.equal(pending[0].body.delete_files, false)

  c.deleteFiles.value = true
  const secondPreview = c.onDeleteFilesToggle()
  assert.equal(pending.length, 2)
  assert.equal(pending[1].body.delete_files, true)
  assert.equal(pending[1].body.confirm_delete_files, true)

  // 新预览先返回（包含受保护的 refuse_delete_files_for_tracked_record 拦截）
  pending[1].resolve({
    data: {
      dry_run: true,
      delete_files: true,
      connection_status: 'connected',
      scanned_at: '2026-12-27T04:07:00Z',
      total_torrents: 1,
      orphan_count: 1,
      deleted: [],
      skipped: [{ hash: HASH_A, name: 'Tracked Orphan', reason: 'refuse_delete_files_for_tracked_record,high_progress' }],
      failed: [],
      candidates: [
        { hash: HASH_A, name: 'Tracked Orphan', status: 'missingFiles', size: 2048, progress: 0.9, speed_down: 0, speed_up: 0, managed: true, in_episodes: true, in_download_records: true, shared_episode_count: 1, local_file_missing: true, reasons: ['missing_files'], protected: false },
      ],
      message: 'dry-run 预览完成',
    },
  })
  await secondPreview

  // 旧预览晚到时不得覆盖新预览
  pending[0].resolve({
    data: {
      dry_run: true,
      delete_files: false,
      connection_status: 'connected',
      scanned_at: '2026-12-27T04:06:50Z',
      total_torrents: 1,
      orphan_count: 1,
      deleted: [],
      skipped: [],
      failed: [],
      candidates: [
        { hash: HASH_A, name: 'Stale Candidate', status: 'stoppedDL', size: 2048, progress: 0.1, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false },
      ],
      message: 'stale',
    },
  })
  await firstPreview

  assert.equal(c.previewResult.value.delete_files, true)
  assert.deepEqual(Array.from(c.executableHashes.value), [])
  assert.equal(c.canConfirmCleanup.value, false)
  assert.equal(
    c.formatBlockReason('refuse_delete_files_for_tracked_record, high_progress'),
    'downloads.orphans.reasons.refuse_delete_files_for_tracked_record · downloads.orphans.reasons.high_progress'
  )

  // 预览在途时关闭弹窗，晚到响应不得回写状态
  c.closeCleanupModal()
  const thirdPreview = c.openCleanupPreview()
  assert.equal(pending.length, 3)
  assert.equal(c.previewLoading.value, true)
  c.closeCleanupModal()
  assert.equal(c.showCleanupModal.value, false)
  assert.equal(c.previewLoading.value, false)

  pending[2].resolve({
    data: {
      dry_run: true,
      delete_files: false,
      connection_status: 'connected',
      scanned_at: '2026-12-27T04:08:00Z',
      total_torrents: 1,
      orphan_count: 1,
      deleted: [],
      skipped: [],
      failed: [],
      candidates: [{ hash: HASH_A, name: 'Late', status: 'stoppedDL', size: 1, progress: 0, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false }],
      message: 'late',
    },
  })
  await thirdPreview
  assert.equal(c.previewResult.value, null)
  assert.equal(c.previewLoading.value, false)
})

test('超过 50 项批量上限时严格截断勾选与实际提交哈希', async () => {
  const orphans = Array.from({ length: 55 }, (_, i) => ({
    hash: i.toString(16).padStart(40, '0'),
    name: `Orphan ${i + 1}`,
    status: 'stoppedDL',
    size: 1024,
    progress: 0.1,
    speed_down: 0,
    speed_up: 0,
    managed: true,
    in_episodes: false,
    in_download_records: false,
    shared_episode_count: 0,
    local_file_missing: false,
    reasons: ['untracked'],
    protected: false,
  }))
  const postCalls = []
  const { component: c } = view('components/QBHealthPanel', {
    get: async path => {
      if (path === '/downloads/qb/health') {
        return { data: { downloader: 'qBittorrent', connected: true, connection_status: 'connected', stats: { total: 55, active: 0, downloading: 0, seeding: 0, paused: 55, stalled: 0, stalled_upload: 0, error: 0, missing_files: 0, checking: 0, by_state: {} }, disk: { source: 'none', free_bytes: 0, free_gb: 0, threshold_gb: 10, warning: false, level: 'unknown' }, warnings: [] } }
      }
      return {
        data: {
          downloader: 'qBittorrent',
          connection_status: 'connected',
          scanned_at: '2026-12-27T04:09:00Z',
          dry_run: true,
          total_torrents: 55,
          orphan_count: 55,
          protected_count: 0,
          removable_count: 55,
          total_bytes: 55 * 1024,
          orphans,
        },
      }
    },
    post: async (_path, body) => {
      postCalls.push(JSON.parse(JSON.stringify(body)))
      if (body.dry_run) {
        return {
          data: {
            dry_run: true,
            delete_files: false,
            connection_status: 'connected',
            scanned_at: '2026-12-27T04:09:05Z',
            total_torrents: 55,
            orphan_count: 55,
            deleted: [],
            skipped: [],
            failed: [],
            candidates: orphans,
            message: 'dry-run 预览完成',
          },
        }
      }
      return {
        data: {
          dry_run: false,
          delete_files: false,
          connection_status: 'connected',
          scanned_at: '2026-12-27T04:09:10Z',
          total_torrents: 5,
          orphan_count: 5,
          deleted: orphans.slice(0, 50).map(item => ({ hash: item.hash, name: item.name })),
          skipped: [],
          failed: [],
          message: '孤儿清理完成',
        },
      }
    },
  })

  await c.scanOrphans()
  assert.equal(c.selectedOrphanHashes.value.length, 50)
  // 第 51 个不允许继续勾选
  c.toggleOrphanSelection(orphans[50].hash)
  assert.equal(c.selectedOrphanHashes.value.length, 50)
  assert.equal(c.selectedOrphanHashes.value.includes(orphans[50].hash), false)

  await c.openCleanupPreview()
  assert.equal(postCalls[0].hashes.length, 50)
  assert.equal(c.executableBatchCandidates.value.length, 50)
  assert.equal(c.executableBatchOverflow.value, 5)
  assert.equal(c.executableHashes.value.length, 50)

  await c.confirmCleanup()
  assert.equal(postCalls[1].dry_run, false)
  assert.equal(postCalls[1].hashes.length, 50)
})

test('实删接口报错保留弹窗并展示原因，部分失败结果触发 error 通知', async () => {
  let execAttempt = 0
  const { component: c, notices } = view('components/QBHealthPanel', {
    get: async path => {
      if (path === '/downloads/qb/health') {
        return { data: { downloader: 'qBittorrent', connected: true, connection_status: 'connected', stats: { total: 1, active: 0, downloading: 0, seeding: 0, paused: 1, stalled: 0, stalled_upload: 0, error: 0, missing_files: 0, checking: 0, by_state: {} }, disk: { source: 'none', free_bytes: 0, free_gb: 0, threshold_gb: 10, warning: false, level: 'unknown' }, warnings: [] } }
      }
      return { data: { downloader: 'qBittorrent', connection_status: 'connected', scanned_at: '2026-12-27T04:10:00Z', dry_run: true, total_torrents: 1, orphan_count: 1, protected_count: 0, removable_count: 1, total_bytes: 1024, orphans: [] } }
    },
    post: async (_path, body) => {
      if (body.dry_run) {
        return {
          data: {
            dry_run: true,
            delete_files: false,
            connection_status: 'connected',
            scanned_at: '2026-12-27T04:10:00Z',
            total_torrents: 1,
            orphan_count: 1,
            deleted: [],
            skipped: [],
            failed: [],
            candidates: [
              { hash: HASH_A, name: 'Flaky Orphan', status: 'stoppedDL', size: 1024, progress: 0, speed_down: 0, speed_up: 0, managed: true, in_episodes: false, in_download_records: false, shared_episode_count: 0, local_file_missing: false, reasons: ['untracked'], protected: false },
            ],
            message: 'dry-run 预览完成',
          },
        }
      }
      execAttempt++
      if (execAttempt === 1) {
        throw { response: { data: { error: '下载器连接超时' } } }
      }
      return {
        data: {
          dry_run: false,
          delete_files: false,
          connection_status: 'connected',
          scanned_at: '2026-12-27T04:10:05Z',
          total_torrents: 1,
          orphan_count: 1,
          deleted: [],
          skipped: [],
          failed: [{ hash: HASH_A, name: 'Flaky Orphan', error: 'permission denied' }],
          message: '孤儿清理完成：删除 0 个，跳过 0 个，失败 1 个',
        },
      }
    },
  })

  await c.openCleanupPreview()
  await c.confirmCleanup()
  assert.equal(c.showCleanupModal.value, true)
  assert.equal(c.cleanupExecuting.value, false)
  assert.equal(c.cleanupError.value, '下载器连接超时')
  assert.equal(notices.length, 0)

  await c.confirmCleanup()
  assert.equal(c.showCleanupModal.value, false)
  assert.equal(c.cleanupExecuting.value, false)
  assert.equal(c.lastCleanupResult.value.failed.length, 1)
  assert.equal(notices.length, 1)
  assert.equal(notices[0].type, 'error')
})
