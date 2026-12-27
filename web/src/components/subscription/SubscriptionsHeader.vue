<script setup lang="ts">
import {
  Search, Plus, X, LayoutGrid, List, RefreshCw,
  RotateCcw, Trash2, Sparkles, Layers, ImagePlus,
} from 'lucide-vue-next'
import type { ListFilter, ListSort } from '../../utils/subscriptionListHistory'

defineProps<{
  statusTabs: { key: ListFilter; label: string; count: number }[]
  filterType: ListFilter
  filterText: string
  sortBy: ListSort
  viewMode: 'grid' | 'list'
  aiDrawerOpen: boolean
  loading: boolean
  healingCovers: boolean
  mergingCollections: boolean
  missingCoverCount: number
  batchDeleteMode: boolean
  batchDeleteSelectedSize: number
  selectableVisibleCount: number
  allVisibleSelected: boolean
  filteredCount: number
  totalCount: number
}>()

const emit = defineEmits<{
  (e: 'update:filterType', val: ListFilter): void
  (e: 'update:filterText', val: string): void
  (e: 'update:sortBy', val: ListSort): void
  (e: 'set-view-mode', mode: 'grid' | 'list'): void
  (e: 'toggle-ai-drawer'): void
  (e: 'toggle-select-all'): void
  (e: 'exit-batch-delete'): void
  (e: 'open-batch-delete-modal'): void
  (e: 'enter-batch-delete'): void
  (e: 'trigger-supplement-all'): void
  (e: 'trigger-heal-covers'): void
  (e: 'trigger-merge-collections'): void
  (e: 'new-subscription'): void
}>()
</script>

<template>
  <section class="v2-panel p-4 sm:p-5 space-y-4">
    <div class="flex flex-col xl:flex-row xl:items-center justify-between gap-3.5">
      <div class="flex flex-wrap items-center gap-3 min-w-0">
        <div class="mr-1">
          <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">
            {{ $t('subs.title') }}
          </h1>
        </div>

        <div class="flex items-center gap-1.5 flex-wrap">
          <button
            v-for="tab in statusTabs"
            :key="tab.key"
            type="button"
            @click="emit('update:filterType', tab.key)"
            class="h-7 px-3 rounded-full text-xs font-semibold flex items-center gap-1.5 border transition-all cursor-pointer"
            :class="filterType === tab.key
              ? 'bg-[var(--v2-accent)] text-white border-[var(--v2-accent)] shadow-xs'
              : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)] hover:text-[var(--v2-ink)]'"
          >
            <span>{{ tab.label }}</span>
            <span
              class="font-mono text-[10px] px-1.5 py-0.2 rounded-full tabular-nums"
              :class="filterType === tab.key ? 'bg-white/20 text-white' : 'bg-[var(--v2-surface)] text-[var(--v2-ink-subtle)]'"
            >
              {{ tab.count }}
            </span>
          </button>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <template v-if="batchDeleteMode && filterType !== 'recycle'">
          <button type="button" class="v2-btn v2-btn-sm" :disabled="selectableVisibleCount === 0" @click="emit('toggle-select-all')">
            {{ allVisibleSelected ? $t('subs.unselectAll') : $t('subs.selectAll') }}
          </button>
          <span class="text-xs font-medium text-[var(--v2-ink-muted)]">{{ $t('subs.selectedCount', { count: batchDeleteSelectedSize }) }}</span>
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('exit-batch-delete')">
            {{ $t('common.cancel') }}
          </button>
          <button type="button" class="v2-btn v2-btn-sm bg-red-500 border-red-500 text-white hover:bg-red-600" :disabled="batchDeleteSelectedSize === 0" @click="emit('open-batch-delete-modal')">
            <Trash2 :size="13" />
            <span>{{ $t('common.delete') }} ({{ batchDeleteSelectedSize }})</span>
          </button>
        </template>

        <template v-else>
          <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)]">
            <button
              type="button"
              class="h-7 px-2.5 rounded-md text-xs font-semibold flex items-center gap-1 transition-colors cursor-pointer"
              :class="viewMode === 'grid' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)]'"
              @click="emit('set-view-mode', 'grid')"
              :title="$t('subsP10.viewPosterGrid')"
            >
              <LayoutGrid :size="13" />
              <span class="hidden sm:inline">{{ $t('subsP10.viewGridShort') }}</span>
            </button>
            <button
              type="button"
              class="h-7 px-2.5 rounded-md text-xs font-semibold flex items-center gap-1 transition-colors cursor-pointer"
              :class="viewMode === 'list' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)]'"
              @click="emit('set-view-mode', 'list')"
              :title="$t('subsP10.viewStudioList')"
            >
              <List :size="13" />
              <span class="hidden sm:inline">{{ $t('subsP10.viewListShort') }}</span>
            </button>
          </div>

          <button
            type="button"
            class="v2-btn v2-btn-sm"
            :class="aiDrawerOpen ? 'border-[var(--v2-accent)] text-[var(--v2-accent)]' : ''"
            @click="emit('toggle-ai-drawer')"
          >
            <Sparkles :size="13" class="text-[var(--v2-accent)]" />
            <span>{{ $t('subsP10.aiTrackShort') }}</span>
          </button>

          <button
            type="button"
            class="v2-btn v2-btn-sm hidden sm:inline-flex"
            @click="emit('trigger-supplement-all')"
            :disabled="loading"
            :title="$t('subs.supplementAll')"
          >
            <RotateCcw :size="13" />
            <span>{{ $t('subs.supplementAll') }}</span>
          </button>

          <button
            type="button"
            class="v2-btn v2-btn-sm"
            @click="emit('trigger-heal-covers')"
            :disabled="loading || healingCovers"
            :title="$t('subs.healCovers.tooltip')"
          >
            <RefreshCw v-if="healingCovers" :size="13" class="animate-spin text-[var(--v2-accent)]" />
            <ImagePlus v-else :size="13" class="text-[var(--v2-accent)]" />
            <span>{{ $t('subs.healCovers.btn') }}</span>
            <span
              v-if="missingCoverCount > 0 && !healingCovers"
              class="font-mono text-[10px] px-1.5 py-0.2 rounded-full bg-amber-500/20 text-amber-400 tabular-nums"
            >
              {{ missingCoverCount }}
            </span>
          </button>

          <button
            type="button"
            class="v2-btn v2-btn-sm hidden md:inline-flex"
            @click="emit('trigger-merge-collections')"
            :disabled="loading || mergingCollections"
            :title="$t('subs.mergeCollectionsDesc')"
          >
            <Layers :size="13" :class="{ 'animate-spin': mergingCollections }" />
            <span>{{ $t('subs.mergeCollections') }}</span>
          </button>

          <button
            v-if="filterType !== 'recycle'"
            type="button"
            class="v2-btn v2-btn-sm"
            @click="emit('enter-batch-delete')"
          >
            <Trash2 :size="13" />
            <span>{{ $t('subs.batchDelete') }}</span>
          </button>

          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm"
            @click="emit('new-subscription')"
          >
            <Plus :size="14" />
            <span>{{ $t('subs.new') }}</span>
          </button>
        </template>
      </div>
    </div>

    <div class="flex flex-col sm:flex-row items-stretch sm:items-center gap-2.5 pt-3 border-t border-[var(--v2-border)]">
      <div class="relative flex-1">
        <Search :size="15" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
        <input
          :value="filterText"
          type="text"
          :placeholder="$t('subs.searchPlaceholder')"
          class="v2-input pl-9 pr-8"
          @input="emit('update:filterText', ($event.target as HTMLInputElement).value)"
        />
        <button
          v-if="filterText"
          type="button"
          class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
          @click="emit('update:filterText', '')"
        >
          <X :size="14" />
        </button>
      </div>

      <div class="flex items-center gap-2 shrink-0">
        <select
          :value="sortBy"
          class="v2-input w-full sm:w-44 text-xs font-medium cursor-pointer"
          @change="emit('update:sortBy', ($event.target as HTMLSelectElement).value as ListSort)"
        >
          <option value="created_at">{{ $t('subs.sort.createdAt') }}</option>
          <option value="title">{{ $t('subs.sort.title') }}</option>
          <option value="progress">{{ $t('subs.sort.progress') }}</option>
          <option value="year">{{ $t('subs.sort.year') }}</option>
        </select>
        <span class="hidden lg:inline text-xs text-[var(--v2-ink-subtle)] font-mono tabular-nums px-1">
          {{ filteredCount }} / {{ totalCount }}
        </span>
      </div>
    </div>

    <slot />
  </section>
</template>
