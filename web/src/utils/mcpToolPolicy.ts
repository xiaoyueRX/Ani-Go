import request from './request'

export type ToolPolicyProfile = 'compact' | 'full' | 'custom'
export type ToolMode = 'direct' | 'search_only' | 'disabled'
export type ToolModeFilter = 'all' | ToolMode
export type CategoryBatchAction =
  | 'enable_all'
  | 'disable_all'
  | 'direct_all'
  | 'search_only_all'
  | 'reset_default'

export interface ToolPolicy {
  profile: ToolPolicyProfile
  disabled_tools?: string[]
  direct_tools?: string[]
  search_only_tools?: string[]
}

export interface ToolPolicyItem {
  name: string
  category: string
  category_label: string
  description: string
  default_direct: boolean
  keywords: string[]
  estimated_tokens: number
  enabled: boolean
  direct: boolean
  mode: ToolMode
}

export interface CategorySummary {
  key: string
  label: string
  total_count: number
  enabled_count: number
  disabled_count: number
  direct_count: number
  search_only_count: number
}

export interface PolicySummary {
  total_tools: number
  enabled_count: number
  disabled_count: number
  direct_count: number
  search_only_count: number
  meta_tools_exposed: boolean
  meta_tools_count: number
  meta_estimated_tokens: number
  direct_estimated_tokens: number
  full_estimated_tokens: number
  saved_tokens: number
  saved_pct: number
}

export interface PolicySnapshot {
  policy: ToolPolicy
  summary: PolicySummary
  categories: CategorySummary[]
  tools: ToolPolicyItem[]
}

export interface ToolPolicyDraft {
  profile: ToolPolicyProfile
  disabledTools: string[]
  directTools: string[]
}

export interface ComputedPolicyState {
  tools: ToolPolicyItem[]
  summary: PolicySummary
  categories: CategorySummary[]
}

export interface PolicyToolFilter {
  query: string
  category: string
  mode: ToolModeFilter
}

export const MCP_META_TOOLS = ['search_tools', 'call_tool'] as const
const MCP_META_TOOL_SET = new Set<string>(MCP_META_TOOLS)

// 后端首次返回 full 模式时 meta_estimated_tokens 为 0，本地切回 compact/custom 估算时使用默认兜底值
export const MCP_DEFAULT_META_TOKENS = 520

export const MCP_CATEGORY_ORDER = [
  'subscription',
  'schedule',
  'episode',
  'download',
  'wash',
  'relay',
  'mediasync',
  'plugin_cloud115',
  'notification',
  'ops',
  'governance',
] as const

export async function getMCPToolPolicy(): Promise<PolicySnapshot> {
  const { data } = await request.get<PolicySnapshot>('/mcp/tools/policy')
  return data
}

export async function updateMCPToolPolicy(policy: ToolPolicy): Promise<PolicySnapshot> {
  const { data } = await request.put<PolicySnapshot>('/mcp/tools/policy', policy)
  return data
}

export function isMetaToolName(name: string): boolean {
  return MCP_META_TOOL_SET.has(name.trim())
}

export function normalizeProfile(profile?: string): ToolPolicyProfile {
  const p = String(profile || '').trim().toLowerCase()
  if (p === 'full' || p === 'custom' || p === 'compact') {
    return p
  }
  return 'compact'
}

export function sanitizeToolNameList(names: Iterable<string>, knownNames?: Set<string>): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of names) {
    const name = String(raw || '').trim()
    if (!name || isMetaToolName(name) || seen.has(name)) continue
    if (knownNames && !knownNames.has(name)) continue
    seen.add(name)
    out.push(name)
  }
  out.sort()
  return out
}

export function buildDraftFromSnapshot(snapshot: PolicySnapshot): ToolPolicyDraft {
  const profile = normalizeProfile(snapshot.policy?.profile)
  const knownNames = new Set((snapshot.tools || []).map((t) => t.name))
  const disabledTools = sanitizeToolNameList(snapshot.policy?.disabled_tools || [], knownNames)
  const disabledSet = new Set(disabledTools)

  let directTools: string[]
  if (profile === 'custom') {
    const hasExplicitDirect = (snapshot.policy?.direct_tools || []).length > 0
    const explicitDirect = new Set(sanitizeToolNameList(snapshot.policy?.direct_tools || [], knownNames))
    const explicitSearchOnly = new Set(sanitizeToolNameList(snapshot.policy?.search_only_tools || [], knownNames))
    directTools = (snapshot.tools || [])
      .filter((t) => {
        if (disabledSet.has(t.name)) return t.default_direct
        if (explicitDirect.has(t.name)) return true
        if (explicitSearchOnly.has(t.name)) return false
        if (hasExplicitDirect) return false
        return t.default_direct
      })
      .map((t) => t.name)
  } else if (profile === 'full') {
    directTools = (snapshot.tools || []).map((t) => t.name)
  } else {
    directTools = (snapshot.tools || []).filter((t) => t.default_direct).map((t) => t.name)
  }

  return {
    profile,
    disabledTools,
    directTools: sanitizeToolNameList(directTools, knownNames),
  }
}

export function resolveEffectiveDirectSet(
  draft: ToolPolicyDraft,
  baseTools: ToolPolicyItem[],
): Set<string> {
  if (draft.profile === 'full') {
    return new Set(baseTools.map((t) => t.name))
  }
  if (draft.profile === 'compact') {
    return new Set(baseTools.filter((t) => t.default_direct).map((t) => t.name))
  }
  return new Set(sanitizeToolNameList(draft.directTools))
}

function getKnownNames(baseTools: ToolPolicyItem[]): Set<string> {
  return new Set(baseTools.map((t) => t.name))
}

export function switchDraftProfile(
  draft: ToolPolicyDraft,
  baseTools: ToolPolicyItem[],
  nextProfile: ToolPolicyProfile,
): ToolPolicyDraft {
  const known = getKnownNames(baseTools)
  const disabledTools = sanitizeToolNameList(draft.disabledTools, known)
  if (nextProfile === 'custom') {
    const currentDirect = resolveEffectiveDirectSet(draft, baseTools)
    return {
      profile: 'custom',
      disabledTools,
      directTools: sanitizeToolNameList(currentDirect, known),
    }
  }
  if (nextProfile === 'full') {
    return {
      profile: 'full',
      disabledTools,
      directTools: sanitizeToolNameList(baseTools.map((t) => t.name), known),
    }
  }
  return {
    profile: 'compact',
    disabledTools,
    directTools: sanitizeToolNameList(
      baseTools.filter((t) => t.default_direct).map((t) => t.name),
      known,
    ),
  }
}

export function setToolEnabled(
  draft: ToolPolicyDraft,
  baseTools: ToolPolicyItem[],
  toolName: string,
  enabled: boolean,
): ToolPolicyDraft {
  if (!toolName || isMetaToolName(toolName)) return draft
  const known = getKnownNames(baseTools)
  if (!known.has(toolName)) return draft

  const disabledSet = new Set(sanitizeToolNameList(draft.disabledTools, known))
  if (enabled) {
    disabledSet.delete(toolName)
  } else {
    disabledSet.add(toolName)
  }
  return {
    profile: draft.profile,
    disabledTools: sanitizeToolNameList(disabledSet, known),
    directTools: sanitizeToolNameList(draft.directTools, known),
  }
}

export function setToolDirect(
  draft: ToolPolicyDraft,
  baseTools: ToolPolicyItem[],
  toolName: string,
  direct: boolean,
): ToolPolicyDraft {
  if (!toolName || isMetaToolName(toolName)) return draft
  const known = getKnownNames(baseTools)
  if (!known.has(toolName)) return draft

  const disabledSet = new Set(sanitizeToolNameList(draft.disabledTools, known))
  if (disabledSet.has(toolName)) return draft

  // 从 compact / full 切换单个工具展示方式时，自动转为 custom 并继承当前模式基线
  const directSet = resolveEffectiveDirectSet(draft, baseTools)
  if (direct) {
    directSet.add(toolName)
  } else {
    directSet.delete(toolName)
  }

  return {
    profile: 'custom',
    disabledTools: sanitizeToolNameList(disabledSet, known),
    directTools: sanitizeToolNameList(directSet, known),
  }
}

export function applyCategoryBatch(
  draft: ToolPolicyDraft,
  baseTools: ToolPolicyItem[],
  categoryKey: string,
  action: CategoryBatchAction,
): ToolPolicyDraft {
  const known = getKnownNames(baseTools)
  const catTools = baseTools.filter((t) => t.category === categoryKey)
  if (catTools.length === 0) return draft

  const disabledSet = new Set(sanitizeToolNameList(draft.disabledTools, known))

  if (action === 'enable_all') {
    for (const t of catTools) disabledSet.delete(t.name)
    return {
      profile: draft.profile,
      disabledTools: sanitizeToolNameList(disabledSet, known),
      directTools: sanitizeToolNameList(draft.directTools, known),
    }
  }

  if (action === 'disable_all') {
    for (const t of catTools) disabledSet.add(t.name)
    return {
      profile: draft.profile,
      disabledTools: sanitizeToolNameList(disabledSet, known),
      directTools: sanitizeToolNameList(draft.directTools, known),
    }
  }

  if (action === 'direct_all' || action === 'search_only_all') {
    const directSet = resolveEffectiveDirectSet(draft, baseTools)
    let changed = false
    for (const t of catTools) {
      if (disabledSet.has(t.name)) continue
      changed = true
      if (action === 'direct_all') directSet.add(t.name)
      else directSet.delete(t.name)
    }
    if (!changed) return draft
    return {
      profile: 'custom',
      disabledTools: sanitizeToolNameList(disabledSet, known),
      directTools: sanitizeToolNameList(directSet, known),
    }
  }

  // reset_default：该分类全部恢复启用，展示方式重置为 default_direct
  for (const t of catTools) disabledSet.delete(t.name)
  if (draft.profile === 'compact') {
    return {
      profile: 'compact',
      disabledTools: sanitizeToolNameList(disabledSet, known),
      directTools: sanitizeToolNameList(
        baseTools.filter((t) => t.default_direct).map((t) => t.name),
        known,
      ),
    }
  }

  const directSet = resolveEffectiveDirectSet(draft, baseTools)
  for (const t of catTools) {
    if (t.default_direct) directSet.add(t.name)
    else directSet.delete(t.name)
  }
  return {
    profile: 'custom',
    disabledTools: sanitizeToolNameList(disabledSet, known),
    directTools: sanitizeToolNameList(directSet, known),
  }
}

export function computeDraftSnapshot(
  draft: ToolPolicyDraft,
  baseTools: ToolPolicyItem[],
  baseCategories: CategorySummary[],
  metaEstimatedTokens: number,
): ComputedPolicyState {
  const known = getKnownNames(baseTools)
  const disabledSet = new Set(sanitizeToolNameList(draft.disabledTools, known))
  const effectiveDirectSet = resolveEffectiveDirectSet(draft, baseTools)
  const catOrder = new Map<string, number>()
  MCP_CATEGORY_ORDER.forEach((key, idx) => catOrder.set(key, idx))

  const catMap = new Map<string, CategorySummary>()
  for (const cat of baseCategories) {
    catMap.set(cat.key, {
      key: cat.key,
      label: cat.label,
      total_count: 0,
      enabled_count: 0,
      disabled_count: 0,
      direct_count: 0,
      search_only_count: 0,
    })
  }

  let enabledCount = 0
  let disabledCount = 0
  let directCount = 0
  let searchOnlyCount = 0
  let directToolTokens = 0
  let fullEstimatedTokens = 0

  const tools: ToolPolicyItem[] = baseTools.map((tool) => {
    const enabled = !disabledSet.has(tool.name)
    const direct = enabled && effectiveDirectSet.has(tool.name)
    const mode: ToolMode = !enabled ? 'disabled' : direct ? 'direct' : 'search_only'

    fullEstimatedTokens += tool.estimated_tokens

    let cat = catMap.get(tool.category)
    if (!cat) {
      cat = {
        key: tool.category,
        label: tool.category_label,
        total_count: 0,
        enabled_count: 0,
        disabled_count: 0,
        direct_count: 0,
        search_only_count: 0,
      }
      catMap.set(tool.category, cat)
    }
    cat.total_count += 1

    if (enabled) {
      enabledCount += 1
      cat.enabled_count += 1
      if (direct) {
        directCount += 1
        directToolTokens += tool.estimated_tokens
        cat.direct_count += 1
      } else {
        searchOnlyCount += 1
        cat.search_only_count += 1
      }
    } else {
      disabledCount += 1
      cat.disabled_count += 1
    }

    return {
      ...tool,
      enabled,
      direct,
      mode,
    }
  })

  const metaExposed = searchOnlyCount > 0
  const metaTokens = metaExposed ? (metaEstimatedTokens > 0 ? metaEstimatedTokens : MCP_DEFAULT_META_TOKENS) : 0
  const directEstimatedTokens = directToolTokens + metaTokens
  const savedTokens = Math.max(0, fullEstimatedTokens - directEstimatedTokens)
  const savedPct = fullEstimatedTokens > 0
    ? Math.round((savedTokens / fullEstimatedTokens) * 1000) / 10
    : 0

  const categories = Array.from(catMap.values()).sort((a, b) => {
    const ia = catOrder.has(a.key) ? (catOrder.get(a.key) as number) : 999
    const ib = catOrder.has(b.key) ? (catOrder.get(b.key) as number) : 999
    if (ia !== ib) return ia - ib
    return a.key.localeCompare(b.key)
  })

  return {
    tools,
    categories,
    summary: {
      total_tools: tools.length,
      enabled_count: enabledCount,
      disabled_count: disabledCount,
      direct_count: directCount,
      search_only_count: searchOnlyCount,
      meta_tools_exposed: metaExposed,
      meta_tools_count: metaExposed ? MCP_META_TOOLS.length : 0,
      meta_estimated_tokens: metaTokens,
      direct_estimated_tokens: directEstimatedTokens,
      full_estimated_tokens: fullEstimatedTokens,
      saved_tokens: savedTokens,
      saved_pct: savedPct,
    },
  }
}

export function buildPolicyPayload(draft: ToolPolicyDraft, baseTools: ToolPolicyItem[]): ToolPolicy {
  const known = getKnownNames(baseTools)
  const disabledTools = sanitizeToolNameList(draft.disabledTools, known)

  if (draft.profile === 'compact' || draft.profile === 'full') {
    return {
      profile: draft.profile,
      disabled_tools: disabledTools,
    }
  }

  const disabledSet = new Set(disabledTools)
  const directSet = new Set(sanitizeToolNameList(draft.directTools, known))
  const directTools: string[] = []
  const searchOnlyTools: string[] = []

  for (const tool of baseTools) {
    if (disabledSet.has(tool.name)) continue
    if (directSet.has(tool.name)) directTools.push(tool.name)
    else searchOnlyTools.push(tool.name)
  }

  return {
    profile: 'custom',
    disabled_tools: disabledTools,
    direct_tools: sanitizeToolNameList(directTools, known),
    search_only_tools: sanitizeToolNameList(searchOnlyTools, known),
  }
}

function sameStringArray(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false
  }
  return true
}

export function isDraftDirty(
  draft: ToolPolicyDraft,
  savedSnapshot: PolicySnapshot | null,
): boolean {
  if (!savedSnapshot) return false
  const baseTools = savedSnapshot.tools || []
  const nextPayload = buildPolicyPayload(draft, baseTools)
  const savedDraft = buildDraftFromSnapshot(savedSnapshot)
  const savedPayload = buildPolicyPayload(savedDraft, baseTools)

  if (nextPayload.profile !== savedPayload.profile) return true
  if (!sameStringArray(nextPayload.disabled_tools || [], savedPayload.disabled_tools || [])) {
    return true
  }
  if (nextPayload.profile === 'custom') {
    if (!sameStringArray(nextPayload.direct_tools || [], savedPayload.direct_tools || [])) {
      return true
    }
    if (!sameStringArray(nextPayload.search_only_tools || [], savedPayload.search_only_tools || [])) {
      return true
    }
  }
  return false
}

export function filterPolicyTools(
  tools: ToolPolicyItem[],
  filter: PolicyToolFilter,
): ToolPolicyItem[] {
  const q = filter.query.trim().toLowerCase()
  const cat = filter.category
  const mode = filter.mode

  return tools.filter((tool) => {
    if (cat !== 'all' && tool.category !== cat) return false
    if (mode !== 'all' && tool.mode !== mode) return false
    if (!q) return true
    if (tool.name.toLowerCase().includes(q)) return true
    if (tool.description.toLowerCase().includes(q)) return true
    if (tool.category_label.toLowerCase().includes(q)) return true
    if (tool.category.toLowerCase().includes(q)) return true
    return (tool.keywords || []).some((kw) => kw.toLowerCase().includes(q))
  })
}
