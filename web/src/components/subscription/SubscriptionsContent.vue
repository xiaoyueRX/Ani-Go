<script setup lang="ts">
import SubscriptionCard from '../SubscriptionCard.vue'
import SubscriptionsEmptyState from './SubscriptionsEmptyState.vue'
import SubscriptionsTrashView from './SubscriptionsTrashView.vue'
import SubscriptionsListView from './SubscriptionsListView.vue'
import type { ListFilter } from '../../utils/subscriptionListHistory'
import type { SubscriptionItem } from '../../composables/useSubscriptionsData'

defineProps<{
  loading: boolean
  filterType: ListFilter
  deletedLoading: boolean
  deletedError?: string
  deletedSubsCount: number
  filteredSubs: SubscriptionItem[]
  totalSubsCount: number
  viewMode: 'grid' | 'list'
  deletingId: number | null
  batchDeleteMode: boolean
  batchDeleteSelected: Set<number>
  isPending: (id: number) => boolean
  proxyImage: (url: string | undefined) => string
  listCoverFailed: (event: Event) => void
}>()

const emit = defineEmits<{
  (e: 'back-to-active'): void
  (e: 'discover'): void
  (e: 'clear-filters'): void
  (e: 'retry-deleted'): void
  (e: 'restore', ids: number[]): void
  (e: 'toggle-select', id: number): void
  (e: 'open-detail', id: number): void
  (e: 'supplement', sub: SubscriptionItem): void
  (e: 'toggle-enabled', sub: SubscriptionItem): void
  (e: 'delete', sub: SubscriptionItem): void
}>()
</script>

<template>
  <div v-if="loading" data-testid="subscriptions-loading-skeleton" class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 animate-pulse">
    <div v-for="i in 12" :key="i" class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
  </div>

  <div
    v-else-if="filterType === 'recycle' && deletedLoading && deletedSubsCount === 0"
    data-testid="recycle-loading-skeleton"
    class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 animate-pulse"
  >
    <div v-for="i in 6" :key="i" class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
  </div>

  <div
    v-else-if="filterType === 'recycle' && deletedError && deletedSubsCount === 0"
    role="alert"
    data-testid="recycle-load-error"
    class="v2-panel py-14 px-6 text-center space-y-3 border-red-500/30 bg-red-500/5"
  >
    <p class="text-sm font-semibold text-red-400">{{ deletedError }}</p>
    <button type="button" class="v2-btn v2-btn-sm" @click="emit('retry-deleted')">
      {{ $t('common.retry') }}
    </button>
  </div>

  <SubscriptionsEmptyState
    v-else-if="filteredSubs.length === 0"
    :filter-type="filterType" :total-subs-count="totalSubsCount"
    @back-to-active="emit('back-to-active')" @discover="emit('discover')" @clear-filters="emit('clear-filters')"
  />

  <SubscriptionsTrashView
    v-else-if="filterType === 'recycle'"
    :items="filteredSubs" :proxy-image="proxyImage"
    @restore="emit('restore', $event)"
  />

  <SubscriptionsListView
    v-else-if="viewMode === 'list'"
    :items="filteredSubs" :batch-delete-mode="batchDeleteMode" :batch-delete-selected="batchDeleteSelected"
    :is-pending="isPending" :proxy-image="proxyImage" :list-cover-failed="listCoverFailed"
    @toggle-select="emit('toggle-select', $event)" @open-detail="emit('open-detail', $event)" @supplement="emit('supplement', $event as SubscriptionItem)"
    @toggle-enabled="sub => emit('toggle-enabled', sub as SubscriptionItem)" @delete="sub => emit('delete', sub as SubscriptionItem)"
  />

  <div v-else class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7">
    <SubscriptionCard
      v-for="sub in filteredSubs" :key="sub.id" :sub="sub" :data-subscription-id="sub.id"
      :deleting="deletingId === sub.id" :pending="isPending(sub.id)"
      :batch-delete-mode="batchDeleteMode && !isPending(sub.id)" :batch-selected="batchDeleteSelected.has(sub.id)"
      @click="batchDeleteMode ? (!isPending(sub.id) && emit('toggle-select', sub.id)) : emit('open-detail', sub.id)"
      @toggle="emit('toggle-enabled', sub)" @delete="isPending(sub.id) ? null : emit('delete', sub)" @supplement="emit('supplement', sub)"
    />
  </div>
</template>
