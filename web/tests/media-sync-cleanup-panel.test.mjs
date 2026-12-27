import test from 'node:test'
import assert from 'node:assert/strict'
import { view } from './view.mjs'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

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

test('zh.ts 与 en.ts 的 settings.syncCleanup 键集合完全对齐', () => {
  const zhKeys = leafKeys(zh.settings.syncCleanup)
  const enKeys = leafKeys(en.settings.syncCleanup)
  assert.ok(zhKeys.length > 40, 'syncCleanup 应包含完整中英文词条')
  assert.deepEqual(zhKeys, enKeys)
})

test('MediaSyncCleanupPanel 支持加载状态、BGM Token 立即校验、适配器热切换与清旧种 Dry-Run/执行', async () => {
  const calls = []
  const req = {
    get: async (url) => {
      calls.push(['GET', url])
      if (url === '/bgm/token/status') {
        return { data: { status: 'unconfigured', configured: false, message: '未配置' } }
      }
      if (url === '/mediasync/config') {
        return {
          data: {
            adapter: 'disabled',
            url: '',
            token_configured: false,
            username: '',
            password_configured: false,
            user_id: '',
            sqlite_path: '',
            watched_threshold: 85,
            sync_enabled: false,
            sync_direction: 'bidirectional',
            sync_interval: '30m',
            bgm_token_check_interval: '6h',
            history_count: 0,
          },
        }
      }
      if (url === '/seedcleanup/config') {
        return {
          data: {
            enabled: false,
            dry_run: true,
            mode: 'watched_and_seeded',
            min_seed_days: 7,
            imported_age_days: 14,
            min_ratio: 1.0,
            delete_files: true,
            download_roots: ['/downloads'],
            media_roots: [],
            interval: '6h',
            max_batch: 20,
          },
        }
      }
      throw new Error(`unexpected GET ${url}`)
    },
    put: async (url, body) => {
      calls.push(['PUT', url, body])
      if (url === '/mediasync/config') {
        return { data: { ...body, token_configured: true, password_configured: false, history_count: 0 } }
      }
      if (url === '/seedcleanup/config') {
        return { data: body }
      }
      throw new Error(`unexpected PUT ${url}`)
    },
    post: async (url, body) => {
      calls.push(['POST', url, body])
      if (url === '/bgm/token/check') {
        return { data: { status: 'expired', configured: true, http_status: 401, message: '401 已失效' } }
      }
      if (url === '/mediasync/test') {
        return { data: { adapter: 'fnmedia', ok: true, mode: 'api', server_name: 'FN-Test', latency_ms: 12, message: '连接成功' } }
      }
      if (url === '/mediasync/run') {
        return {
          data: {
            adapter: 'fnmedia',
            direction: 'bidirectional',
            bgm_token_status: 'valid',
            pushed_to_bgm: 2,
            pulled_from_bgm: 1,
            aligned_to_media: 1,
            skipped_duplicate: 0,
            failed_count: 0,
            message: '同步完成',
          },
        }
      }
      if (url === '/seedcleanup/preview') {
        return {
          data: {
            dry_run: true,
            mode: 'either',
            delete_files: true,
            total_torrents: 2,
            eligible_count: 1,
            deleted_count: 0,
            skipped_count: 0,
            rejected_path_count: 1,
            failed_count: 0,
            reclaimed_bytes: 1024,
            skip_reasons: { path_guard_media_library: 1 },
            items: [
              { hash: 'a'.repeat(40), name: 'Safe Seed', action: 'would_delete', seeding_days: 10, ratio: 1.5, size: 1024, imported_days: 15, all_watched: true, episodes_count: 1 },
              { hash: 'b'.repeat(40), name: 'Blocked TV Seed', action: 'rejected', skip_reason: 'path_guard_media_library', seeding_days: 10, ratio: 1.5, size: 2048, imported_days: 15, all_watched: true, episodes_count: 1 },
            ],
            message: '预演完成',
          },
        }
      }
      if (url === '/seedcleanup/run') {
        return {
          data: {
            dry_run: false,
            mode: 'either',
            delete_files: true,
            total_torrents: 2,
            eligible_count: 1,
            deleted_count: 1,
            skipped_count: 0,
            rejected_path_count: 1,
            failed_count: 0,
            reclaimed_bytes: 1024,
            skip_reasons: { path_guard_media_library: 1 },
            items: [],
            message: '清理完成',
          },
        }
      }
      throw new Error(`unexpected POST ${url}`)
    },
  }

  const { component: c, mounted, notices } = view('components/MediaSyncCleanupPanel', req)
  for (const fn of mounted) await fn()

  assert.equal(c.bgmStatus.value.status, 'unconfigured')
  assert.equal(c.syncForm.adapter, 'disabled')
  assert.equal(c.cleanupForm.dry_run, true)

  // 1. 立即校验 BGM Token -> 捕获 401 expired
  await c.checkBgmToken()
  assert.equal(c.bgmStatus.value.status, 'expired')
  assert.equal(notices.at(-1).type, 'error')

  // 2. 热切换为 fnmedia，保存并测试连通与手动同步
  c.syncForm.adapter = 'fnmedia'
  c.syncForm.url = 'http://localhost:5666'
  c.syncForm.token = 'my-fn-token'
  c.syncForm.sync_enabled = true
  await c.saveSyncConfig()
  assert.equal(c.syncForm.token_configured, true)
  assert.equal(c.syncForm.token, '')

  await c.testMediaConnection()
  assert.equal(c.connectionTestResult.value.ok, true)
  assert.equal(c.connectionTestResult.value.server_name, 'FN-Test')

  await c.runMediaSync()
  assert.equal(c.lastSyncReport.value.pushed_to_bgm, 2)
  assert.equal(c.bgmStatus.value.status, 'valid')

  // 3. 清旧种配置 + Dry-Run 预演 + 显式执行
  c.cleanupForm.enabled = true
  c.cleanupForm.mode = 'either'
  c.cleanupForm.download_roots_text = '/downloads, /mnt/dl'
  await c.saveCleanupConfig()
  const putCleanupCall = calls.find(([m, u]) => m === 'PUT' && u === '/seedcleanup/config')
  assert.deepEqual(Array.from(putCleanupCall[2].download_roots), ['/downloads', '/mnt/dl'])

  await c.previewSeedCleanup()
  assert.equal(c.lastCleanupReport.value.dry_run, true)
  assert.equal(c.lastCleanupReport.value.rejected_path_count, 1)
  assert.equal(c.showCandidateList.value, true)

  c.showExecuteConfirm.value = true
  await c.executeSeedCleanup()
  const runCall = calls.find(([m, u]) => m === 'POST' && u === '/seedcleanup/run')
  assert.equal(runCall[2].dry_run, false)
  assert.equal(c.lastCleanupReport.value.deleted_count, 1)
  assert.equal(c.showExecuteConfirm.value, false)
})
