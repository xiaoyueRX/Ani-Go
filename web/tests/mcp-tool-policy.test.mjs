import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const norm = (v) => JSON.parse(JSON.stringify(v))

function loadMcpPolicyModule(mockRequest = {}) {
  const src = readFileSync(new URL('../src/utils/mcpToolPolicy.ts', import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(src, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      esModuleInterop: true,
    },
  })
  const exports = {}
  const customRequire = (name) => {
    if (name === './request') return { __esModule: true, default: mockRequest }
    throw new Error(`Unexpected import: ${name}`)
  }
  runInNewContext(outputText, { exports, require: customRequire })
  return exports
}

function makeFixture() {
  const tools = [
    {
      name: 'search_anime',
      category: 'subscription',
      category_label: '追番订阅',
      description: '搜索番剧',
      default_direct: true,
      keywords: ['搜索', '搜番'],
      estimated_tokens: 120,
      enabled: true,
      direct: true,
      mode: 'direct',
    },
    {
      name: 'remove_subscription',
      category: 'subscription',
      category_label: '追番订阅',
      description: '删除订阅',
      default_direct: false,
      keywords: ['删番', '取消订阅'],
      estimated_tokens: 100,
      enabled: true,
      direct: false,
      mode: 'search_only',
    },
    {
      name: 'get_system_logs',
      category: 'ops',
      category_label: '系统运维与备份',
      description: '查看运行日志',
      default_direct: false,
      keywords: ['日志', '报错', '故障'],
      estimated_tokens: 180,
      enabled: true,
      direct: false,
      mode: 'search_only',
    },
    {
      name: 'restore_backup',
      category: 'ops',
      category_label: '系统运维与备份',
      description: '还原数据库备份',
      default_direct: false,
      keywords: ['还原', '回滚'],
      estimated_tokens: 200,
      enabled: true,
      direct: false,
      mode: 'search_only',
    },
    {
      name: 'full_health_check',
      category: 'governance',
      category_label: '系统治理与审计',
      description: '全量健康巡检',
      default_direct: true,
      keywords: ['健康巡检', '体检'],
      estimated_tokens: 150,
      enabled: true,
      direct: true,
      mode: 'direct',
    },
  ]

  const categories = [
    { key: 'subscription', label: '追番订阅', total_count: 2, enabled_count: 2, disabled_count: 0, direct_count: 1, search_only_count: 1 },
    { key: 'ops', label: '系统运维与备份', total_count: 2, enabled_count: 2, disabled_count: 0, direct_count: 0, search_only_count: 2 },
    { key: 'governance', label: '系统治理与审计', total_count: 1, enabled_count: 1, disabled_count: 0, direct_count: 1, search_only_count: 0 },
  ]

  const snapshot = {
    policy: { profile: 'compact', disabled_tools: [], direct_tools: [], search_only_tools: [] },
    summary: {
      total_tools: 5,
      enabled_count: 5,
      disabled_count: 0,
      direct_count: 2,
      search_only_count: 3,
      meta_tools_exposed: true,
      meta_tools_count: 2,
      meta_estimated_tokens: 520,
      direct_estimated_tokens: 790,
      full_estimated_tokens: 750,
      saved_tokens: 0,
      saved_pct: 0,
    },
    categories,
    tools,
  }

  return { tools, categories, snapshot }
}

test('sanitizeToolNameList filters meta tools, blanks, unknown tools and deduplicates', () => {
  const mod = loadMcpPolicyModule()
  const known = new Set(['search_anime', 'get_system_logs', 'restore_backup'])
  const out = mod.sanitizeToolNameList(
    [' restore_backup ', 'search_tools', 'call_tool', '', 'unknown_tool', 'search_anime', 'restore_backup'],
    known,
  )
  assert.deepEqual(norm(out), ['restore_backup', 'search_anime'])
})

test('computeDraftSnapshot matches backend token formula and meta fallback', () => {
  const mod = loadMcpPolicyModule()
  const { tools, categories, snapshot } = makeFixture()
  // 给一个较大的 full token 场景验证 saved_tokens 和 saved_pct
  const bigTools = [
    ...tools,
    {
      name: 'cloud115_strm_export',
      category: 'plugin_cloud115',
      category_label: '插件与 115 网盘',
      description: '导出 strm 文件',
      default_direct: false,
      keywords: ['115', '网盘', 'strm'],
      estimated_tokens: 1250,
      enabled: true,
      direct: false,
      mode: 'search_only',
    },
  ]
  const draft = mod.buildDraftFromSnapshot({ ...snapshot, tools: bigTools })
  // full = 120+100+180+200+150+1250 = 2000
  // direct = 120+150 = 270; searchOnly = 4 > 0 -> +520 = 790
  // saved = 2000 - 790 = 1210; pct = 60.5
  const state = mod.computeDraftSnapshot(draft, bigTools, categories, 0)
  assert.equal(state.summary.full_estimated_tokens, 2000)
  assert.equal(state.summary.direct_count, 2)
  assert.equal(state.summary.search_only_count, 4)
  assert.equal(state.summary.meta_tools_exposed, true)
  assert.equal(state.summary.meta_tools_count, 2)
  assert.equal(state.summary.meta_estimated_tokens, 520)
  assert.equal(state.summary.direct_estimated_tokens, 790)
  assert.equal(state.summary.saved_tokens, 1210)
  assert.equal(state.summary.saved_pct, 60.5)

  // 切到 full 后不暴露元工具且不计元工具 token
  const fullDraft = mod.switchDraftProfile(draft, bigTools, 'full')
  const fullState = mod.computeDraftSnapshot(fullDraft, bigTools, categories, 520)
  assert.equal(fullState.summary.meta_tools_exposed, false)
  assert.equal(fullState.summary.meta_tools_count, 0)
  assert.equal(fullState.summary.direct_estimated_tokens, 2000)
  assert.equal(fullState.summary.saved_tokens, 0)
  assert.equal(fullState.summary.saved_pct, 0)
})

test('switchDraftProfile preserves disabledTools when switching between compact and full', () => {
  const mod = loadMcpPolicyModule()
  const { tools, snapshot } = makeFixture()
  let draft = mod.buildDraftFromSnapshot(snapshot)
  draft = mod.setToolEnabled(draft, tools, 'restore_backup', false)

  const toFull = mod.switchDraftProfile(draft, tools, 'full')
  assert.equal(toFull.profile, 'full')
  assert.deepEqual(norm(toFull.disabledTools), ['restore_backup'])

  const backCompact = mod.switchDraftProfile(toFull, tools, 'compact')
  assert.equal(backCompact.profile, 'compact')
  assert.deepEqual(norm(backCompact.disabledTools), ['restore_backup'])
})

test('setToolDirect auto-switches compact/full to custom and inherits direct baseline', () => {
  const mod = loadMcpPolicyModule()
  const { tools, snapshot } = makeFixture()
  const compactDraft = mod.buildDraftFromSnapshot(snapshot)
  assert.equal(compactDraft.profile, 'compact')

  // 在 compact 模式下手动直出 get_system_logs -> 应自动变为 custom 并继承 search_anime + full_health_check
  const customFromCompact = mod.setToolDirect(compactDraft, tools, 'get_system_logs', true)
  assert.equal(customFromCompact.profile, 'custom')
  assert.deepEqual(norm(customFromCompact.directTools), ['full_health_check', 'get_system_logs', 'search_anime'])

  // 在 full 模式下手动折叠 restore_backup -> 应自动变为 custom，除 restore_backup 外其余全直出
  const fullDraft = mod.switchDraftProfile(compactDraft, tools, 'full')
  const customFromFull = mod.setToolDirect(fullDraft, tools, 'restore_backup', false)
  assert.equal(customFromFull.profile, 'custom')
  assert.deepEqual(norm(customFromFull.directTools), [
    'full_health_check',
    'get_system_logs',
    'remove_subscription',
    'search_anime',
  ])
})

test('setToolEnabled keeps enabled and direct orthogonal', () => {
  const mod = loadMcpPolicyModule()
  const { tools, categories, snapshot } = makeFixture()
  let draft = mod.buildDraftFromSnapshot(snapshot)
  draft = mod.setToolDirect(draft, tools, 'get_system_logs', true)
  draft = mod.setToolEnabled(draft, tools, 'search_anime', false)

  // 已禁用工具不能被切换 direct/search_only
  const attempted = mod.setToolDirect(draft, tools, 'search_anime', false)
  assert.deepEqual(norm(attempted.disabledTools), ['search_anime'])

  const state = mod.computeDraftSnapshot(draft, tools, categories, 520)
  const searchAnime = state.tools.find((t) => t.name === 'search_anime')
  assert.equal(searchAnime.enabled, false)
  assert.equal(searchAnime.direct, false)
  assert.equal(searchAnime.mode, 'disabled')

  // 重新启用后恢复此前直出偏好
  const reEnabled = mod.setToolEnabled(draft, tools, 'search_anime', true)
  const state2 = mod.computeDraftSnapshot(reEnabled, tools, categories, 520)
  assert.equal(state2.tools.find((t) => t.name === 'search_anime').mode, 'direct')
})

test('applyCategoryBatch handles all 5 batch actions and respects enabled filter', () => {
  const mod = loadMcpPolicyModule()
  const { tools, categories, snapshot } = makeFixture()
  let draft = mod.buildDraftFromSnapshot(snapshot)

  // 先禁用 ops 下的 restore_backup，再全直出 ops -> 仅 get_system_logs 变为 direct
  draft = mod.setToolEnabled(draft, tools, 'restore_backup', false)
  draft = mod.applyCategoryBatch(draft, tools, 'ops', 'direct_all')
  assert.equal(draft.profile, 'custom')
  let state = mod.computeDraftSnapshot(draft, tools, categories, 520)
  assert.equal(state.tools.find((t) => t.name === 'get_system_logs').mode, 'direct')
  assert.equal(state.tools.find((t) => t.name === 'restore_backup').mode, 'disabled')

  // 全折叠 subscription
  draft = mod.applyCategoryBatch(draft, tools, 'subscription', 'search_only_all')
  state = mod.computeDraftSnapshot(draft, tools, categories, 520)
  assert.equal(state.tools.find((t) => t.name === 'search_anime').mode, 'search_only')

  // 全禁用 subscription
  draft = mod.applyCategoryBatch(draft, tools, 'subscription', 'disable_all')
  state = mod.computeDraftSnapshot(draft, tools, categories, 520)
  assert.equal(state.categories.find((c) => c.key === 'subscription').disabled_count, 2)

  // 全启用 subscription
  draft = mod.applyCategoryBatch(draft, tools, 'subscription', 'enable_all')
  state = mod.computeDraftSnapshot(draft, tools, categories, 520)
  assert.equal(state.categories.find((c) => c.key === 'subscription').enabled_count, 2)

  // 恢复默认 ops -> 两个都启用且都回到 default_direct=false (search_only)
  draft = mod.applyCategoryBatch(draft, tools, 'ops', 'reset_default')
  state = mod.computeDraftSnapshot(draft, tools, categories, 520)
  assert.equal(state.tools.find((t) => t.name === 'restore_backup').mode, 'search_only')
  assert.equal(state.tools.find((t) => t.name === 'get_system_logs').mode, 'search_only')
})

test('buildPolicyPayload omits stale custom lists for compact/full and emits disjoint sets for custom', () => {
  const mod = loadMcpPolicyModule()
  const { tools, snapshot } = makeFixture()
  let draft = mod.buildDraftFromSnapshot(snapshot)
  draft = mod.setToolEnabled(draft, tools, 'restore_backup', false)

  const compactPayload = mod.buildPolicyPayload(draft, tools)
  assert.deepEqual(norm(compactPayload), { profile: 'compact', disabled_tools: ['restore_backup'] })
  assert.equal('direct_tools' in compactPayload, false)
  assert.equal('search_only_tools' in compactPayload, false)

  const fullPayload = mod.buildPolicyPayload(mod.switchDraftProfile(draft, tools, 'full'), tools)
  assert.deepEqual(norm(fullPayload), { profile: 'full', disabled_tools: ['restore_backup'] })

  const customDraft = mod.setToolDirect(draft, tools, 'get_system_logs', true)
  const customPayload = mod.buildPolicyPayload(customDraft, tools)
  assert.deepEqual(norm(customPayload), {
    profile: 'custom',
    disabled_tools: ['restore_backup'],
    direct_tools: ['full_health_check', 'get_system_logs', 'search_anime'],
    search_only_tools: ['remove_subscription'],
  })
  assert.equal(mod.isDraftDirty(draft, snapshot), true)
  assert.equal(mod.isDraftDirty(mod.buildDraftFromSnapshot(snapshot), snapshot), false)
})

test('filterPolicyTools matches name, description, synonym keywords, category and mode', () => {
  const mod = loadMcpPolicyModule()
  const { tools, categories, snapshot } = makeFixture()
  const draft = mod.setToolEnabled(mod.buildDraftFromSnapshot(snapshot), tools, 'restore_backup', false)
  const computed = mod.computeDraftSnapshot(draft, tools, categories, 520).tools

  // 同义词过滤
  assert.deepEqual(
    mod.filterPolicyTools(computed, { query: '报错', category: 'all', mode: 'all' }).map((t) => t.name),
    ['get_system_logs'],
  )
  // 分类 + 状态过滤
  assert.deepEqual(
    mod.filterPolicyTools(computed, { query: '', category: 'ops', mode: 'disabled' }).map((t) => t.name),
    ['restore_backup'],
  )
  // 名称过滤
  assert.deepEqual(
    mod.filterPolicyTools(computed, { query: 'health_check', category: 'all', mode: 'direct' }).map((t) => t.name),
    ['full_health_check'],
  )
})

test('API helpers invoke /mcp/tools/policy endpoints via shared request client', async () => {
  const calls = []
  const mockRequest = {
    get: async (url) => {
      calls.push(['GET', url])
      return { data: { policy: { profile: 'compact' } } }
    },
    put: async (url, body) => {
      calls.push(['PUT', url, body])
      return { data: { policy: body } }
    },
  }
  const mod = loadMcpPolicyModule(mockRequest)
  await mod.getMCPToolPolicy()
  await mod.updateMCPToolPolicy({ profile: 'full', disabled_tools: ['restore_backup'] })
  assert.deepEqual(calls, [
    ['GET', '/mcp/tools/policy'],
    ['PUT', '/mcp/tools/policy', { profile: 'full', disabled_tools: ['restore_backup'] }],
  ])
})

test('SettingsPage mounts SettingsMcpPolicyCard without breaking size/style guardrails', () => {
  const pageSrc = readFileSync(new URL('../src/views/SettingsPage.vue', import.meta.url), 'utf8')
  assert.ok(pageSrc.includes('SettingsMcpPolicyCard'), 'SettingsPage.vue should import and mount SettingsMcpPolicyCard')
  assert.ok(pageSrc.includes('<SettingsMcpPolicyCard v-if="activeTab === \'ai\'" />'))

  for (const rel of [
    '../src/components/settings/SettingsMcpPolicyCard.vue',
    '../src/components/settings/SettingsMcpPolicyCategory.vue',
  ]) {
    const src = readFileSync(new URL(rel, import.meta.url), 'utf8')
    assert.equal(/input-bordered|select-bordered/.test(src), false, `${rel} must not use legacy bordered classes`)
    assert.ok(src.includes('aria-label'), `${rel} should include aria-label`)
  }
})
