import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { view } from './view.mjs'

const baseConfig = {
  enabled: true,
  dry_run: false,
  remote_qb_url: 'https://remote-qb.example.com:8080',
  remote_qb_user: 'admin',
  remote_qb_pass: '********',
  remote_qb_pass_configured: true,
  remote_qb_category: 'ani-go-relay',
  min_speed_kbps: 50,
  stall_minutes: 25,
  max_concurrent: 2,
  transfer_mode: 'http_pull',
  transfer_base_url: 'https://files.example.com/downloads',
  transfer_user: 'relay-user',
  transfer_pass: '********',
  transfer_pass_configured: true,
  ssh_host: '',
  ssh_port: 22,
  ssh_key_path: '',
  remote_dir: '/downloads/relay',
  bandwidth_limit_kbps: 0,
  cleanup_remote_after_verify: true,
}

const sampleTasks = {
  active: [
    {
      id: 11,
      episode_id: 5,
      subscription_id: 1,
      torrent_name: '[Sub] Example Anime - 01',
      local_hash: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      remote_hash: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      local_save_path: '/downloads',
      remote_save_path: '/downloads/relay',
      transfer_mode: 'http_pull',
      state: 'remote_downloading',
      dry_run: false,
      local_speed_bps: 1024,
      remote_speed_bps: 2048000,
      transfer_speed_bps: 0,
      remote_progress: 0.45,
      total_bytes: 104857600,
      transferred_bytes: 0,
      verified_files: 0,
      remote_cleaned: false,
      local_cleaned: false,
      last_error: '',
      retry_count: 0,
      timeline: [{ at: '2026-12-27T10:00:00Z', state: 'dispatched_remote', message: 'dispatched' }],
      created_at: '2026-12-27T10:00:00Z',
      updated_at: '2026-12-27T10:01:00Z',
    },
  ],
  history: [
    {
      id: 10,
      episode_id: 4,
      subscription_id: 1,
      torrent_name: '[Sub] Example Anime - 00',
      local_hash: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
      remote_hash: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
      local_save_path: '/downloads',
      remote_save_path: '/downloads/relay',
      transfer_mode: 'webdav',
      state: 'failed',
      dry_run: false,
      local_speed_bps: 0,
      remote_speed_bps: 0,
      transfer_speed_bps: 0,
      remote_progress: 1,
      total_bytes: 104857600,
      transferred_bytes: 1024,
      verified_files: 0,
      remote_cleaned: false,
      local_cleaned: false,
      last_error: 'size mismatch, remote copy preserved',
      retry_count: 0,
      timeline: [{ at: '2026-12-27T09:50:00Z', state: 'failed', message: 'verify failed' }],
      created_at: '2026-12-27T09:40:00Z',
      updated_at: '2026-12-27T09:50:00Z',
    },
  ],
  tasks: [],
  total: 2,
  active_count: 1,
  max_concurrent: 2,
  enabled: true,
  dry_run: false,
  transfer_mode: 'http_pull',
}
sampleTasks.tasks = [...sampleTasks.active, ...sampleTasks.history]

test('加载脱敏配置时清空密码输入框，保存留空时不覆盖原密码且支持热切换传输模式', async () => {
  const putPayloads = []
  const { component: c, mounted, notices } = view('components/RemoteRelayPanel', {
    get: async path => {
      if (path === '/relay/config') return { data: { ...baseConfig } }
      if (path === '/relay/tasks') return { data: { ...sampleTasks } }
      throw new Error(`unexpected GET ${path}`)
    },
    put: async (path, body) => {
      assert.equal(path, '/relay/config')
      putPayloads.push(body)
      return {
        data: {
          ...baseConfig,
          ...body,
          remote_qb_pass: '********',
          remote_qb_pass_configured: true,
          transfer_pass: '********',
          transfer_pass_configured: true,
        },
      }
    },
  })

  for (const fn of mounted) await fn()

  assert.equal(c.form.value.remote_qb_pass, '')
  assert.equal(c.form.value.remote_qb_pass_configured, true)
  assert.equal(c.form.value.transfer_pass, '')
  assert.equal(c.form.value.transfer_pass_configured, true)
  assert.equal(c.isSSHMode.value, false)

  // 热切换为 sftp_rsync 且不填密码
  c.form.value.transfer_mode = 'sftp_rsync'
  c.form.value.ssh_host = 'relay.example.com'
  c.form.value.ssh_port = 2222
  c.form.value.ssh_key_path = '/root/.ssh/id_ed25519'
  assert.equal(c.isSSHMode.value, true)

  await c.saveConfig()

  assert.equal(putPayloads.length, 1)
  assert.equal(putPayloads[0].transfer_mode, 'sftp_rsync')
  assert.equal(putPayloads[0].ssh_host, 'relay.example.com')
  assert.equal(putPayloads[0].ssh_port, 2222)
  assert.equal('remote_qb_pass' in putPayloads[0], false)
  assert.equal('transfer_pass' in putPayloads[0], false)
  assert.equal(notices[0].type, 'success')
})

test('连通性测试、Dry-Run 扫描、取消与重试任务正常交互', async () => {
  const postCalls = []
  const { component: c, mounted } = view('components/RemoteRelayPanel', {
    get: async path => {
      if (path === '/relay/config') return { data: { ...baseConfig } }
      if (path === '/relay/tasks') return { data: { ...sampleTasks } }
      throw new Error(`unexpected GET ${path}`)
    },
    post: async (path, body) => {
      postCalls.push({ path, body })
      if (path === '/relay/test') {
        return {
          data: {
            success: true,
            remote_qb: { ok: true, version: 'v5.0.4', latency_ms: 12 },
            transfer: { ok: true, mode: 'webdav', latency_ms: 8 },
            message: 'ok',
          },
        }
      }
      if (path === '/relay/scan') {
        return {
          data: {
            scanned_at: '2026-12-27T10:05:00Z',
            dry_run: Boolean(body?.dry_run),
            enabled: true,
            total_local: 3,
            active_count: 1,
            max_concurrent: 2,
            eligible: [{ hash: 'cccccccccccccccccccccccccccccccccccccccc', name: 'Slow Ep', status: 'stalledDL', speed_down_bps: 0, progress: 0.1, size: 4096, save_path: '/downloads', stalled_minutes: 30, reason: 'stalled' }],
            dispatched: [],
            skipped: [],
            message: 'Dry-Run 扫描完成',
          },
        }
      }
      if (path === '/relay/tasks/11/cancel') return { data: { ...sampleTasks.active[0], state: 'cancelled' } }
      if (path === '/relay/tasks/10/retry') return { data: { ...sampleTasks.history[0], state: 'detected_slow', retry_count: 1 } }
      throw new Error(`unexpected POST ${path}`)
    },
  })

  for (const fn of mounted) await fn()

  c.form.value.transfer_mode = 'webdav'
  await c.testConnection()
  assert.equal(c.testResult.value.success, true)
  assert.equal(c.testResult.value.transfer.mode, 'webdav')

  await c.triggerScan(true)
  assert.equal(c.scanReport.value.dry_run, true)
  assert.equal(c.scanReport.value.eligible.length, 1)

  await c.cancelTask(sampleTasks.active[0])
  await c.retryTask(sampleTasks.history[0])

  assert.deepEqual(
    postCalls.map(x => x.path),
    ['/relay/test', '/relay/scan', '/relay/tasks/11/cancel', '/relay/tasks/10/retry'],
  )
  assert.equal(postCalls[1].body.dry_run, true)
  assert.equal(postCalls[1].body.advance, false)

  c.toggleExpandTask(11)
  assert.equal(c.expandedTaskIds.value.has(11), true)
  c.toggleExpandTask(11)
  assert.equal(c.expandedTaskIds.value.has(11), false)
})

test('SettingsPage 挂载远程中转标签页且中英文 locale 词条完整且无私有硬编码', () => {
  const settingsSrc = readFileSync(new URL('../src/views/SettingsPage.vue', import.meta.url), 'utf8') + '\n' + readFileSync(new URL('../src/composables/useSettingsPageState.ts', import.meta.url), 'utf8')
  const settingsTabsSrc = readFileSync(new URL('../src/views/settingsTabs.ts', import.meta.url), 'utf8')
  const panelSrc = readFileSync(new URL('../src/components/RemoteRelayPanel.vue', import.meta.url), 'utf8')
  const zhSrc = readFileSync(new URL('../src/locales/zh.ts', import.meta.url), 'utf8')
  const enSrc = readFileSync(new URL('../src/locales/en.ts', import.meta.url), 'utf8')

  assert.match(settingsSrc, /RemoteRelayPanel/)
  assert.match(settingsSrc, /buildSettingsTabGroups/)
  assert.match(settingsTabsSrc, /key:\s*'relay'/)
  assert.match(zhSrc, /relay:\s*'远程中转下载'/)
  assert.match(enSrc, /relay:\s*'Remote Relay'/)

  const privateIPPattern = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/
  for (const [label, content] of [['panel', panelSrc], ['zh', zhSrc], ['en', enSrc]]) {
    assert.equal(privateIPPattern.test(content), false, `${label} must not embed private IP literals`)
  }
})
