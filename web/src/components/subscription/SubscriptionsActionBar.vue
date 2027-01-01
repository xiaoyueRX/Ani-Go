<script setup lang="ts">
import {
  Plus, LayoutGrid, List, RefreshCw,
  RotateCcw, Trash2, Sparkles, Layers, ImagePlus,
} from 'lucide-vue-next'
import type { ListFilter } from '../../utils/subscriptionListHistory'
import type { CoverHealStatus } from '../../composables/useSubscriptionsActions'

defineProps<{
  filterType: ListFilter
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
}>()

const emit = defineEmits<{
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
          :title="$t('subsP10.viewPosterGrid')"
          @click="emit('set-view-mode', 'grid')"
        >
          <LayoutGrid :size="13" />
          <span class="hidden sm:inline">{{ $t('subsP10.viewGridShort') }}</span>
        </button>
        <button
          type="button"
          class="h-7 px-2.5 rounded-md text-xs font-semibold flex items-center gap-1 transition-colors cursor-pointer"
          :class="viewMode === 'list' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)]'"
          :title="$t('subsP10.viewStudioList')"
          @click="emit('set-view-mode', 'list')"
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
        :disabled="loading"
        :title="$t('subs.supplementAll')"
        @click="emit('trigger-supplement-all')"
      >
        <RotateCcw :size="13" />
        <span>{{ $t('subs.supplementAll') }}</span>
      </button>

      <button
        type="button"
        data-testid="heal-covers-btn"
        class="v2-btn v2-btn-sm shrink-0"
        :disabled="loading || healingCovers"
        :title="coverHealStatus?.degraded
          ? $t('subs.healCovers.tooltipDegraded', { total: missingCoverCount })
          : (coverHealStatus && coverHealStatus.total_needs_heal > 0
            ? $t('subs.healCovers.tooltipCount', { total: coverHealStatus.total_needs_heal, missing: coverHealStatus.missing_count, mikan: coverHealStatus.mikan_count })
            : $t('subs.healCovers.tooltip'))"
        @click="emit('trigger-heal-covers')"
      >
        <RefreshCw v-if="healingCovers" :size="13" class="animate-spin text-[var(--v2-accent)]" />
        <ImagePlus v-else :size="13" class="text-[var(--v2-accent)]" />
        <span>{{ $t('subs.healCovers.btn') }}</span>
        <span
          v-if="missingCoverCount > 0 && !healingCovers"
          data-testid="heal-covers-badge"
          class="font-mono text-[10px] leading-none px-1.5 py-0.5 rounded-full bg-amber-500/20 text-amber-400 tabular-nums"
          :class="coverHealStatus?.degraded ? 'border border-dashed border-amber-400/60' : ''"
          :title="coverHealStatus?.degraded ? $t('subs.healCovers.tooltipDegraded', { total: missingCoverCount }) : undefined"
        >
          {{ coverHealStatus?.degraded ? `~${missingCoverCount}` : missingCoverCount }}
        </span>
      </button>

      <button
        type="button"
        class="v2-btn v2-btn-sm hidden md:inline-flex"
        :disabled="loading || mergingCollections"
        :title="$t('subs.mergeCollectionsDesc')"
        @click="emit('trigger-merge-collections')"
      >
        <Layers :size="13" :class="{ 'animate-spin': mergingCollections }" />
        <span>{{ $t('subs.mergeCollections') }}</span>
      </button>

      <button v-if="filterType !== 'recycle'" type="button" class="v2-btn v2-btn-sm" @click="emit('enter-batch-delete')">
        <Trash2 :size="13" />
        <span>{{ $t('subs.batchDelete') }}</span>
      </button>

      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="emit('new-subscription')">
        <Plus :size="14" />
        <span>{{ $t('subs.new') }}</span>
      </button>
    </template>
  </div>
</template>
