<script setup lang="ts">
import { ref } from 'vue'
import { Search, X, Globe, Sparkles, Timer, Clock, Info, AlertTriangle, RefreshCw } from 'lucide-vue-next'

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
        <button
          type="button"
          class="v2-btn v2-btn-primary px-3.5 sm:px-5 shrink-0"
          :disabled="loading || !query.trim()"
          @click="emit('search')"
        >
          <span v-if="loading" class="loading loading-spinner loading-xs"></span>
          <template v-else>
            <Search :size="15" />
            <span>{{ $t('search.execute') }}</span>
          </template>
        </button>
      </div>

      <!-- 实时多源开关条 + AI 扩展开关（375px 窄屏横向平滑滚动，无页面溢出） -->
      <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3 pt-0.5 min-w-0">
        <div
          class="flex items-center gap-2 overflow-x-auto flex-nowrap sm:flex-wrap pb-1 sm:pb-0 -mx-1 px-1 max-w-full"
          data-testid="search-source-bar"
        >
          <span class="text-[11px] font-semibold text-[var(--v2-ink-subtle)] flex items-center gap-1 mr-0.5 shrink-0 whitespace-nowrap">
            <Globe :size="13" />
            <span>{{ $t('search.sourcesLabel') }}</span>
          </span>

          <!-- Mikan 内置源 -->
          <div class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-[var(--v2-accent)]/12 border border-[var(--v2-accent)]/30 text-xs font-semibold text-[var(--v2-accent)] shrink-0 whitespace-nowrap">
            <span class="w-1.5 h-1.5 rounded-full bg-[var(--v2-accent)]"></span>
            <span>Mikan</span>
            <span class="text-[10px] opacity-75">[{{ $t('search.builtIn') }}]</span>
          </div>

          <!-- 可即时切换的扩展源 -->
          <button
            v-for="src in extraSources"
            :key="src.key"
            type="button"
            role="switch"
            :aria-checked="sourceEnabled[src.key]"
            :disabled="!!sourceToggling[src.key]"
            class="inline-flex items-center gap-1.5 sm:gap-2 px-2.5 py-1 rounded-full border text-xs font-medium transition-all cursor-pointer shrink-0 whitespace-nowrap"
            :class="sourceEnabled[src.key]
              ? 'bg-emerald-500/12 border-emerald-500/35 text-emerald-400 font-semibold'
              : 'bg-[var(--v2-surface-2)] border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:border-[var(--v2-border-strong)]'"
            @click="emit('toggle-source', src)"
          >
            <span
              class="w-1.5 h-1.5 rounded-full"
              :class="sourceEnabled[src.key] ? 'bg-emerald-400' : 'bg-[var(--v2-ink-subtle)]'"
            ></span>
            <span>{{ src.label }}</span>
            <span class="text-[10px] opacity-70 hidden sm:inline">{{ $t(`search.sourceTags.${src.tagKey}`) }}</span>
            <span class="font-mono text-[10px] px-1.5 py-0.2 rounded bg-black/20">
              {{ sourceEnabled[src.key] ? 'ON' : 'OFF' }}
            </span>
          </button>
        </div>

        <div class="flex flex-wrap items-center justify-between sm:justify-end gap-3 min-w-0">
          <label class="flex items-center gap-2 cursor-pointer text-xs font-semibold text-[var(--v2-ink-muted)] select-none min-w-0">
            <Sparkles :size="14" class="text-[var(--v2-accent)] shrink-0" />
            <span class="whitespace-nowrap">{{ $t('search.smart') }}</span>
            <button
              type="button"
              role="switch"
              class="v2-switch shrink-0"
              :aria-checked="smartSearch"
              :disabled="!aiConfigured"
              @click="aiConfigured && emit('update:smartSearch', !smartSearch)"
            >
              <span class="v2-switch-thumb"></span>
            </button>
            <span v-if="!aiConfigured" class="text-[11px] text-amber-400 truncate">({{ $t('settings.ai.notConfiguredTip') }})</span>
          </label>

          <div v-if="lastSearchTime && resultsCount > 0" class="text-[11px] font-mono text-[var(--v2-ink-subtle)] flex items-center gap-2 tabular-nums shrink-0">
            <span class="flex items-center gap-1"><Timer :size="12" /> {{ (searchDuration / 1000).toFixed(2) }}s</span>
            <span>•</span>
            <span class="flex items-center gap-1"><Clock :size="12" /> {{ lastSearchTime }}</span>
          </div>
        </div>
      </div>
    </section>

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
