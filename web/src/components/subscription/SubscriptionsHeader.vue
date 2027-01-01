<script setup lang="ts">
import { Search, X } from 'lucide-vue-next'
import type { ListFilter, ListSort } from '../../utils/subscriptionListHistory'
import type { CoverHealStatus } from '../../composables/useSubscriptionsActions'
import SubscriptionsActionBar from './SubscriptionsActionBar.vue'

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
  coverHealStatus?: CoverHealStatus | null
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

      <SubscriptionsActionBar
        :filter-type="filterType"
        :view-mode="viewMode"
        :ai-drawer-open="aiDrawerOpen"
        :loading="loading"
        :healing-covers="healingCovers"
        :merging-collections="mergingCollections"
        :missing-cover-count="missingCoverCount"
        :cover-heal-status="coverHealStatus"
        :batch-delete-mode="batchDeleteMode"
        :batch-delete-selected-size="batchDeleteSelectedSize"
        :selectable-visible-count="selectableVisibleCount"
        :all-visible-selected="allVisibleSelected"
        @set-view-mode="emit('set-view-mode', $event)"
        @toggle-ai-drawer="emit('toggle-ai-drawer')"
        @toggle-select-all="emit('toggle-select-all')"
        @exit-batch-delete="emit('exit-batch-delete')"
        @open-batch-delete-modal="emit('open-batch-delete-modal')"
        @enter-batch-delete="emit('enter-batch-delete')"
        @trigger-supplement-all="emit('trigger-supplement-all')"
        @trigger-heal-covers="emit('trigger-heal-covers')"
        @trigger-merge-collections="emit('trigger-merge-collections')"
        @new-subscription="emit('new-subscription')"
      />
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
          :aria-label="$t('common.clear')"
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
