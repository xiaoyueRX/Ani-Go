<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount, onMounted, onUnmounted } from 'vue'
import { onBeforeRouteLeave, useRouter } from 'vue-router'
import { saveListView } from '../utils/subscriptionListHistory'
import SubscriptionCard from '../components/SubscriptionCard.vue'
import { useI18n } from 'vue-i18n'
import SubscriptionsHeader from '../components/subscription/SubscriptionsHeader.vue'
import SubscriptionsAiDrawer from '../components/subscription/SubscriptionsAiDrawer.vue'
import SubscriptionsStatusBanners from '../components/subscription/SubscriptionsStatusBanners.vue'
import SubscriptionsEmptyState from '../components/subscription/SubscriptionsEmptyState.vue'
import SubscriptionsListView from '../components/subscription/SubscriptionsListView.vue'
import SubscriptionsTrashView from '../components/subscription/SubscriptionsTrashView.vue'
import SubscriptionsTaskCenter from '../components/subscription/SubscriptionsTaskCenter.vue'
import SubscriptionsBatchDeleteModal from '../components/subscription/SubscriptionsBatchDeleteModal.vue'
import SubscriptionDeleteDialog from '../components/subscription/SubscriptionDeleteDialog.vue'
import { useSubscriptionsData, type SubscriptionItem as Subscription } from '../composables/useSubscriptionsData'
import { useSubscriptionsDeleteQueue } from '../composables/useSubscriptionsDeleteQueue'
import { useSubscriptionEventStream } from '../composables/useSubscriptionEventStream'
import { useSubscriptionsAi } from '../composables/useSubscriptionsAi'
import { useSubscriptionsActions } from '../composables/useSubscriptionsActions'

const { t } = useI18n()

declare global {
  interface Window { showToast: (message: string, type?: 'success' | 'error' | 'info') => void }
}

const router = useRouter()
const deletingId = ref<number | null>(null)
let listClosed = false

const {
  subs, deletedSubs, loading, deletedLoading, error, filterText, filterType, sortBy,
  viewMode, setViewMode, statusTabs, filteredSubs, entry, previousEntry, session,
  proxyImage, fetchSubscriptions, fetchDeletedSubscriptions, restoreScroll,
} = useSubscriptionsData({ t, isClosed: () => listClosed })

function openDetail(id: number) {
  router.push({ name: 'subscription-detail', params: { id }, state: { subscriptionListOrigin: entry ?? null } })
}

onBeforeRouteLeave(to => {
  if (!entry || !session || localStorage.getItem('token') !== session) return
  const id = to.name === 'subscription-detail' ? Number(to.params.id) : 0
  const card = id ? document.querySelector(`[data-subscription-id="${id}"]`) : null
  saveListView(entry, session, {
    search: filterText.value, filter: filterType.value, sort: sortBy.value, y: window.scrollY,
    card: card ? { id, top: card.getBoundingClientRect().top } : undefined,
  })
})

const {
  batchDeleteMode, batchDeleteSelected, undoBarVisible, remainingSeconds, deleteModalOpen,
  deletingSub, deleteFilesChecked, batchDeleteModalOpen, batchDeleteFilesChecked, pendingDeletes,
  undoDeleteFiles, undoCount, enterBatchDeleteMode, exitBatchDeleteMode, toggleBatchSelect,
  openBatchDeleteModal, confirmBatchDeleteWithFiles, scheduleDelete, executePendingDeletes,
  undoDelete, isPending, handleDelete, confirmSingleDelete, cleanup: cleanupDeleteQueue,
} = useSubscriptionsDeleteQueue<Subscription>({ subs, error, t })

const selectableVisibleSubs = computed(() =>
  filterType.value === 'recycle' ? [] : filteredSubs.value.filter(sub => !isPending(sub.id))
)
const allVisibleSelected = computed(() =>
  selectableVisibleSubs.value.length > 0 && selectableVisibleSubs.value.every(sub => batchDeleteSelected.value.has(sub.id))
)

function toggleSelectAllBatch() {
  const deselect = allVisibleSelected.value
  for (const { id } of selectableVisibleSubs.value) {
    if (deselect) batchDeleteSelected.value.delete(id)
    else batchDeleteSelected.value.add(id)
  }
}

watch(filterType, newVal => {
  if (newVal === 'recycle') fetchDeletedSubscriptions()
})

const {
  aiDrawerOpen, aiInput, aiParsing, aiResult, aiSubscribing, parseAiTask, applyAiSubscribe, adjustAiRules,
} = useSubscriptionsAi({ router, t, onSubscribed: fetchSubscriptions })

const {
  mergingCollections, healingCovers, coverHealResult, missingCoverCount, needsCoverHealLocal,
  toggleEnabled, restoreSubscription, triggerSupplement, triggerSupplementAll, triggerHealCovers,
  triggerMergeCollections, listCoverFailed,
} = useSubscriptionsActions<Subscription>({ subs, error, t, fetchSubscriptions, fetchDeletedSubscriptions })

let refreshTimer: ReturnType<typeof setInterval>
const { taskCenter, setupEventStream, closeEventStream } = useSubscriptionEventStream({
  t,
  onRefresh: () => { if (!document.hidden) void fetchSubscriptions() },
  isClosed: () => listClosed,
})

function refreshVisible(includeDeleted = false) {
  if (document.hidden) return
  void fetchSubscriptions()
  if (includeDeleted || filterType.value === 'recycle') void fetchDeletedSubscriptions()
}

const onVisibilityChange = () => refreshVisible(true)

onMounted(() => {
  const active = fetchSubscriptions()
  const deleted = fetchDeletedSubscriptions()
  if (previousEntry) void restoreScroll(filterType.value === 'recycle' ? Promise.all([active, deleted]) : active)
  else window.scrollTo?.({ top: 0, behavior: 'instant' })
  setupEventStream()
  document.addEventListener('visibilitychange', onVisibilityChange)
  window.addEventListener?.('keydown', handleSubsModalKeydown)
  refreshTimer = setInterval(refreshVisible, 30000)
})

function handleSubsModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (deleteModalOpen.value) deleteModalOpen.value = false
  else if (batchDeleteModalOpen.value) batchDeleteModalOpen.value = false
}

onBeforeUnmount(() => { window.removeEventListener?.('keydown', handleSubsModalKeydown) })

onUnmounted(() => {
  listClosed = true
  document.removeEventListener('visibilitychange', onVisibilityChange)
  clearInterval(refreshTimer)
  closeEventStream()
  cleanupDeleteQueue()
})

void scheduleDelete; void executePendingDeletes; void pendingDeletes; void needsCoverHealLocal
</script>

<template>
  <div class="space-y-5 pb-16">
    <SubscriptionsHeader
      :status-tabs="statusTabs" :filter-type="filterType" :filter-text="filterText" :sort-by="sortBy"
      :view-mode="viewMode" :ai-drawer-open="aiDrawerOpen" :loading="loading"
      :healing-covers="healingCovers" :merging-collections="mergingCollections" :missing-cover-count="missingCoverCount"
      :batch-delete-mode="batchDeleteMode" :batch-delete-selected-size="batchDeleteSelected.size"
      :selectable-visible-count="selectableVisibleSubs.length" :all-visible-selected="allVisibleSelected"
      :filtered-count="filteredSubs.length" :total-count="subs.length"
      @update:filter-type="filterType = $event" @update:filter-text="filterText = $event" @update:sort-by="sortBy = $event"
      @set-view-mode="setViewMode" @toggle-ai-drawer="aiDrawerOpen = !aiDrawerOpen"
      @toggle-select-all="toggleSelectAllBatch" @exit-batch-delete="exitBatchDeleteMode"
      @open-batch-delete-modal="openBatchDeleteModal" @enter-batch-delete="enterBatchDeleteMode"
      @trigger-supplement-all="triggerSupplementAll" @trigger-heal-covers="triggerHealCovers"
      @trigger-merge-collections="triggerMergeCollections" @new-subscription="router.push('/subscriptions/new')"
    >
      <SubscriptionsAiDrawer
        :open="aiDrawerOpen" :ai-input="aiInput" :ai-parsing="aiParsing" :ai-result="aiResult" :ai-subscribing="aiSubscribing"
        @update:ai-input="aiInput = $event" @parse="parseAiTask" @subscribe="applyAiSubscribe"
        @adjust-rules="adjustAiRules" @search="title => router.push(`/search?q=${encodeURIComponent(title)}`)"
      />
    </SubscriptionsHeader>

    <SubscriptionsStatusBanners
      :healing-covers="healingCovers" :cover-heal-result="coverHealResult" :error="error"
      :undo-bar-visible="undoBarVisible" :remaining-seconds="remainingSeconds" :undo-count="undoCount" :undo-delete-files="undoDeleteFiles"
      @dismiss-cover-heal="coverHealResult = null" @dismiss-error="error = ''" @retry-load="fetchSubscriptions" @undo-delete="undoDelete"
    />

    <div v-if="loading" class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 animate-pulse">
      <div v-for="i in 12" :key="i" class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
    </div>

    <div
      v-else-if="filterType === 'recycle' && deletedLoading && deletedSubs.length === 0"
      data-testid="recycle-loading-skeleton"
      class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 animate-pulse"
    >
      <div v-for="i in 6" :key="i" class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
    </div>

    <SubscriptionsEmptyState
      v-else-if="filteredSubs.length === 0"
      :filter-type="filterType" :total-subs-count="subs.length"
      @back-to-active="filterType = 'all'" @discover="router.push('/search')" @clear-filters="filterText = ''; filterType = 'all'"
    />

    <SubscriptionsTrashView
      v-else-if="filterType === 'recycle'"
      :items="filteredSubs" :proxy-image="proxyImage"
      @restore="restoreSubscription"
    />

    <SubscriptionsListView
      v-else-if="viewMode === 'list'"
      :items="filteredSubs" :batch-delete-mode="batchDeleteMode" :batch-delete-selected="batchDeleteSelected"
      :is-pending="isPending" :proxy-image="proxyImage" :list-cover-failed="listCoverFailed"
      @toggle-select="toggleBatchSelect" @open-detail="openDetail" @supplement="triggerSupplement"
      @toggle-enabled="sub => toggleEnabled(sub as any)" @delete="sub => handleDelete(sub as any)"
    />

    <div v-else class="grid gap-4 sm:gap-5 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7">
      <SubscriptionCard
        v-for="sub in filteredSubs" :key="sub.id" :sub="sub" :data-subscription-id="sub.id"
        :deleting="deletingId === sub.id" :pending="isPending(sub.id)"
        :batch-delete-mode="batchDeleteMode && !isPending(sub.id)" :batch-selected="batchDeleteSelected.has(sub.id)"
        @click="batchDeleteMode ? (!isPending(sub.id) && toggleBatchSelect(sub.id)) : openDetail(sub.id)"
        @toggle="toggleEnabled(sub)" @delete="isPending(sub.id) ? null : handleDelete(sub)" @supplement="triggerSupplement(sub)"
      />
    </div>

    <SubscriptionDeleteDialog
      :open="deleteModalOpen" :title="deletingSub?.title_cn" :delete-files="deleteFilesChecked"
      @close="deleteModalOpen = false" @update:delete-files="val => { deleteFilesChecked = val }" @confirm="confirmSingleDelete"
    />

    <SubscriptionsBatchDeleteModal
      :open="batchDeleteModalOpen" :count="batchDeleteSelected.size" :delete-files="batchDeleteFilesChecked"
      @close="batchDeleteModalOpen = false" @update:delete-files="val => { batchDeleteFilesChecked = val }" @confirm="confirmBatchDeleteWithFiles"
    />

    <SubscriptionsTaskCenter
      :task-center="taskCenter"
      @toggle-minimize="taskCenter.minimized = !taskCenter.minimized" @close="taskCenter.active = false"
    />
  </div>
</template>
