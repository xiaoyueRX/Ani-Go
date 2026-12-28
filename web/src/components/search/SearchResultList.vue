<script setup lang="ts">
import { Filter, ListChecks, CheckSquare, Square, Download, Plus } from 'lucide-vue-next'
import SearchResultItemRow from './SearchResultItemRow.vue'

export interface SearchTorrentItem {
  title: string
  url: string
  magnet: string
  alternate_magnet?: string
  size: number
  pub_date: string
  source: string
  bangumi_id: string
  info_hash: string
  episode_url?: string
  cover_url?: string
  aired_time?: string
  aired_date?: string
}

const props = defineProps<{
  resultsCount: number
  filteredResults: SearchTorrentItem[]
  availableSources: Map<string, number>
  selectedSource: string
  inResultFilter: string
  sortBy: 'default' | 'date' | 'size_desc' | 'size_asc'
  extractedSubgroups: [string, number][]
  selectedSubgroup: string
  batchMode: boolean
  batchProcessing: boolean
  selectedItems: SearchTorrentItem[]
  visibleDownloadsCount: number
  allVisibleSelected: boolean
  directDownloading: Record<string, boolean>
  pluginTargetsCount: number
  subscribed: Set<string>
  isItemSelected: (item: SearchTorrentItem) => boolean
  canDownload: (item: SearchTorrentItem) => boolean
  getItemKey: (item: SearchTorrentItem) => string
  resourceMagnet: (item: SearchTorrentItem) => string
  sourceLink: (item: SearchTorrentItem) => string
  formatPubDate: (d?: string) => string
  findSubscribedId: (item: SearchTorrentItem) => number | undefined
  extractItemSubgroup: (title: string) => string
}>()

const emit = defineEmits<{
  (e: 'update:selectedSource', val: string): void
  (e: 'update:inResultFilter', val: string): void
  (e: 'update:sortBy', val: 'default' | 'date' | 'size_desc' | 'size_asc'): void
  (e: 'select-subgroup', group: string): void
  (e: 'toggle-batch-mode'): void
  (e: 'exit-batch-mode'): void
  (e: 'toggle-select-all'): void
  (e: 'submit-batch', op: 'download' | 'subscribe'): void
  (e: 'toggle-item', item: SearchTorrentItem): void
  (e: 'direct-download', item: SearchTorrentItem): void
  (e: 'choose-plugin', item: SearchTorrentItem): void
  (e: 'copy-magnet', item: SearchTorrentItem): void
  (e: 'open-subscribe', item: SearchTorrentItem): void
  (e: 'view-detail', id: number): void
}>()
</script>

<template>
  <div class="space-y-4">
    <!-- 结果筛选工具栏（375px 窄屏平滑换行不错位） -->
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

      <div v-if="extractedSubgroups.length > 0" class="flex items-center gap-1.5 overflow-x-auto pt-2 border-t border-[var(--v2-border)] text-xs max-w-full">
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

    <!-- 批量浮动操作栏（375px 紧凑排布，不遮挡首条结果） -->
    <div
      v-if="batchMode && filteredResults.length > 0"
      class="sticky top-14 sm:top-18 z-30 v2-panel border-[var(--v2-accent)]/40 p-2.5 sm:p-3 flex flex-wrap items-center justify-between gap-2 sm:gap-3 shadow-xl"
      data-testid="search-batch-bar"
    >
      <div class="flex items-center gap-2 sm:gap-3">
        <button type="button" :disabled="batchProcessing || !visibleDownloadsCount" class="v2-btn v2-btn-sm" @click="emit('toggle-select-all')">
          <component :is="allVisibleSelected ? CheckSquare : Square" :size="14" class="text-[var(--v2-accent)]" />
          <span>{{ allVisibleSelected ? $t('search.action.deselectAll') : $t('search.action.selectAll') }}</span>
        </button>
        <span class="v2-pill font-mono text-xs">{{ $t('search.action.selectedCount', { count: selectedItems.length }) }}</span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5 sm:gap-2">
        <button type="button" :disabled="selectedItems.length === 0 || batchProcessing" class="v2-btn v2-btn-primary v2-btn-sm" @click="emit('submit-batch', 'download')">
          <Download :size="13" />
          <span>{{ $t('search.action.batchDownload') }}</span>
        </button>
        <button type="button" :disabled="selectedItems.length === 0 || batchProcessing" class="v2-btn v2-btn-sm" @click="emit('submit-batch', 'subscribe')">
          <Plus :size="13" />
          <span>{{ $t('search.action.batchSubscribe') }}</span>
        </button>
        <button type="button" :disabled="batchProcessing" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('exit-batch-mode')">
          {{ $t('search.action.batchCancel') }}
        </button>
      </div>
    </div>

    <!-- 过滤空态 -->
    <div v-if="resultsCount > 0 && filteredResults.length === 0" data-testid="search-filter-empty" class="v2-panel p-8 text-center text-sm text-[var(--v2-ink-muted)]">{{ $t('search.filterEmpty') }}</div>

    <!-- 高密度结构化搜索结果行 -->
    <div v-if="filteredResults.length > 0" class="v2-panel overflow-hidden divide-y divide-[var(--v2-border)]">
      <SearchResultItemRow
        v-for="(item, idx) in filteredResults"
        :key="item.info_hash || idx"
        :item="item" :batch-mode="batchMode" :batch-processing="batchProcessing"
        :selected="props.isItemSelected(item)" :can-download="props.canDownload(item)"
        :is-direct-downloading="!!directDownloading[props.getItemKey(item)]"
        :plugin-targets-count="pluginTargetsCount" :is-subscribed="subscribed.has(item.title)"
        :subscribed-id="props.findSubscribedId(item)" :magnet="props.resourceMagnet(item)"
        :source-url="props.sourceLink(item)" :pub-date-label="props.formatPubDate(item.pub_date)"
        :subgroup="props.extractItemSubgroup(item.title)"
        @toggle-item="emit('toggle-item', $event)" @direct-download="emit('direct-download', $event)"
        @choose-plugin="emit('choose-plugin', $event)" @copy-magnet="emit('copy-magnet', $event)"
        @open-subscribe="emit('open-subscribe', $event)" @view-detail="emit('view-detail', $event)"
      />
    </div>
  </div>
</template>
