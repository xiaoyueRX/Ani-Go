import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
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

test('AutoWashPanel 支持热切换策略、字幕组顺位调整、防过期响应与实时打分试算', async () => {
  const pendingGets = []
  const puts = []
  const posts = []

  const { component: c, notices } = view('components/AutoWashPanel', {
    get: (url, cfg) => new Promise(resolve => pendingGets.push({ url, cfg, resolve })),
    put: async (url, payload) => {
      puts.push({ url, payload })
      return { data: { config: payload } }
    },
    post: async (url, payload) => {
      posts.push({ url, payload })
      if (url === '/wash/score') {
        return {
          data: {
            breakdown: {
              title: payload.title,
              total_score: 1050,
              subgroup: { dimension: 'subgroup', rule_name: 'LoliHouse', score: 300 },
              source: { dimension: 'source', rule_name: 'BDRip', score: 300 },
              resolution: { dimension: 'resolution', rule_name: '1080p', score: 180 },
              codec: { dimension: 'codec', rule_name: 'HEVC-10bit', score: 120 },
              subtitle: { dimension: 'subtitle', rule_name: '简繁内封', score: 150 },
              version: 1,
              version_bonus: 0,
              matches: [],
            },
            comparison: {
              should_upgrade: true,
              dry_run: false,
              score_delta: 590,
              min_score_delta: payload.config.min_score_delta,
              reason: '满足洗版条件（+590 >= 50）',
            },
          },
        }
      }
      return { data: {} }
    },
  })

  // 并发拉取配置：后发先至时，过期响应不能覆盖新配置
  const older = c.fetchConfig()
  const newer = c.fetchConfig()
  pendingGets[1].resolve({
    data: {
      config: {
        enabled: true,
        dry_run: true,
        min_score_delta: 60,
        cleanup_policy: 'delayed',
        cleanup_delay_hours: 36,
        min_file_size_bytes: 1024,
        version_step_score: 0,
        subgroup_weights: [
          { name: 'LoliHouse', aliases: ['SweetSub'], score: 300 },
          { name: '喵萌奶茶屋', aliases: ['Nekomoe'], score: 250 },
          { name: 'ANi', aliases: ['巴哈'], score: 150 },
        ],
        source_weights: [{ name: 'BDRip', score: 300 }],
        resolution_weights: [{ name: '1080p', score: 180 }],
        codec_weights: [{ name: 'HEVC-10bit', score: 120 }],
        subtitle_weights: [{ name: '简繁内封', score: 150 }],
      },
    },
  })
  await newer
  pendingGets[0].resolve({
    data: { config: { enabled: false, min_score_delta: 999, cleanup_policy: 'immediate', cleanup_delay_hours: 0 } },
  })
  await older

  assert.equal(c.config.value.enabled, true)
  assert.equal(c.config.value.dry_run, true)
  assert.equal(c.config.value.cleanup_delay_hours, 36)

  // 上移第 2 顺位字幕组：顺位和权重分值同步交换
  c.moveSubgroup(1, -1)
  assert.equal(c.config.value.subgroup_weights[0].name, '喵萌奶茶屋')
  assert.equal(c.config.value.subgroup_weights[0].score, 300)
  assert.equal(c.config.value.subgroup_weights[1].name, 'LoliHouse')
  assert.equal(c.config.value.subgroup_weights[1].score, 250)

  // 热切换为立即清理并关闭 dry_run，保存配置
  c.config.value.dry_run = false
  c.config.value.cleanup_policy = 'immediate'
  await c.saveConfig()
  assert.equal(puts.length, 1)
  assert.equal(puts[0].url, '/wash/config')
  assert.equal(puts[0].payload.cleanup_policy, 'immediate')
  assert.equal(puts[0].payload.dry_run, false)
  assert.equal(notices.at(-1).type, 'success')

  // 使用当前草稿配置执行标题打分试算
  await c.runScoreTest()
  assert.equal(posts.length, 1)
  assert.equal(posts[0].url, '/wash/score')
  assert.equal(c.testResult.value.breakdown.total_score, 1050)
  assert.equal(c.testResult.value.comparison.should_upgrade, true)
})

test('AutoWashPanel 审计队列支持状态筛选、手动提前清理与取消清理', async () => {
  const calls = []
  let items = [
    {
      id: 11, subscription_id: 1, subscription_title: '葬送的芙莉莲', season: 1, episode_number: 1,
      old_title: '[ANi] Ep 01', new_title: '[LoliHouse] Ep 01', old_score: 460, new_score: 1050, score_delta: 590,
      status: 'pending_cleanup', cleanup_policy: 'delayed', cleanup_delay_hours: 24, cleanup_cancelled: false,
      cleanup_after: '2026-12-28T10:00:00Z', created_at: '2026-12-27T10:00:00Z', updated_at: '2026-12-27T10:00:00Z',
    },
    {
      id: 12, subscription_id: 1, subscription_title: '葬送的芙莉莲', season: 1, episode_number: 2,
      old_title: '[ANi] Ep 02', new_title: '[LoliHouse] Ep 02', old_score: 460, new_score: 1050, score_delta: 590,
      status: 'pending_cleanup', cleanup_policy: 'delayed', cleanup_delay_hours: 24, cleanup_cancelled: false,
      cleanup_after: '2026-12-28T10:00:00Z', created_at: '2026-12-27T10:00:00Z', updated_at: '2026-12-27T10:00:00Z',
    },
  ]

  const { component: c } = view('components/AutoWashPanel', {
    get: async (url, cfg) => {
      calls.push({ method: 'GET', url, params: cfg?.params })
      const status = cfg?.params?.status || ''
      const filtered = status ? items.filter(i => i.status === status) : items
      return {
        data: {
          items: filtered,
          total: filtered.length,
          pending_cleanup_count: items.filter(i => i.status === 'pending_cleanup').length,
          stats: {
            pending_cleanup: items.filter(i => i.status === 'pending_cleanup').length,
            cleaned: items.filter(i => i.status === 'cleaned').length,
            upgraded: items.filter(i => i.status === 'upgraded').length,
            dry_run: 0,
            failed: 0,
          },
        },
      }
    },
    post: async (url) => {
      calls.push({ method: 'POST', url })
      if (url === '/wash/audits/11/cleanup') {
        items = items.map(i => (i.id === 11 ? { ...i, status: 'cleaned', cleanup_after: null } : i))
        return { data: items.find(i => i.id === 11) }
      }
      if (url === '/wash/audits/12/cancel') {
        items = items.map(i => (i.id === 12 ? { ...i, status: 'upgraded', cleanup_cancelled: true, cleanup_after: null } : i))
        return { data: items.find(i => i.id === 12) }
      }
      return { data: {} }
    },
  })

  await c.fetchAudits('pending_cleanup')
  assert.equal(c.audits.value.length, 2)
  assert.equal(c.pendingCleanupCount.value, 2)

  await c.executeImmediateCleanup(11)
  assert.equal(c.pendingCleanupCount.value, 1)
  assert.equal(c.auditStats.value.cleaned, 1)

  await c.cancelPendingCleanup(12)
  assert.equal(c.pendingCleanupCount.value, 0)
  assert.equal(c.auditStats.value.upgraded, 1)
  assert.ok(calls.some(x => x.method === 'POST' && x.url === '/wash/audits/11/cleanup'))
  assert.ok(calls.some(x => x.method === 'POST' && x.url === '/wash/audits/12/cancel'))
})

test('SubscriptionEditForm 单订阅洗版覆盖仅在变更时提交并支持清空恢复继承', () => {
  const { component: c, emitted } = view('components/SubscriptionEditForm', {}, {
    props: { sub: { title_cn: '测试番', wash_policy_json: '' } },
  })
  c.washEnabledMode.value = 'enabled'
  c.washCleanupPolicy.value = 'delayed'
  c.washCleanupDelayHours.value = '48'
  c.washSubgroupOrder.value = 'LoliHouse, 喵萌奶茶屋, ANi'
  c.handleSubmit()

  assert.equal(emitted.length, 1)
  assert.equal(emitted[0][0], 'save')
  const parsed = JSON.parse(emitted[0][1].wash_policy_json)
  assert.equal(parsed.enabled, true)
  assert.equal(parsed.cleanup_policy, 'delayed')
  assert.equal(parsed.cleanup_delay_hours, 48)
  assert.deepEqual(parsed.subgroup_weights.map(x => x.name), ['LoliHouse', '喵萌奶茶屋', 'ANi'])
  assert.ok(parsed.subgroup_weights[0].score > parsed.subgroup_weights[1].score)
})

test('SettingsPage 挂载自动洗版页签且 zh/en 国际化键完整对称', () => {
  const settingsSrc = readFileSync(new URL('../src/views/SettingsPage.vue', import.meta.url), 'utf8')
  assert.ok(settingsSrc.includes("import AutoWashPanel from '../components/AutoWashPanel.vue'"))
  assert.ok(settingsSrc.includes("<AutoWashPanel v-if=\"activeTab === 'wash'\" />"))

  const { component: settings } = view('views/SettingsPage', {})
  assert.ok(settings.allFlatTabs.value.some(tab => tab.key === 'wash'))

  assert.deepEqual(leafKeys(zh.settings.washTab), leafKeys(en.settings.washTab))
  assert.deepEqual(leafKeys(zh.settings.tabs), leafKeys(en.settings.tabs))
  assert.deepEqual(leafKeys(zh.edit.label), leafKeys(en.edit.label))
})
