<script setup lang="ts">
import { Filter, ListChecks } from 'lucide-vue-next'

defineProps<{
  resultsCount: number
  availableSources: Map<string, number>
  selectedSource: string
  inResultFilter: string
  sortBy: 'default' | 'date' | 'size_desc' | 'size_asc'
  extractedSubgroups: [string, number][]
  selectedSubgroup: string
  batchMode: boolean
  batchProcessing: boolean
}>()

const emit = defineEmits<{
  (e: 'update:selectedSource', val: string): void
  (e: 'update:inResultFilter', val: string): void
  (e: 'update:sortBy', val: 'default' | 'date' | 'size_desc' | 'size_asc'): void
  (e: 'select-subgroup', group: string): void
  (e: 'toggle-batch-mode'): void
}>()
</script>

<template>
  <div v-if="resultsCount > 0" class="v2-panel p-3 sm:p-3.5 space-y-3" data-testid="search-filter-toolbar">
    <div class="flex flex-col md:flex-row md:items-center justify-between gap-2.5 sm:gap-3">
      <div class="flex items-center gap-1.5 overflow-x-auto pb-0.5 sm:pb-0 max-w-full">
        <button
          type="button"
          class="h-7 px-3 rounded-full text-xs font-semibold transition-colors whitespace-nowrap cursor-pointer shrink-0"
          :class="selectedSource === 'all' ? 'bg-[var(--v2-accent)] text-white' : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'"
          @click="emit('update:selectedSource', 'all')"
        >
          {{ $t('search.filterAll') }} ({{ resultsCount }})
        </button>
        <button
          v-for="[src, count] in availableSources"
          :key="src"
          type="button"
          class="h-7 px-3 rounded-full text-xs font-semibold transition-colors whitespace-nowrap cursor-pointer shrink-0"
          :class="selectedSource === src ? 'bg-[var(--v2-accent)] text-white' : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'"
          @click="emit('update:selectedSource', src)"
        >
          {{ src }} ({{ count }})
        </button>
      </div>

      <div class="flex flex-wrap sm:flex-nowrap items-center gap-2 min-w-0">
        <div class="relative w-full sm:w-52 min-w-0">
          <Filter :size="12" class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
          <input
            :value="inResultFilter"
            type="text"
            :placeholder="$t('search.filterKeyword')"
            class="v2-input pl-7 h-8 text-xs w-full"
            @input="emit('update:inResultFilter', ($event.target as HTMLInputElement).value)"
          />
        </div>
        <select
          :value="sortBy"
          class="v2-input flex-1 sm:flex-none sm:w-36 h-8 text-xs font-medium cursor-pointer min-w-0"
          @change="emit('update:sortBy', ($event.target as HTMLSelectElement).value as 'default' | 'date' | 'size_desc' | 'size_asc')"
        >
          <option value="default">{{ $t('search.sortDefault') }}</option>
          <option value="date">{{ $t('search.sortDate') }}</option>
          <option value="size_desc">{{ $t('search.sortSizeDesc') }}</option>
          <option value="size_asc">{{ $t('search.sortSizeAsc') }}</option>
        </select>
        <button
          type="button"
          :disabled="batchProcessing"
          class="v2-btn v2-btn-sm shrink-0"
          :class="batchMode ? 'v2-btn-primary' : ''"
          @click="emit('toggle-batch-mode')"
        >
          <ListChecks :size="14" />
          <span>{{ batchMode ? $t('search.action.batchCancel') : $t('search.action.batchSelect') }}</span>
        </button>
      </div>
    </div>

    <div v-if="extractedSubgroups.length > 0" class="flex items-center gap-1.5 overflow-x-auto overscroll-x-contain touch-pan-x pt-2 border-t border-[var(--v2-border)] text-xs max-w-full">
      <span class="text-[11px] font-semibold text-[var(--v2-ink-subtle)] shrink-0">{{ $t('search.filterGroups') }}</span>
      <button
        type="button"
        class="h-6 px-2.5 rounded-md text-[11px] font-medium whitespace-nowrap cursor-pointer shrink-0"
        :class="selectedSubgroup === 'all' ? 'bg-[var(--v2-ink)] text-[var(--v2-bg)]' : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'"
        @click="emit('select-subgroup', 'all')"
      >
        {{ $t('search.allGroups') }}
      </button>
      <button
        v-for="[group, count] in extractedSubgroups"
        :key="group"
        type="button"
        class="h-6 px-2.5 rounded-md text-[11px] font-medium whitespace-nowrap cursor-pointer shrink-0"
        :class="selectedSubgroup === group ? 'bg-[var(--v2-ink)] text-[var(--v2-bg)]' : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'"
        @click="emit('select-subgroup', group)"
      >
        {{ group }} ({{ count }})
      </button>
    </div>
  </div>
</template>
