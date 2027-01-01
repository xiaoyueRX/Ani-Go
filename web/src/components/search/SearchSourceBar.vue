<script setup lang="ts">
import { ref } from 'vue'
import { Loader2, Search, X, Sparkles, Info, AlertTriangle, RefreshCw } from 'lucide-vue-next'
import SearchSourceToggles from './SearchSourceToggles.vue'

export interface SourceToggleDef {
  key: 'ACGRIP_ENABLED' | 'NYAA_ENABLED' | 'ANIMETOSHO_ENABLED'
  label: string
  tagKey: 'acgrip' | 'nyaa' | 'animetosho'
}

defineProps<{
  query: string
  loading: boolean
  extraSources: SourceToggleDef[]
  sourceEnabled: Record<string, boolean>
  sourceToggling: Record<string, boolean>
  smartSearch: boolean
  aiConfigured: boolean
  aiError: string
  expandedQueries: string[]
  lastSearchTime: string
  searchDuration: number
  resultsCount: number
  error: string
  rawError: string
  sourceWarnings?: string[]
}>()

const emit = defineEmits<{
  (e: 'update:query', val: string): void
  (e: 'update:smartSearch', val: boolean): void
  (e: 'search'): void
  (e: 'clear'): void
  (e: 'toggle-source', src: SourceToggleDef): void
  (e: 'clear-error'): void
}>()

const inputRef = ref<HTMLInputElement | null>(null)
defineExpose({
  focus: () => inputRef.value?.focus(),
})
</script>

<template>
  <div class="space-y-4">
    <!-- 宽幅指令检索 Hero + 实时多源开关条 -->
    <section class="v2-panel p-3.5 sm:p-6 space-y-3.5 sm:space-y-4">
      <div class="flex items-center p-1 sm:p-1.5 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border-strong)] focus-within:border-[var(--v2-accent)] focus-within:ring-2 focus-within:ring-[var(--v2-accent)]/20 transition-all min-w-0">
        <div class="pl-2.5 sm:pl-3 text-[var(--v2-ink-subtle)] shrink-0">
          <Search :size="18" />
        </div>
        <input
          ref="inputRef"
          :value="query"
          type="text"
          class="flex-1 min-w-0 bg-transparent border-none outline-none px-2.5 sm:px-3 py-2 text-sm sm:text-base font-medium text-[var(--v2-ink)] placeholder:text-[var(--v2-ink-subtle)]"
          :placeholder="$t('search.placeholder')"
          @input="emit('update:query', ($event.target as HTMLInputElement).value)"
          @keyup.enter="emit('search')"
        />
        <button
          v-if="query"
          type="button"
          class="p-1.5 rounded-lg text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] mr-1 shrink-0"
          :aria-label="$t('common.close')"
          @click="emit('clear')"
        >
          <X :size="15" />
        </button>
        <button type="button" class="v2-btn v2-btn-primary px-3.5 sm:px-5 shrink-0" :disabled="loading || !query.trim()" @click="emit('search')">
          <Loader2 v-if="loading" :size="15" class="animate-spin" />
          <template v-else>
            <Search :size="15" />
            <span>{{ $t('search.execute') }}</span>
          </template>
        </button>
      </div>

      <SearchSourceToggles
        :extra-sources="extraSources"
        :source-enabled="sourceEnabled"
        :source-toggling="sourceToggling"
        :smart-search="smartSearch"
        :ai-configured="aiConfigured"
        :last-search-time="lastSearchTime"
        :search-duration="searchDuration"
        :results-count="resultsCount"
        @update:smart-search="emit('update:smartSearch', $event)"
        @toggle-source="emit('toggle-source', $event)"
      />
    </section>

    <!-- 部分资源站降级提示 -->
    <div v-if="sourceWarnings && sourceWarnings.length > 0" data-testid="search-source-warnings" class="v2-panel border-amber-500/30 bg-amber-500/10 text-amber-400 px-4 py-2.5 flex items-start gap-2.5 text-xs font-medium">
      <AlertTriangle :size="15" class="shrink-0 mt-0.5" />
      <div class="min-w-0 space-y-1">
        <span>{{ $t('search.sourceDegraded', { count: sourceWarnings.length }) }}</span>
        <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11px] font-mono text-amber-300/90">
          <span v-for="(warn, idx) in sourceWarnings" :key="`${warn}-${idx}`" class="inline-flex items-center gap-1 break-all">
            <span v-if="/\bcooldown\b/i.test(warn)" data-testid="search-source-cooldown-badge" class="rounded border border-amber-400/40 bg-amber-500/20 px-1 py-0 text-[10px] font-sans font-semibold text-amber-300 shrink-0">{{ $t('search.sourceCooldownBadge') }}</span>
            <span>{{ warn }}</span>
          </span>
        </div>
      </div>
    </div>

    <!-- AI 降级提示 -->
    <div v-if="smartSearch && aiError" class="v2-panel border-amber-500/30 bg-amber-500/10 text-amber-400 px-4 py-3 flex items-center gap-2.5 text-xs font-medium">
      <Info :size="16" class="shrink-0" />
      <span>{{ $t('search.degraded') }}</span>
    </div>

    <!-- 扩展检索词 -->
    <div v-if="resultsCount > 0 && expandedQueries.length > 1" class="v2-panel p-3 flex flex-wrap items-center gap-2">
      <span class="text-[11px] font-semibold text-[var(--v2-ink-subtle)] flex items-center gap-1 mr-1">
        <Sparkles :size="12" class="text-[var(--v2-accent)]" /> {{ $t('search.expanded') }}:
      </span>
      <span v-for="(item, idx) in expandedQueries" :key="`${item}-${idx}`" class="v2-pill text-xs">
        {{ item }}
      </span>
    </div>

    <!-- 人性化网络错误诊断 -->
    <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 space-y-2">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="flex items-start gap-3 min-w-0 flex-1">
          <AlertTriangle :size="18" class="shrink-0 mt-0.5" />
          <div class="space-y-1 min-w-0">
            <h4 class="font-semibold text-xs">{{ $t('search.error.title') }}</h4>
            <p class="text-xs text-[var(--v2-ink)] break-words">{{ error }}</p>
          </div>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button
            type="button"
            class="v2-btn v2-btn-sm min-h-[32px]"
            data-testid="search-retry-btn"
            :disabled="loading || !query.trim()"
            @click="emit('search')"
          >
            <RefreshCw :size="13" />
            <span>{{ $t('search.error.retry') }}</span>
          </button>
          <button type="button" class="p-1 rounded hover:bg-red-500/20 shrink-0" :aria-label="$t('common.close')" @click="emit('clear-error')">
            <X :size="14" />
          </button>
        </div>
      </div>
      <details v-if="rawError && rawError !== error" class="pl-7 text-[11px] font-mono text-[var(--v2-ink-muted)]">
        <summary class="cursor-pointer hover:text-[var(--v2-ink)]">{{ $t('search.error.rawDetails') }}</summary>
        <pre class="mt-1.5 p-2 rounded-lg bg-black/25 whitespace-pre-wrap break-all">{{ rawError }}</pre>
      </details>
    </div>
  </div>
</template>
