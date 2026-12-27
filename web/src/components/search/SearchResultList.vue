<script setup lang="ts">
import {
  Filter, ListChecks, CheckSquare, Square, Download, Plus, Check,
  HardDrive, Calendar, CloudUpload, Copy, ExternalLink
} from 'lucide-vue-next'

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

function proxyImage(url: string | undefined): string {
  if (!url) return ''
  if (url.startsWith('http') || url.startsWith('//')) {
    const target = url.startsWith('//') ? 'https:' + url : url
    return `/api/proxy/image?url=${encodeURIComponent(target)}`
  }
  return url
}

function extractQualityTags(title: string): string[] {
  const hits: string[] = []
  const patterns: [RegExp, string][] = [
    [/2160p|4K/i, '4K'],
    [/1080p/i, '1080P'],
    [/720p/i, '720P'],
    [/HEVC|x265|H\.265/i, 'HEVC'],
    [/简日|简繁|CHS|CHT/i, '中文'],
  ]
  for (const [re, label] of patterns) {
    if (re.test(title) && !hits.includes(label)) hits.push(label)
  }
  return hits.slice(0, 3)
}

function formatSize(size: number): string {
  if (!size || size <= 0) return '0 B'
  const mb = size / 1024 / 1024
  return mb >= 1024 ? (mb / 1024).toFixed(2) + ' GB' : mb.toFixed(1) + ' MB'
}

function sourceBadgeClass(source: string): string {
  const map: Record<string, string> = {
    Mikan: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/30',
    Nyaa: 'bg-sky-500/12 text-sky-400 border-sky-500/30',
    'ACG.RIP': 'bg-emerald-500/12 text-emerald-400 border-emerald-500/30',
    AnimeTosho: 'bg-violet-500/12 text-violet-400 border-violet-500/30',
  }
  return map[source] || 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
}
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

    <!-- 高密度结构化搜索结果行 -->
    <div v-if="filteredResults.length > 0" class="v2-panel overflow-hidden divide-y divide-[var(--v2-border)]">
      <div
        v-for="(item, idx) in filteredResults"
        :key="item.info_hash || idx"
        class="p-3.5 sm:px-5 hover:bg-[var(--v2-surface-2)]/55 transition-colors flex flex-col lg:flex-row lg:items-center justify-between gap-3"
        :class="{ 'bg-[var(--v2-accent)]/6': props.isItemSelected(item) }"
      >
        <div class="flex items-start gap-3 min-w-0 flex-1">
          <input
            v-if="batchMode && props.canDownload(item)"
            type="checkbox"
            :checked="props.isItemSelected(item)"
            :disabled="batchProcessing"
            :aria-label="$t('search.action.selectResult', { title: item.title })"
            class="checkbox checkbox-primary checkbox-sm mt-1 shrink-0"
            @change="emit('toggle-item', item)"
          />

          <div v-if="item.cover_url" class="w-11 h-15 rounded-lg bg-[var(--v2-surface-2)] shrink-0 overflow-hidden border border-[var(--v2-border)] hidden sm:block">
            <img :src="proxyImage(item.cover_url)" :alt="item.title" class="w-full h-full object-cover" loading="lazy" decoding="async" />
          </div>

          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-1.5">
              <span
                v-if="item.url && item.url.includes('/Home/Bangumi/') && !item.magnet"
                class="text-[10px] font-bold px-2 py-0.5 rounded-md bg-[var(--v2-accent)] text-white"
              >
                {{ $t('search.seriesEntry') }}
              </span>
              <span v-else class="text-[10px] font-bold px-2 py-0.5 rounded-md border" :class="sourceBadgeClass(item.source)">
                {{ item.source }}
              </span>

              <span v-if="props.extractItemSubgroup(item.title)" class="text-[11px] font-semibold px-2 py-0.5 rounded-md bg-[var(--v2-surface-2)] text-[var(--v2-ink)] border border-[var(--v2-border)]">
                {{ props.extractItemSubgroup(item.title) }}
              </span>

              <span v-for="tag in extractQualityTags(item.title)" :key="tag" class="text-[10px] font-mono font-semibold px-1.5 py-0.5 rounded bg-[var(--v2-accent)]/10 text-[var(--v2-accent)]">
                {{ tag }}
              </span>
            </div>

            <h3 class="text-sm font-semibold leading-snug text-[var(--v2-ink)] break-all select-all">
              {{ item.title }}
            </h3>

            <div class="flex flex-wrap items-center gap-3 text-[11px] font-mono text-[var(--v2-ink-subtle)] tabular-nums">
              <span v-if="item.size > 0" class="flex items-center gap-1">
                <HardDrive :size="11" /> {{ formatSize(item.size) }}
              </span>
              <span v-if="props.formatPubDate(item.pub_date)" class="flex items-center gap-1">
                <Calendar :size="11" /> {{ props.formatPubDate(item.pub_date) }}
              </span>
              <span v-if="item.bangumi_id">BGM: {{ item.bangumi_id }}</span>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-1.5 shrink-0 flex-wrap justify-end">
          <button
            v-if="props.canDownload(item)"
            type="button"
            :disabled="directDownloading[props.getItemKey(item)]"
            class="v2-btn v2-btn-sm text-[var(--v2-accent)]"
            :title="$t('search.action.downloadDirect')"
            @click="emit('direct-download', item)"
          >
            <Download :size="13" />
            <span>{{ $t('search.action.downloadDirect') }}</span>
          </button>

          <button
            v-if="props.resourceMagnet(item) && pluginTargetsCount > 0"
            type="button"
            class="v2-btn v2-btn-sm"
            :title="$t('search.plugin.open')"
            @click="emit('choose-plugin', item)"
          >
            <CloudUpload :size="13" />
          </button>

          <button
            v-if="props.resourceMagnet(item)"
            type="button"
            class="v2-btn v2-btn-sm"
            :title="$t('search.action.copyMagnet')"
            @click="emit('copy-magnet', item)"
          >
            <Copy :size="13" />
            <span class="hidden sm:inline">{{ $t('search.action.copyMagnet') }}</span>
          </button>

          <a
            v-if="props.sourceLink(item)"
            :href="props.sourceLink(item)"
            target="_blank"
            rel="noopener noreferrer"
            class="v2-btn v2-btn-sm w-8 px-0"
            :title="$t('search.action.openSource')"
          >
            <ExternalLink :size="13" />
          </a>

          <button
            v-if="subscribed.has(item.title) && props.findSubscribedId(item)"
            type="button"
            class="v2-btn v2-btn-sm bg-emerald-500/15 border-emerald-500/40 text-emerald-400 hover:bg-emerald-500/25"
            @click="emit('view-detail', props.findSubscribedId(item)!)"
          >
            <Check :size="13" />
            <span>{{ $t('search.action.viewDetail') }}</span>
          </button>
          <button
            v-else
            type="button"
            class="v2-btn v2-btn-sm"
            :class="subscribed.has(item.title) ? 'bg-emerald-500/20 border-emerald-500/40 text-emerald-400' : 'v2-btn-primary'"
            :disabled="subscribed.has(item.title)"
            @click="emit('open-subscribe', item)"
          >
            <component :is="subscribed.has(item.title) ? Check : Plus" :size="13" />
            <span>{{ subscribed.has(item.title) ? $t('search.action.subscribed') : $t('search.action.subscribe') }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
