<script setup lang="ts">
import { CheckSquare, Square, Download, Plus } from 'lucide-vue-next'
import SearchFilterToolbar from './SearchFilterToolbar.vue'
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
    <SearchFilterToolbar
      :results-count="resultsCount" :available-sources="availableSources"
      :selected-source="selectedSource" :in-result-filter="inResultFilter" :sort-by="sortBy"
      :extracted-subgroups="extractedSubgroups" :selected-subgroup="selectedSubgroup"
      :batch-mode="batchMode" :batch-processing="batchProcessing"
      @update:selected-source="emit('update:selectedSource', $event)"
      @update:in-result-filter="emit('update:inResultFilter', $event)"
      @update:sort-by="emit('update:sortBy', $event)"
      @select-subgroup="emit('select-subgroup', $event)"
      @toggle-batch-mode="emit('toggle-batch-mode')"
    />

    <!-- 批量浮动操作栏（375px 紧凑排布，不遮挡首条结果） -->
    <div
      v-if="batchMode && filteredResults.length > 0"
      class="sticky top-[calc(3.5rem+env(safe-area-inset-top,0px))] lg:top-18 z-30 v2-panel border-[var(--v2-accent)]/40 p-2.5 sm:p-3 flex flex-wrap items-center justify-between gap-2 sm:gap-3 shadow-xl"
      data-testid="search-batch-bar"
    >
      <div class="flex items-center gap-2 sm:gap-3">
        <button type="button" :disabled="batchProcessing || !visibleDownloadsCount" class="v2-btn v2-btn-sm" @click="emit('toggle-select-all')">
          <component :is="allVisibleSelected ? CheckSquare : Square" :size="14" class="text-[var(--v2-accent)]" />
          <span>{{ allVisibleSelected ? $t('search.action.deselectAll') : $t('search.action.selectAll') }}</span>
        </button>
        <span class="v2-pill tabular-nums text-xs">{{ $t('search.action.selectedCount', { count: selectedItems.length }) }}</span>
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
