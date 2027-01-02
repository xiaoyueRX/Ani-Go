import { computed, reactive, ref } from 'vue'
import {
  MCP_DEFAULT_META_TOKENS,
  applyCategoryBatch,
  buildDraftFromSnapshot,
  buildPolicyPayload,
  computeDraftSnapshot,
  filterPolicyTools,
  getMCPToolPolicy,
  isDraftDirty,
  setToolDirect,
  setToolEnabled,
  switchDraftProfile,
  updateMCPToolPolicy,
  type CategoryBatchAction,
  type CategorySummary,
  type PolicySnapshot,
  type PolicyToolFilter,
  type ToolPolicyDraft,
  type ToolPolicyItem,
  type ToolPolicyProfile,
} from '../utils/mcpToolPolicy'

interface UseMcpToolPolicyOptions {
  t: (key: string, params?: Record<string, unknown>) => string
}

export function useMcpToolPolicy({ t }: UseMcpToolPolicyOptions) {
  const loading = ref(false)
  const saving = ref(false)
  const error = ref('')
  const savedMessage = ref('')
  const snapshot = ref<PolicySnapshot | null>(null)
  const draft = ref<ToolPolicyDraft>({
    profile: 'compact',
    disabledTools: [],
    directTools: [],
  })
  const cachedMetaTokens = ref(MCP_DEFAULT_META_TOKENS)

  const filter = reactive<PolicyToolFilter>({
    query: '',
    category: 'all',
    mode: 'all',
  })

  // 默认折叠全部 11 分类，搜索/筛选激活时自动展开匹配分组
  const collapsedCategories = reactive<Record<string, boolean>>({})
  const expandedKeywords = reactive<Record<string, boolean>>({})

  function syncSnapshot(next: PolicySnapshot, initCollapse = false) {
    snapshot.value = next
    draft.value = buildDraftFromSnapshot(next)
    if (next.summary?.meta_estimated_tokens > 0) {
      cachedMetaTokens.value = next.summary.meta_estimated_tokens
    }
    if (initCollapse && Object.keys(collapsedCategories).length === 0) {
      for (const cat of next.categories || []) {
        collapsedCategories[cat.key] = true
      }
    }
  }

  function extractErrorMessage(err: any, fallbackKey: string): string {
    const serverMsg = err?.response?.data?.error
    if (typeof serverMsg === 'string' && serverMsg.trim()) return serverMsg
    return t(fallbackKey)
  }

  async function loadPolicy() {
    loading.value = true
    error.value = ''
    try {
      const data = await getMCPToolPolicy()
      syncSnapshot(data, true)
    } catch (err: any) {
      error.value = extractErrorMessage(err, 'settings.mcpPolicy.loadFailed')
    } finally {
      loading.value = false
    }
  }

  async function savePolicy() {
    if (!snapshot.value || saving.value) return
    saving.value = true
    error.value = ''
    savedMessage.value = ''
    try {
      const payload = buildPolicyPayload(draft.value, snapshot.value.tools || [])
      const updated = await updateMCPToolPolicy(payload)
      syncSnapshot(updated, false)
      savedMessage.value = t('settings.mcpPolicy.saveSuccess', {
        direct: updated.summary.direct_count,
        searchOnly: updated.summary.search_only_count,
        pct: updated.summary.saved_pct.toFixed(1),
      })
      window.showToast?.(savedMessage.value, 'success')
    } catch (err: any) {
      error.value = extractErrorMessage(err, 'settings.mcpPolicy.saveFailed')
      window.showToast?.(error.value, 'error')
    } finally {
      saving.value = false
    }
  }

  function resetDraft() {
    if (!snapshot.value) return
    draft.value = buildDraftFromSnapshot(snapshot.value)
    error.value = ''
    savedMessage.value = ''
  }

  function switchProfile(profile: ToolPolicyProfile) {
    if (!snapshot.value) return
    savedMessage.value = ''
    draft.value = switchDraftProfile(draft.value, snapshot.value.tools || [], profile)
  }

  function toggleEnabled(toolName: string, enabled: boolean) {
    if (!snapshot.value) return
    savedMessage.value = ''
    draft.value = setToolEnabled(draft.value, snapshot.value.tools || [], toolName, enabled)
  }

  function setDirect(toolName: string, direct: boolean) {
    if (!snapshot.value) return
    savedMessage.value = ''
    draft.value = setToolDirect(draft.value, snapshot.value.tools || [], toolName, direct)
  }

  function batchCategory(categoryKey: string, action: CategoryBatchAction) {
    if (!snapshot.value) return
    savedMessage.value = ''
    draft.value = applyCategoryBatch(draft.value, snapshot.value.tools || [], categoryKey, action)
  }

  function clearFilters() {
    filter.query = ''
    filter.category = 'all'
    filter.mode = 'all'
  }

  function toggleCategoryCollapse(categoryKey: string) {
    collapsedCategories[categoryKey] = !collapsedCategories[categoryKey]
  }

  function expandAllCategories() {
    for (const cat of computedState.value.categories) {
      collapsedCategories[cat.key] = false
    }
  }

  function collapseAllCategories() {
    for (const cat of computedState.value.categories) {
      collapsedCategories[cat.key] = true
    }
  }

  function toggleKeywordsExpanded(toolName: string) {
    expandedKeywords[toolName] = !expandedKeywords[toolName]
  }

  const computedState = computed(() => {
    const baseTools = snapshot.value?.tools || []
    const baseCategories = snapshot.value?.categories || []
    return computeDraftSnapshot(draft.value, baseTools, baseCategories, cachedMetaTokens.value)
  })

  const isDirty = computed(() => isDraftDirty(draft.value, snapshot.value))

  const hasActiveFilter = computed(() => {
    return filter.query.trim() !== '' || filter.category !== 'all' || filter.mode !== 'all'
  })

  const filteredTools = computed(() => filterPolicyTools(computedState.value.tools, filter))

  const groupedCategories = computed(() => {
    const toolsByCat = new Map<string, ToolPolicyItem[]>()
    for (const tool of filteredTools.value) {
      const list = toolsByCat.get(tool.category) || []
      list.push(tool)
      toolsByCat.set(tool.category, list)
    }

    const groups: Array<{ summary: CategorySummary; tools: ToolPolicyItem[]; collapsed: boolean }> = []
    for (const cat of computedState.value.categories) {
      const items = toolsByCat.get(cat.key)
      if (!items || items.length === 0) continue
      const collapsed = hasActiveFilter.value ? false : Boolean(collapsedCategories[cat.key])
      groups.push({ summary: cat, tools: items, collapsed })
    }
    return groups
  })

  const savedPercentBarWidth = computed(() => {
    const pct = computedState.value.summary.saved_pct
    return `${Math.max(0, Math.min(100, pct))}%`
  })

  const usedPercentBarWidth = computed(() => {
    const summary = computedState.value.summary
    if (summary.full_estimated_tokens <= 0) return '0%'
    const pct = Math.min(100, (summary.direct_estimated_tokens / summary.full_estimated_tokens) * 100)
    return `${Math.max(0, pct)}%`
  })

  return {
    loading,
    saving,
    error,
    savedMessage,
    snapshot,
    draft,
    filter,
    expandedKeywords,
    computedState,
    isDirty,
    hasActiveFilter,
    filteredTools,
    groupedCategories,
    savedPercentBarWidth,
    usedPercentBarWidth,
    loadPolicy,
    savePolicy,
    resetDraft,
    switchProfile,
    toggleEnabled,
    setDirect,
    batchCategory,
    clearFilters,
    toggleCategoryCollapse,
    expandAllCategories,
    collapseAllCategories,
    toggleKeywordsExpanded,
  }
}
