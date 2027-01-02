<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronRight, Lock, Search, Zap } from 'lucide-vue-next'
import type {
  CategoryBatchAction,
  CategorySummary,
  ToolPolicyItem,
} from '../../utils/mcpToolPolicy'

defineProps<{
  summary: CategorySummary
  tools: ToolPolicyItem[]
  collapsed: boolean
  expandedKeywords: Record<string, boolean>
}>()

const emit = defineEmits<{
  (e: 'toggle-collapse', key: string): void
  (e: 'batch', key: string, action: CategoryBatchAction): void
  (e: 'toggle-enabled', toolName: string, enabled: boolean): void
  (e: 'set-direct', toolName: string, direct: boolean): void
  (e: 'toggle-keywords', toolName: string): void
}>()

const { t } = useI18n()

const MAX_INLINE_KEYWORDS = 4

function visibleKeywords(tool: ToolPolicyItem): string[] {
  const list = tool.keywords || []
  if (list.length <= MAX_INLINE_KEYWORDS) return list
  return list.slice(0, MAX_INLINE_KEYWORDS)
}

function onCheckboxChange(toolName: string, event: Event) {
  const target = event.target as HTMLInputElement | null
  if (!target) return
  emit('toggle-enabled', toolName, target.checked)
}

function batchActions(): Array<{ action: CategoryBatchAction; labelKey: string }> {
  return [
    { action: 'enable_all', labelKey: 'settings.mcpPolicy.category.enableAll' },
    { action: 'disable_all', labelKey: 'settings.mcpPolicy.category.disableAll' },
    { action: 'direct_all', labelKey: 'settings.mcpPolicy.category.directAll' },
    { action: 'search_only_all', labelKey: 'settings.mcpPolicy.category.searchOnlyAll' },
    { action: 'reset_default', labelKey: 'settings.mcpPolicy.category.resetDefault' },
  ]
}
</script>

<template>
  <section
    class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/55 overflow-hidden"
    :data-testid="`mcp-policy-cat-${summary.key}`"
  >
    <div class="flex flex-col xl:flex-row xl:items-center justify-between gap-2.5 px-3.5 py-2.5 bg-[var(--v2-surface-2)]/90 border-b border-[var(--v2-border)]">
      <button
        type="button"
        class="flex items-center gap-2.5 text-left min-w-0 flex-1 cursor-pointer group"
        :aria-expanded="!collapsed"
        :aria-label="t('settings.mcpPolicy.category.toggleAria', { name: summary.label })"
        @click="emit('toggle-collapse', summary.key)"
      >
        <span class="text-[var(--v2-ink-muted)] group-hover:text-[var(--v2-ink)] transition-colors shrink-0">
          <ChevronRight v-if="collapsed" :size="15" />
          <ChevronDown v-else :size="15" />
        </span>
        <span class="font-semibold text-xs sm:text-sm text-[var(--v2-ink)] truncate">{{ summary.label }}</span>
        <div class="flex flex-wrap items-center gap-1.5 min-w-0">
          <span class="v2-pill !h-5 !text-[10px] !px-2 tabular-nums">
            {{ t('settings.mcpPolicy.category.countTotal', { count: summary.total_count }) }}
          </span>
          <span class="v2-pill !h-5 !text-[10px] !px-2 tabular-nums text-emerald-400 border-emerald-500/25 bg-emerald-500/10">
            {{ t('settings.mcpPolicy.category.countDirect', { count: summary.direct_count }) }}
          </span>
          <span class="v2-pill !h-5 !text-[10px] !px-2 tabular-nums text-sky-400 border-sky-500/25 bg-sky-500/10">
            {{ t('settings.mcpPolicy.category.countSearchOnly', { count: summary.search_only_count }) }}
          </span>
          <span
            v-if="summary.disabled_count > 0"
            class="v2-pill !h-5 !text-[10px] !px-2 tabular-nums text-rose-400 border-rose-500/30 bg-rose-500/10"
          >
            {{ t('settings.mcpPolicy.category.countDisabled', { count: summary.disabled_count }) }}
          </span>
        </div>
      </button>

      <div class="flex flex-wrap items-center gap-1.5 shrink-0 pl-6 xl:pl-0">
        <button
          v-for="item in batchActions()"
          :key="item.action"
          type="button"
          class="px-2 py-1 rounded-md text-[11px] font-medium border border-[var(--v2-border)] bg-[var(--v2-surface)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:border-[var(--v2-border-strong)] transition-colors cursor-pointer whitespace-nowrap"
          :aria-label="t('settings.mcpPolicy.category.batchAria', { name: summary.label, action: t(item.labelKey) })"
          :data-testid="`mcp-policy-batch-${summary.key}-${item.action}`"
          @click="emit('batch', summary.key, item.action)"
        >
          {{ t(item.labelKey) }}
        </button>
      </div>
    </div>

    <div v-if="!collapsed" class="divide-y divide-[var(--v2-border)]/70">
      <div
        v-for="tool in tools"
        :key="tool.name"
        class="flex flex-col sm:flex-row sm:items-start justify-between gap-3 px-3.5 py-3 transition-colors"
        :class="tool.enabled ? 'hover:bg-[var(--v2-surface)]/55' : 'opacity-60 bg-[var(--v2-bg)]/45'"
        :data-testid="`mcp-policy-tool-${tool.name}`"
      >
        <div class="flex items-start gap-3 min-w-0 flex-1">
          <input
            type="checkbox"
            class="mt-0.5 h-4 w-4 shrink-0 rounded accent-[var(--v2-accent)] cursor-pointer"
            :checked="tool.enabled"
            :aria-label="t('settings.mcpPolicy.tool.enableAria', { name: tool.name })"
            :data-testid="`mcp-policy-enable-${tool.name}`"
            @change="onCheckboxChange(tool.name, $event)"
          />
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-1.5">
              <code
                class="font-mono text-xs font-semibold break-all"
                :class="tool.enabled ? 'text-[var(--v2-ink)]' : 'line-through text-[var(--v2-ink-muted)]'"
              >{{ tool.name }}</code>
              <span
                v-if="tool.default_direct"
                class="v2-pill !h-[18px] !text-[10px] !px-1.5 border-amber-500/30 text-amber-400 bg-amber-500/10"
              >
                {{ t('settings.mcpPolicy.tool.defaultDirectBadge') }}
              </span>
              <span
                v-if="!tool.enabled"
                class="v2-pill !h-[18px] !text-[10px] !px-1.5 border-rose-500/35 text-rose-400 bg-rose-500/12"
              >
                <Lock :size="10" />
                <span>{{ t('settings.mcpPolicy.tool.disabledBadge') }}</span>
              </span>
              <span class="text-[10px] font-mono tabular-nums text-[var(--v2-ink-subtle)] ml-auto sm:ml-0">
                {{ t('settings.mcpPolicy.tool.tokens', { count: tool.estimated_tokens }) }}
              </span>
            </div>

            <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed break-words">
              {{ tool.description }}
            </p>

            <p
              v-if="!tool.enabled"
              class="text-[11px] text-rose-400/90 flex items-center gap-1"
            >
              <Lock :size="11" class="shrink-0" />
              <span>{{ t('settings.mcpPolicy.tool.disabledHint') }}</span>
            </p>

            <div
              v-if="tool.keywords && tool.keywords.length > 0"
              class="flex flex-wrap items-center gap-1 pt-0.5"
              :title="tool.keywords.join(', ')"
            >
              <span class="text-[10px] text-[var(--v2-ink-subtle)] mr-0.5">
                {{ t('settings.mcpPolicy.tool.keywordsLabel') }}:
              </span>
              <span
                v-for="kw in (expandedKeywords[tool.name] ? tool.keywords : visibleKeywords(tool))"
                :key="kw"
                class="px-1.5 py-0.5 rounded text-[10px] bg-[var(--v2-surface-3)]/80 text-[var(--v2-ink-muted)] border border-[var(--v2-border)]"
              >{{ kw }}</span>
              <button
                v-if="tool.keywords.length > MAX_INLINE_KEYWORDS"
                type="button"
                class="px-1.5 py-0.5 rounded text-[10px] text-[var(--v2-accent)] hover:bg-[var(--v2-accent)]/10 cursor-pointer"
                @click="emit('toggle-keywords', tool.name)"
              >
                {{
                  expandedKeywords[tool.name]
                    ? t('settings.mcpPolicy.tool.collapseKeywords')
                    : t('settings.mcpPolicy.tool.showMoreKeywords', { count: tool.keywords.length - MAX_INLINE_KEYWORDS })
                }}
              </button>
            </div>
          </div>
        </div>

        <div class="pl-7 sm:pl-0 shrink-0 self-start">
          <div
            class="inline-flex items-center rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-0.5"
            :class="{ 'opacity-45 pointer-events-none': !tool.enabled }"
            role="group"
          >
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-[11px] font-semibold transition-colors cursor-pointer whitespace-nowrap"
              :class="tool.enabled && tool.direct
                ? 'bg-emerald-500/18 text-emerald-400 border border-emerald-500/35'
                : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] border border-transparent'"
              :disabled="!tool.enabled"
              :aria-pressed="tool.enabled && tool.direct"
              :aria-label="t('settings.mcpPolicy.tool.modeDirectAria', { name: tool.name })"
              :data-testid="`mcp-policy-direct-${tool.name}`"
              @click="emit('set-direct', tool.name, true)"
            >
              <Zap :size="11" />
              <span>{{ t('settings.mcpPolicy.tool.modeDirect') }}</span>
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-[11px] font-semibold transition-colors cursor-pointer whitespace-nowrap"
              :class="tool.enabled && !tool.direct
                ? 'bg-sky-500/18 text-sky-400 border border-sky-500/35'
                : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] border border-transparent'"
              :disabled="!tool.enabled"
              :aria-pressed="tool.enabled && !tool.direct"
              :aria-label="t('settings.mcpPolicy.tool.modeSearchOnlyAria', { name: tool.name })"
              :data-testid="`mcp-policy-search-${tool.name}`"
              @click="emit('set-direct', tool.name, false)"
            >
              <Search :size="11" />
              <span>{{ t('settings.mcpPolicy.tool.modeSearchOnly') }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
