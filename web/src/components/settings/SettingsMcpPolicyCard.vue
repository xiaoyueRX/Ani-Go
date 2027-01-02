<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Cpu,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  X,
} from 'lucide-vue-next'
import SettingsMcpPolicyCategory from './SettingsMcpPolicyCategory.vue'
import { useMcpToolPolicy } from '../../composables/useMcpToolPolicy'
import type { ToolModeFilter, ToolPolicyProfile } from '../../utils/mcpToolPolicy'

const { t } = useI18n()

const {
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
} = useMcpToolPolicy({ t })

const profiles: ToolPolicyProfile[] = ['compact', 'full', 'custom']
const modeFilters: Array<{ value: ToolModeFilter; labelKey: string }> = [
  { value: 'all', labelKey: 'settings.mcpPolicy.filters.allModes' },
  { value: 'direct', labelKey: 'settings.mcpPolicy.filters.modeDirect' },
  { value: 'search_only', labelKey: 'settings.mcpPolicy.filters.modeSearchOnly' },
  { value: 'disabled', labelKey: 'settings.mcpPolicy.filters.modeDisabled' },
]

onMounted(() => {
  loadPolicy()
})
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-5" data-testid="mcp-policy-card">
    <!-- 顶部标题与操作栏 -->
    <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
      <div class="flex items-start gap-3 min-w-0">
        <div class="w-10 h-10 rounded-xl bg-emerald-500/12 text-emerald-400 flex items-center justify-center shrink-0">
          <SlidersHorizontal :size="19" />
        </div>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.mcpPolicy.title') }}</h3>
            <span
              v-if="isDirty"
              class="v2-pill !h-5 !text-[10px] border-amber-500/40 bg-amber-500/12 text-amber-400"
              data-testid="mcp-policy-unsaved-badge"
            >
              {{ t('settings.mcpPolicy.unsavedBadge') }}
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5 leading-relaxed">
            {{ t('settings.mcpPolicy.desc') }}
          </p>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="loading || saving"
          :aria-label="t('settings.mcpPolicy.refresh')"
          @click="loadPolicy"
        >
          <RefreshCw :size="13" :class="{ 'animate-spin': loading }" />
          <span>{{ t('settings.mcpPolicy.refresh') }}</span>
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="!isDirty || saving || loading"
          :aria-label="t('settings.mcpPolicy.resetSaved')"
          @click="resetDraft"
        >
          <RotateCcw :size="13" />
          <span>{{ t('settings.mcpPolicy.resetSaved') }}</span>
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-primary v2-btn-sm"
          :disabled="saving || loading || !snapshot"
          :aria-label="t('settings.mcpPolicy.saveAndApply')"
          data-testid="mcp-policy-save-btn"
          @click="savePolicy"
        >
          <RefreshCw v-if="saving" :size="13" class="animate-spin" />
          <Save v-else :size="13" />
          <span>{{ saving ? t('settings.mcpPolicy.saving') : t('settings.mcpPolicy.saveAndApply') }}</span>
        </button>
      </div>
    </div>

    <!-- 错误 / 成功提示 -->
    <div
      v-if="error"
      class="flex items-start justify-between gap-2 rounded-lg border border-rose-500/35 bg-rose-500/10 px-3.5 py-2.5 text-xs text-rose-400"
      role="alert"
    >
      <div class="flex items-start gap-2 min-w-0">
        <AlertCircle :size="15" class="shrink-0 mt-0.5" />
        <span class="break-words">{{ error }}</span>
      </div>
      <button
        type="button"
        class="shrink-0 hover:opacity-80 cursor-pointer"
        :aria-label="t('common.close')"
        @click="error = ''"
      >
        <X :size="14" />
      </button>
    </div>

    <div
      v-if="savedMessage"
      class="flex items-start justify-between gap-2 rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-3.5 py-2.5 text-xs text-emerald-400"
      role="status"
    >
      <div class="flex items-start gap-2 min-w-0">
        <CheckCircle2 :size="15" class="shrink-0 mt-0.5" />
        <span class="break-words">{{ savedMessage }}</span>
      </div>
      <button
        type="button"
        class="shrink-0 hover:opacity-80 cursor-pointer"
        :aria-label="t('common.close')"
        @click="savedMessage = ''"
      >
        <X :size="14" />
      </button>
    </div>

    <!-- 加载骨架 -->
    <div v-if="loading && !snapshot" class="space-y-3 animate-pulse">
      <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
        <div class="h-20 rounded-xl bg-[var(--v2-surface-2)]"></div>
        <div class="h-20 rounded-xl bg-[var(--v2-surface-2)]"></div>
        <div class="h-20 rounded-xl bg-[var(--v2-surface-2)]"></div>
      </div>
      <div class="h-24 rounded-xl bg-[var(--v2-surface-2)]"></div>
      <div class="h-12 rounded-xl bg-[var(--v2-surface-2)]"></div>
    </div>

    <!-- 加载失败空态 -->
    <div v-else-if="!snapshot && error" class="v2-panel-muted p-6 text-center space-y-3">
      <p class="text-xs text-[var(--v2-ink-muted)]">{{ error }}</p>
      <button type="button" class="v2-btn v2-btn-sm" @click="loadPolicy">
        <RefreshCw :size="13" />
        <span>{{ t('settings.mcpPolicy.retry') }}</span>
      </button>
    </div>

    <template v-else-if="snapshot">
      <!-- 三档预设切换 -->
      <div class="space-y-2">
        <div class="grid grid-cols-1 md:grid-cols-3 gap-2.5">
          <button
            v-for="p in profiles"
            :key="p"
            type="button"
            class="text-left rounded-xl border p-3.5 transition-all cursor-pointer space-y-1"
            :class="draft.profile === p
              ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/10 shadow-[0_0_0_1px_var(--v2-accent)]'
              : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/65 hover:border-[var(--v2-border-strong)]'"
            :aria-pressed="draft.profile === p"
            :data-testid="`mcp-policy-profile-${p}`"
            @click="switchProfile(p)"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-bold text-[var(--v2-ink)]">
                {{ t(`settings.mcpPolicy.profiles.${p}.label`) }}
              </span>
              <Sparkles v-if="p === 'compact'" :size="13" class="text-[var(--v2-accent)] shrink-0" />
            </div>
            <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">
              {{ t(`settings.mcpPolicy.profiles.${p}.desc`) }}
            </p>
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[var(--v2-ink-subtle)] px-0.5">
          <span class="inline-flex items-center gap-1">
            <ShieldCheck :size="12" class="text-emerald-400 shrink-0" />
            <span>{{ t('settings.mcpPolicy.profileHintKeepDisabled', { count: computedState.summary.disabled_count }) }}</span>
          </span>
          <span v-if="draft.profile !== 'custom'">
            {{ t('settings.mcpPolicy.autoCustomHint') }}
          </span>
        </div>
      </div>

      <!-- 顶部实时统计栏与 Token 节省进度条 -->
      <div class="v2-panel-muted p-4 space-y-3.5" data-testid="mcp-policy-stats">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="inline-flex items-center gap-1.5 text-[11px] font-semibold text-emerald-400">
            <Cpu :size="13" />
            <span>{{ t('settings.mcpPolicy.localEngineBadge') }}</span>
          </span>
          <span
            class="v2-pill !h-5 !text-[10px]"
            :class="computedState.summary.meta_tools_exposed
              ? 'border-sky-500/35 bg-sky-500/12 text-sky-400'
              : 'text-[var(--v2-ink-subtle)]'"
          >
            {{
              computedState.summary.meta_tools_exposed
                ? t('settings.mcpPolicy.stats.metaToolsActive', { count: computedState.summary.meta_tools_count })
                : t('settings.mcpPolicy.stats.metaToolsOff')
            }}
          </span>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-5 gap-2.5">
          <div class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] px-3 py-2">
            <div class="text-[10px] text-[var(--v2-ink-subtle)]">{{ t('settings.mcpPolicy.stats.total') }}</div>
            <div class="text-base font-bold tabular-nums text-[var(--v2-ink)]">{{ computedState.summary.total_tools }}</div>
          </div>
          <div class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] px-3 py-2">
            <div class="text-[10px] text-[var(--v2-ink-subtle)]">{{ t('settings.mcpPolicy.stats.enabled') }}</div>
            <div class="text-base font-bold tabular-nums text-[var(--v2-ink)]">{{ computedState.summary.enabled_count }}</div>
          </div>
          <div class="rounded-lg border border-rose-500/20 bg-[var(--v2-surface)] px-3 py-2">
            <div class="text-[10px] text-rose-400/90">{{ t('settings.mcpPolicy.stats.disabled') }}</div>
            <div class="text-base font-bold tabular-nums text-rose-400">{{ computedState.summary.disabled_count }}</div>
          </div>
          <div class="rounded-lg border border-emerald-500/20 bg-[var(--v2-surface)] px-3 py-2">
            <div class="text-[10px] text-emerald-400/90">{{ t('settings.mcpPolicy.stats.direct') }}</div>
            <div class="text-base font-bold tabular-nums text-emerald-400">{{ computedState.summary.direct_count }}</div>
          </div>
          <div class="rounded-lg border border-sky-500/20 bg-[var(--v2-surface)] px-3 py-2 col-span-2 sm:col-span-1">
            <div class="text-[10px] text-sky-400/90">{{ t('settings.mcpPolicy.stats.searchOnly') }}</div>
            <div class="text-base font-bold tabular-nums text-sky-400">{{ computedState.summary.search_only_count }}</div>
          </div>
        </div>

        <div class="space-y-1.5">
          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div class="flex items-center gap-2 min-w-0">
              <span class="font-medium text-[var(--v2-ink-muted)]">
                {{ t('settings.mcpPolicy.stats.tokenUsageTitle') }}
              </span>
              <span
                class="v2-pill !h-[18px] !text-[10px] !px-1.5"
                :class="isDirty ? 'text-amber-400 border-amber-500/30 bg-amber-500/10' : 'text-emerald-400 border-emerald-500/30 bg-emerald-500/10'"
              >
                {{
                  isDirty
                    ? t('settings.mcpPolicy.stats.previewModeHint')
                    : t('settings.mcpPolicy.stats.serverAuthoritativeHint')
                }}
              </span>
            </div>
            <div class="flex flex-wrap items-center gap-2 tabular-nums">
              <span class="font-mono font-semibold text-[var(--v2-ink)]">
                {{
                  t('settings.mcpPolicy.stats.directVsFull', {
                    direct: computedState.summary.direct_estimated_tokens,
                    full: computedState.summary.full_estimated_tokens,
                  })
                }}
              </span>
              <span class="font-semibold text-emerald-400">
                {{
                  t('settings.mcpPolicy.stats.savedPct', {
                    pct: computedState.summary.saved_pct.toFixed(1),
                    saved: computedState.summary.saved_tokens,
                  })
                }}
              </span>
            </div>
          </div>

          <div class="h-2.5 w-full rounded-full bg-[var(--v2-surface-3)] overflow-hidden flex border border-[var(--v2-border)]">
            <div
              class="h-full bg-gradient-to-r from-[var(--v2-accent)] to-amber-500 transition-all duration-200"
              :style="{ width: usedPercentBarWidth }"
            ></div>
            <div class="h-full flex-1 bg-emerald-500/20"></div>
          </div>

          <div
            v-if="computedState.summary.meta_tools_exposed"
            class="text-[11px] text-[var(--v2-ink-subtle)] tabular-nums"
          >
            {{ t('settings.mcpPolicy.stats.metaIncluded', { tokens: computedState.summary.meta_estimated_tokens }) }}
          </div>
        </div>
      </div>

      <!-- 搜索与筛选栏 -->
      <div class="space-y-2.5">
        <div class="flex flex-col md:flex-row gap-2">
          <div class="relative flex-1 min-w-0">
            <Search :size="14" class="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] pointer-events-none" />
            <input
              v-model="filter.query"
              type="text"
              class="v2-input v2-input-sm !pl-9 !pr-8"
              :placeholder="t('settings.mcpPolicy.filters.searchPlaceholder')"
              :aria-label="t('settings.mcpPolicy.filters.searchPlaceholder')"
              data-testid="mcp-policy-search-input"
            />
            <button
              v-if="filter.query"
              type="button"
              class="absolute right-2 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)] cursor-pointer"
              :aria-label="t('settings.mcpPolicy.filters.clear')"
              @click="filter.query = ''"
            >
              <X :size="13" />
            </button>
          </div>

          <select
            v-model="filter.category"
            class="v2-select-sm md:w-52 shrink-0"
            :aria-label="t('settings.mcpPolicy.filters.allCategories', { count: computedState.categories.length })"
            data-testid="mcp-policy-category-select"
          >
            <option value="all">
              {{ t('settings.mcpPolicy.filters.allCategories', { count: computedState.categories.length }) }}
            </option>
            <option
              v-for="cat in computedState.categories"
              :key="cat.key"
              :value="cat.key"
            >
              {{ cat.label }} ({{ cat.total_count }})
            </option>
          </select>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5" role="tablist">
            <button
              v-for="mf in modeFilters"
              :key="mf.value"
              type="button"
              class="px-2.5 py-1 rounded-full text-[11px] font-semibold border transition-colors cursor-pointer whitespace-nowrap"
              :class="filter.mode === mf.value
                ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/15 text-[var(--v2-accent)]'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
              :aria-selected="filter.mode === mf.value"
              :data-testid="`mcp-policy-mode-filter-${mf.value}`"
              @click="filter.mode = mf.value"
            >
              {{ t(mf.labelKey) }}
            </button>
          </div>

          <div class="flex flex-wrap items-center gap-2 text-[11px]">
            <span class="text-[var(--v2-ink-subtle)] tabular-nums">
              {{ t('settings.mcpPolicy.filters.matchedCount', { count: filteredTools.length }) }}
            </span>
            <button
              v-if="hasActiveFilter"
              type="button"
              class="text-[var(--v2-accent)] hover:underline cursor-pointer"
              @click="clearFilters"
            >
              {{ t('settings.mcpPolicy.filters.clear') }}
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] cursor-pointer"
              @click="expandAllCategories"
            >
              <ChevronDown :size="12" />
              <span>{{ t('settings.mcpPolicy.filters.expandAll') }}</span>
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2 py-1 rounded-md border border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] cursor-pointer"
              @click="collapseAllCategories"
            >
              <ChevronUp :size="12" />
              <span>{{ t('settings.mcpPolicy.filters.collapseAll') }}</span>
            </button>
          </div>
        </div>
      </div>

      <!-- 11 分类可折叠分组 -->
      <div v-if="groupedCategories.length > 0" class="space-y-2.5">
        <SettingsMcpPolicyCategory
          v-for="group in groupedCategories"
          :key="group.summary.key"
          :summary="group.summary"
          :tools="group.tools"
          :collapsed="group.collapsed"
          :expanded-keywords="expandedKeywords"
          @toggle-collapse="toggleCategoryCollapse"
          @batch="batchCategory"
          @toggle-enabled="toggleEnabled"
          @set-direct="setDirect"
          @toggle-keywords="toggleKeywordsExpanded"
        />
      </div>

      <div v-else class="v2-panel-muted p-8 text-center space-y-2">
        <p class="text-sm font-semibold text-[var(--v2-ink)]">{{ t('settings.mcpPolicy.filters.emptyTitle') }}</p>
        <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('settings.mcpPolicy.filters.emptyDesc') }}</p>
        <button type="button" class="v2-btn v2-btn-sm mt-1" @click="clearFilters">
          {{ t('settings.mcpPolicy.filters.clear') }}
        </button>
      </div>
    </template>
  </div>
</template>
