<script setup lang="ts">
import { Globe, Sparkles, Timer, Clock } from 'lucide-vue-next'
import type { SourceToggleDef } from './SearchSourceBar.vue'

defineProps<{
  extraSources: SourceToggleDef[]
  sourceEnabled: Record<string, boolean>
  sourceToggling: Record<string, boolean>
  smartSearch: boolean
  aiConfigured: boolean
  lastSearchTime: string
  searchDuration: number
  resultsCount: number
}>()

const emit = defineEmits<{
  (e: 'update:smartSearch', val: boolean): void
  (e: 'toggle-source', src: SourceToggleDef): void
}>()
</script>

<template>
  <!-- 实时多源开关条 + AI 扩展开关（375px 窄屏横向平滑滚动，无页面溢出） -->
  <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3 pt-0.5 min-w-0">
    <div
      class="flex items-center gap-2 overflow-x-auto overscroll-x-contain touch-pan-x flex-nowrap sm:flex-wrap pb-1 sm:pb-0 -mx-1 px-1 max-w-full"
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
          :aria-label="$t('search.smart')"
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
</template>
