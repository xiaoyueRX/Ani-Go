<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ChevronLeft, Plus } from 'lucide-vue-next'
import SearchPluginDialog from '../components/SearchPluginDialog.vue'
import SubscriptionReviewDialog from '../components/SubscriptionReviewDialog.vue'
import SearchSourceBar from '../components/search/SearchSourceBar.vue'
import SearchResultList from '../components/search/SearchResultList.vue'
import SearchIdlePanel from '../components/search/SearchIdlePanel.vue'
import SearchGroupModal from '../components/search/SearchGroupModal.vue'
import { useDefaultSubgroups } from '../composables/useDefaultSubgroups'
import { useSearchEngine } from '../composables/useSearchEngine'
import { useSearchSubscribe } from '../composables/useSearchSubscribe'

declare global {
  interface Window { showToast: (message: string, type?: 'success' | 'error' | 'info') => void }
}

const { t, locale } = useI18n()
const router = useRouter()
const route = useRoute()
const sourceBarRef = ref<InstanceType<typeof SearchSourceBar> | null>(null)
const { defaultSubgroups, loadDefaultSubgroups, isDefaultSubgroup } = useDefaultSubgroups()

const sharedBatchProcessing = ref(false)
let exitBatchModeBridge = () => {}

const {
  query, results, loading, error, rawError, hasSearched, lastSearchTime, searchDuration,
  smartSearch, expandedQueries, usedAI, aiError, aiConfigured, extraSources, sourceEnabled,
  sourceToggling, selectedSource, inResultFilter, sortBy, selectedSubgroup, searchHistory,
  pluginTargets, pluginSelection, availableSources, extractedSubgroups, filteredResults,
  loadSourceSettings, toggleSource, loadPluginTargets, choosePlugin, loadSearchHistory,
  removeHistoryItem, clearAllHistory, loadCapabilities, handleSearch, quickSearch, clearQuery,
  selectSubgroup, extractItemSubgroup, sourceLink, resourceMagnet, copyMagnet, formatPubDate,
  cleanup: cleanupEngine,
} = useSearchEngine({
  t,
  locale,
  batchProcessing: sharedBatchProcessing,
  exitBatchMode: () => exitBatchModeBridge(),
  focusSearchInput: () => sourceBarRef.value?.focus(),
})

const {
  subscribed, subscribedIdMap, directDownloading, batchMode, selectedItems, batchProcessing,
  reviewItems, showGroupModal, groupSubmitting, selectedItem, subgroups, subgroupSearch,
  groupLoading, groupError, selectedModalSubgroups, searchSubgroupPromptMode, highlightSearchGroups,
  filteredSubgroups, visibleDownloads, allVisibleSelected, loadSubscribedList, findSubscribedId,
  getItemKey, canDownload, directDownload, isItemSelected, toggleItemSelection, toggleSelectAll,
  exitBatchMode, submitBatch, markReviewedItems, closeGroups, toggleModalSubgroup,
  focusSearchSubgroupList, openSubscribe, saveSubscription, subscribe, confirmGroupSubscribe,
  cleanup: cleanupSubscribe,
} = useSearchSubscribe({
  t,
  filteredResults,
  defaultSubgroups,
  batchProcessing: sharedBatchProcessing,
})

exitBatchModeBridge = exitBatchMode

function handleSearchModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (searchSubgroupPromptMode.value) { searchSubgroupPromptMode.value = null; return }
  if (showGroupModal.value && !groupSubmitting.value) { closeGroups() }
}

onMounted(async () => {
  loadSearchHistory(); loadSubscribedList(); void loadDefaultSubgroups(); void loadSourceSettings(); void loadPluginTargets()
  window.addEventListener?.('focus', loadPluginTargets)
  window.addEventListener?.('keydown', handleSearchModalKeydown)
  const q = route.query.q
  if (typeof q === 'string' && q.trim()) { query.value = q; void handleSearch() }
  await loadCapabilities()
})

onUnmounted(() => {
  cleanupEngine(); cleanupSubscribe()
  window.removeEventListener?.('focus', loadPluginTargets)
  window.removeEventListener?.('keydown', handleSearchModalKeydown)
})

void usedAI; void subscribedIdMap; void saveSubscription
</script>

<template>
  <div class="space-y-5 pb-16">
    <!-- 顶部页头：第一个子元素必须为原生 <header>，仅使用 ChevronLeft/Plus/Search 图标（契约测试要求） -->
    <header class="app-page-header v2-panel p-4 sm:p-5">
      <div class="min-w-0 flex-1">
        <div class="flex items-center gap-2.5 flex-wrap">
          <h1 class="app-page-title">{{ $t('search.title') }}</h1>
          <span v-if="results.length > 0" class="v2-pill font-mono text-xs">{{ $t('search.resultsCount', { count: results.length }) }}</span>
        </div>
        <p class="app-page-subtitle">{{ $t('search.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <router-link to="/subscriptions/new" class="v2-btn v2-btn-sm min-h-[36px]">
          <Plus :size="15" aria-hidden="true" />
          <span>{{ $t('search.addManually') }}</span>
        </router-link>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm min-h-[36px]" @click="router.push('/schedule')">
          <ChevronLeft :size="15" />
          <span>{{ $t('search.back') }}</span>
        </button>
      </div>
    </header>

    <SearchSourceBar
      ref="sourceBarRef"
      v-model:query="query"
      v-model:smart-search="smartSearch"
      :loading="loading" :extra-sources="extraSources" :source-enabled="sourceEnabled" :source-toggling="sourceToggling"
      :ai-configured="aiConfigured" :ai-error="aiError" :expanded-queries="expandedQueries"
      :last-search-time="lastSearchTime" :search-duration="searchDuration" :results-count="results.length"
      :error="error" :raw-error="rawError"
      @search="handleSearch" @clear="clearQuery" @toggle-source="toggleSource" @clear-error="error = ''; rawError = ''"
    />

    <!-- 搜索加载骨架屏（契约保留在 Search.vue） -->
    <div v-if="loading && results.length === 0" class="space-y-3" data-testid="search-loading-skeleton">
      <div v-for="i in 5" :key="i" class="v2-panel p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3 animate-pulse">
        <div class="space-y-2 flex-1 min-w-0">
          <div class="h-4 w-3/4 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="flex items-center gap-2">
            <div class="h-3 w-16 rounded-full bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-20 rounded-full bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-24 rounded-full bg-[var(--v2-surface-2)]"></div>
          </div>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="h-8 w-20 rounded-lg bg-[var(--v2-surface-2)]"></div>
          <div class="h-8 w-20 rounded-lg bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>
    </div>

    <SearchResultList
      v-if="results.length > 0"
      v-model:selected-source="selectedSource" v-model:in-result-filter="inResultFilter" v-model:sort-by="sortBy"
      :results-count="results.length" :filtered-results="filteredResults" :available-sources="availableSources"
      :extracted-subgroups="extractedSubgroups" :selected-subgroup="selectedSubgroup"
      :batch-mode="batchMode" :batch-processing="batchProcessing" :selected-items="selectedItems"
      :visible-downloads-count="visibleDownloads.length" :all-visible-selected="allVisibleSelected"
      :direct-downloading="directDownloading" :plugin-targets-count="pluginTargets.length" :subscribed="subscribed"
      :is-item-selected="isItemSelected" :can-download="canDownload" :get-item-key="getItemKey"
      :resource-magnet="resourceMagnet" :source-link="sourceLink" :format-pub-date="formatPubDate"
      :find-subscribed-id="findSubscribedId" :extract-item-subgroup="extractItemSubgroup"
      @select-subgroup="selectSubgroup" @toggle-batch-mode="batchMode ? exitBatchMode() : (batchMode = true)"
      @exit-batch-mode="exitBatchMode" @toggle-select-all="toggleSelectAll" @submit-batch="submitBatch"
      @toggle-item="toggleItemSelection" @direct-download="directDownload" @choose-plugin="choosePlugin"
      @copy-magnet="copyMagnet" @open-subscribe="openSubscribe" @view-detail="id => router.push(`/subscriptions/${id}`)"
    />

    <SearchIdlePanel
      v-else-if="!loading && results.length === 0"
      :has-searched="hasSearched" :error="error" :search-history="searchHistory"
      @quick-search="quickSearch" @remove-history="removeHistoryItem" @clear-history="clearAllHistory"
    />

    <SearchGroupModal
      v-model:subgroup-search="subgroupSearch"
      :show-group-modal="showGroupModal" :group-submitting="groupSubmitting" :group-loading="groupLoading" :group-error="groupError"
      :selected-title="selectedItem?.title || ''" :subgroups="subgroups" :filtered-subgroups="filteredSubgroups"
      :selected-modal-subgroups="selectedModalSubgroups" :default-subgroups="defaultSubgroups"
      :highlight-search-groups="highlightSearchGroups" :search-subgroup-prompt-mode="searchSubgroupPromptMode"
      :is-default-subgroup="isDefaultSubgroup"
      @close="closeGroups" @toggle-subgroup="toggleModalSubgroup" @confirm="confirmGroupSubscribe"
      @subscribe-empty="selectedItem && subscribe(selectedItem, '')" @focus-subgroup-list="focusSearchSubgroupList"
    />

    <SubscriptionReviewDialog v-if="reviewItems.length" :items="reviewItems" @saved="markReviewedItems" @close="reviewItems = []" />
    <SearchPluginDialog v-if="pluginSelection" :item="pluginSelection.item" :targets="pluginSelection.targets" @close="pluginSelection = null; loadPluginTargets()" />
  </div>
</template>
