<script setup lang="ts">
import { ArrowUpDown, LayoutGrid, List, Search } from 'lucide-vue-next'
import type { DownloadSortKey } from '../../utils/downloadFormat'

export type DownloadFilterTab = 'all' | 'downloading' | 'seeding' | 'completed' | 'paused'
export type DownloadViewMode = 'grouped' | 'flat'

defineProps<{
  currentFilter: DownloadFilterTab
  viewMode: DownloadViewMode
  unimportedOnly: boolean
  sortBy: DownloadSortKey
  searchQuery: string
  counts: {
    all: number
    downloading: number
    seeding: number
    completed: number
    paused: number
  }
}>()

const emit = defineEmits<{
  (e: 'update:currentFilter', val: DownloadFilterTab): void
  (e: 'update:viewMode', val: DownloadViewMode): void
  (e: 'update:unimportedOnly', val: boolean): void
  (e: 'update:sortBy', val: DownloadSortKey): void
  (e: 'update:searchQuery', val: string): void
}>()
</script>

<template>
  <div class="v2-panel p-2.5 sm:p-3 space-y-2">
    <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-2">
      <div class="flex flex-nowrap sm:flex-wrap items-center gap-1 p-1 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] overflow-x-auto overscroll-x-contain touch-pan-x max-w-full min-w-0">
        <button
          v-for="tab in ([
            { id: 'all', label: $t('downloads.action.all'), count: counts.all },
            { id: 'downloading', label: $t('downloads.status.downloading'), count: counts.downloading },
            { id: 'seeding', label: $t('downloads.status.seeding'), count: counts.seeding },
            { id: 'completed', label: $t('downloads.status.completed'), count: counts.completed },
            { id: 'paused', label: $t('downloads.status.paused'), count: counts.paused },
          ] as const)"
          :key="tab.id"
          type="button"
          class="px-2.5 py-1 rounded-lg text-xs font-semibold transition-all cursor-pointer whitespace-nowrap shrink-0"
          :class="currentFilter === tab.id ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
          @click="emit('update:currentFilter', tab.id)"
        >
          {{ tab.label }} <span class="font-mono tabular-nums opacity-80">({{ tab.count }})</span>
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-1.5 sm:gap-2 min-w-0">
        <label class="flex items-center gap-1.5 cursor-pointer text-xs font-medium border border-[var(--v2-border)] bg-[var(--v2-surface-2)] px-2 sm:px-2.5 h-8 rounded-lg whitespace-nowrap shrink-0">
          <input
            type="checkbox"
            :checked="unimportedOnly"
            class="checkbox checkbox-primary checkbox-xs"
            @change="emit('update:unimportedOnly', ($event.target as HTMLInputElement).checked)"
          />
          <span>{{ $t('downloads.filter.unimportedOnly') }}</span>
        </label>

        <div class="inline-flex items-center gap-1 border border-[var(--v2-border)] bg-[var(--v2-surface-2)] px-2 h-8 rounded-lg text-xs shrink-0">
          <ArrowUpDown :size="12" class="text-[var(--v2-ink-muted)] shrink-0" />
          <select
            :value="sortBy"
            :aria-label="$t('downloads.sort.label')"
            class="bg-transparent text-xs font-medium text-[var(--v2-ink)] focus:outline-none cursor-pointer"
            @change="emit('update:sortBy', ($event.target as HTMLSelectElement).value as DownloadSortKey)"
          >
            <option value="active">{{ $t('downloads.sort.active') }}</option>
            <option value="speed">{{ $t('downloads.sort.speed') }}</option>
            <option value="progress">{{ $t('downloads.sort.progress') }}</option>
            <option value="size">{{ $t('downloads.sort.size') }}</option>
          </select>
        </div>

        <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] shrink-0">
          <button
            type="button"
            class="px-2 py-1 rounded-md text-xs font-semibold flex items-center gap-1 cursor-pointer whitespace-nowrap"
            :class="viewMode === 'grouped' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)]'"
            @click="emit('update:viewMode', 'grouped')"
          >
            <LayoutGrid :size="12" class="shrink-0" />
            <span>{{ $t('downloads.view.grouped') }}</span>
          </button>
          <button
            type="button"
            class="px-2 py-1 rounded-md text-xs font-semibold flex items-center gap-1 cursor-pointer whitespace-nowrap"
            :class="viewMode === 'flat' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)]'"
            @click="emit('update:viewMode', 'flat')"
          >
            <List :size="12" class="shrink-0" />
            <span>{{ $t('downloads.view.flat') }}</span>
          </button>
        </div>

        <div class="relative w-full sm:w-52 lg:w-56 min-w-0">
          <Search :size="14" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
          <input
            :value="searchQuery"
            type="text"
            :placeholder="$t('downloads.action.search')"
            :aria-label="$t('downloads.action.search')"
            class="v2-input pl-8 h-8 text-xs w-full"
            @input="emit('update:searchQuery', ($event.target as HTMLInputElement).value)"
          />
        </div>
      </div>
    </div>
  </div>
</template>
