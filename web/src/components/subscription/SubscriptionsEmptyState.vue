<script setup lang="ts">
import { LayoutGrid, RefreshCw, RotateCcw, Search, Trash2 } from 'lucide-vue-next'
import type { ListFilter } from '../../utils/subscriptionListHistory'

defineProps<{
  filterType: ListFilter
  totalSubsCount: number
}>()

const emit = defineEmits<{
  (e: 'back-to-active'): void
  (e: 'discover'): void
  (e: 'clear-filters'): void
}>()
</script>

<template>
  <div class="v2-panel py-16 px-6 text-center space-y-3">
    <div class="w-12 h-12 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
      <Trash2 v-if="filterType === 'recycle'" :size="22" />
      <LayoutGrid v-else :size="22" />
    </div>
    <h3 class="text-base font-bold text-[var(--v2-ink)]">
      {{ filterType === 'recycle' ? $t('subs.recycle.emptyTitle') : (totalSubsCount > 0 ? $t('subs.empty.noResults') : $t('subs.empty.noSubs')) }}
    </h3>
    <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto">
      {{ filterType === 'recycle' ? $t('subs.recycle.emptyDesc') : (totalSubsCount > 0 ? $t('subs.empty.noResultsDesc') : $t('subs.empty.noSubsDesc')) }}
    </p>
    <div class="pt-2">
      <button v-if="filterType === 'recycle'" type="button" class="v2-btn v2-btn-sm" @click="emit('back-to-active')">
        <RotateCcw :size="13" /><span>{{ $t('subsP10.backToActive') }}</span>
      </button>
      <button v-else-if="totalSubsCount === 0" type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="emit('discover')">
        <Search :size="13" /><span>{{ $t('subs.empty.discover') }}</span>
      </button>
      <button v-else type="button" class="v2-btn v2-btn-sm" @click="emit('clear-filters')">
        <RefreshCw :size="13" /><span>{{ $t('subs.empty.clear') }}</span>
      </button>
    </div>
  </div>
</template>
