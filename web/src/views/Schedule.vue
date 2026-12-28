<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import OnboardingModal from '../components/OnboardingModal.vue'
import ChangelogModal from '../components/ChangelogModal.vue'
import ScheduleToolbar from '../components/schedule/ScheduleToolbar.vue'
import ScheduleSkeleton from '../components/schedule/ScheduleSkeleton.vue'
import ScheduleWeekdayStrip from '../components/schedule/ScheduleWeekdayStrip.vue'
import ScheduleStatusBanners from '../components/schedule/ScheduleStatusBanners.vue'
import ScheduleEmptyState from '../components/schedule/ScheduleEmptyState.vue'
import ScheduleBatchBar from '../components/schedule/ScheduleBatchBar.vue'
import ScheduleGrid from '../components/schedule/ScheduleGrid.vue'
import ScheduleSubgroupModals from '../components/schedule/ScheduleSubgroupModals.vue'
import ScheduleDetailModal from '../components/schedule/ScheduleDetailModal.vue'
import { useVersion } from '../composables/useVersion'
import { useAuth } from '../composables/useAuth'
import { useI18n } from 'vue-i18n'
import { useDefaultSubgroups } from '../composables/useDefaultSubgroups'
import { useScheduleCovers } from '../composables/useScheduleCovers'
import { useScheduleBatch } from '../composables/useScheduleBatch'
import { useScheduleData, type ScheduleTorrentItem } from '../composables/useScheduleData'
import { useScheduleModal } from '../composables/useScheduleModal'

const { t } = useI18n()
const { isAuthenticated, isOfflineMode, initAuth, checkAuth } = useAuth()
type TorrentItem = ScheduleTorrentItem

const router = useRouter()
const weekOrder = [1, 2, 3, 4, 5, 6, 7]
const activeTab = ref<'schedule' | 'mysub'>('schedule')
const { defaultSubgroups, loadDefaultSubgroups, saveDefaultSubgroups, isDefaultSubgroup } = useDefaultSubgroups()
const COMMON_SUBGROUPS = [
  '桜都字幕组', '千夏字幕组', '喵萌奶茶屋', 'LoliHouse', 'Airota', 'ANi',
  '极影字幕社', 'SweetSub', 'Haruhana', 'MingY', '星空字幕组',
]

const { getItemCover, handleCoverError, hydrateMissingCovers } = useScheduleCovers<TorrentItem>()
const {
  weekDays, subscribedIds, loading, scheduleSource, isYucPluginEnabled, error, fallbackSourceNotice,
  selectedDayFilter, scheduleSearch, seasonNotice, seasonNoticeDetail, selectedYear, selectedSeason,
  years, seasons, dayNames, todayWeekday, dayCounts, totalEntriesCount, filteredDays,
  subscribedSchedule, subscribedCount, registerSubId, loadSubscribedMap, resolveSubscribedId,
  isItemSubscribed, getItemStats, checkYucPlugin, setScheduleSource, gotoPreviousSeason, fetchSchedule,
} = useScheduleData<TorrentItem>({ t, isAuthenticated, checkAuth, hydrateMissingCovers })

const {
  batchMode, selectedCount, subgroupPickerOpen, subgroupPickerItem, currentSubgroupSet,
  customSubgroupInput, defaultSubgroupPickerOpen, batchResultModal, batchResult, batchSubmitting,
  toggleSelect, confirmSubgroupPicker, cancelSubgroupPicker, confirmDefaultSubgroups,
  skipDefaultSubgroups, toggleSubgroup, addCustomSubgroup, isSelected, enterBatchMode,
  exitBatchMode, confirmBatchSubscribe,
} = useScheduleBatch<TorrentItem>({
  weekDays, defaultSubgroups, saveDefaultSubgroups, t, onRefresh: () => fetchSchedule(false),
})

const {
  selectedItem, selectedMetadata, metaLoading, modalGroups, modalGroupsLoading, modalGroupsError,
  modalSelectedSubgroups, modalSubscribing, modalSubError, subgroupPromptMode, highlightSubgroupList,
  abortModalGroups, handleItemClick, toggleModalSubgroup, focusModalSubgroupList,
  openDefaultSubgroupEditor, subscribeFromModal, openCustomFormFromModal,
} = useScheduleModal<TorrentItem>({
  t, router, isAuthenticated, defaultSubgroups, subscribedIds,
  currentSubgroupSet, customSubgroupInput, defaultSubgroupPickerOpen,
  resolveSubscribedId, registerSubId,
})

const { changelog, showChangelog, checkVersion } = useVersion()
function handleScheduleModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (subgroupPromptMode.value) { subgroupPromptMode.value = null; return }
  if (defaultSubgroupPickerOpen.value) { skipDefaultSubgroups(); return }
  if (subgroupPickerOpen.value) { cancelSubgroupPicker(); return }
  if (batchResultModal.value) { batchResultModal.value = false; return }
  if (selectedItem.value) { selectedItem.value = null }
}
onMounted(async () => {
  if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
    window.addEventListener('keydown', handleScheduleModalKeydown)
  }
  await checkYucPlugin()
  await initAuth()
  await Promise.all([fetchSchedule(true), loadSubscribedMap(), loadDefaultSubgroups()])
  checkVersion()
})
onUnmounted(() => {
  if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
    window.removeEventListener('keydown', handleScheduleModalKeydown)
  }
  abortModalGroups()
})
</script>

<template>
  <div class="space-y-5 pb-16 min-w-0">
    <section class="v2-panel p-4 sm:p-5 space-y-4 min-w-0">
      <ScheduleToolbar
        :is-offline-mode="isOfflineMode" :schedule-source="scheduleSource"
        :is-yuc-plugin-enabled="isYucPluginEnabled" :active-tab="activeTab"
        :selected-year="selectedYear" :selected-season="selectedSeason"
        :years="years" :seasons="seasons" :subscribed-count="subscribedCount"
        :batch-mode="batchMode" :default-subgroups="defaultSubgroups" :loading="loading"
        @set-source="setScheduleSource" @season-change="fetchSchedule(false)"
        @update:selected-year="selectedYear = $event" @update:selected-season="selectedSeason = $event"
        @update:active-tab="activeTab = $event" @open-default-subgroups="openDefaultSubgroupEditor"
        @enter-batch-mode="enterBatchMode" @refresh="fetchSchedule(false, true)"
      />
      <ScheduleWeekdayStrip
        :selected-day-filter="selectedDayFilter" :week-order="weekOrder" :today-weekday="todayWeekday"
        :day-names="dayNames" :day-counts="dayCounts" :total-entries-count="totalEntriesCount"
        :schedule-search="scheduleSearch"
        @update:selected-day-filter="selectedDayFilter = $event" @update:schedule-search="scheduleSearch = $event"
      />
    </section>

    <ScheduleStatusBanners
      :loading="loading" :fallback-source-notice="fallbackSourceNotice"
      :season-notice="seasonNotice" :season-notice-detail="seasonNoticeDetail" :error="error"
      @dismiss-fallback="fallbackSourceNotice = ''" @dismiss-season="seasonNotice = ''"
      @dismiss-error="error = ''" @use-bangumi="setScheduleSource('bangumi')"
    />

    <ScheduleSkeleton v-if="loading" />
    <ScheduleEmptyState
      v-else-if="(activeTab === 'schedule' ? filteredDays.length === 0 : Object.keys(subscribedSchedule).length === 0)"
      :has-filter="Boolean(scheduleSearch || selectedDayFilter !== 'all')"
      @goto-previous-season="gotoPreviousSeason" @reset-filters="scheduleSearch = ''; selectedDayFilter = 'all'"
    />
    <ScheduleGrid
      v-else :active-tab="activeTab" :filtered-days="filteredDays" :subscribed-schedule="subscribedSchedule"
      :today-weekday="todayWeekday" :batch-mode="batchMode" :is-selected="isSelected"
      :is-item-subscribed="isItemSubscribed" :get-item-cover="getItemCover"
      :get-item-stats="getItemStats" :handle-cover-error="handleCoverError"
      @item-click="(item) => (batchMode ? toggleSelect(item) : handleItemClick(item))"
    />

    <div class="text-center py-4">
      <p class="text-xs text-[var(--v2-ink-subtle)]">
        {{ scheduleSource === 'bangumi' ? $t('schedule.creditBangumi') : (scheduleSource === 'yuc' ? $t('schedule.credit') : $t('schedule.creditMikan')) }}
      </p>
    </div>

    <ScheduleBatchBar
      :visible="batchMode" :selected-count="selectedCount" :default-subgroups="defaultSubgroups"
      :batch-submitting="batchSubmitting" @cancel="exitBatchMode" @confirm="confirmBatchSubscribe"
    />
    <ScheduleSubgroupModals
      :common-subgroups="COMMON_SUBGROUPS" :default-subgroup-picker-open="defaultSubgroupPickerOpen"
      :subgroup-picker-open="subgroupPickerOpen" :subgroup-picker-item-title="subgroupPickerItem?.title"
      :current-subgroup-set="currentSubgroupSet" :custom-subgroup-input="customSubgroupInput"
      :batch-mode="batchMode" :batch-result-modal="batchResultModal" :batch-result="batchResult"
      :subgroup-prompt-mode="subgroupPromptMode" :default-subgroups="defaultSubgroups" :modal-subscribing="modalSubscribing"
      @toggle-subgroup="toggleSubgroup" @update:custom-subgroup-input="customSubgroupInput = $event"
      @add-custom-subgroup="addCustomSubgroup" @clear-subgroups="currentSubgroupSet = new Set()"
      @skip-default-subgroups="skipDefaultSubgroups" @confirm-default-subgroups="confirmDefaultSubgroups"
      @cancel-subgroup-picker="cancelSubgroupPicker" @confirm-subgroup-picker="confirmSubgroupPicker"
      @close-batch-result="batchResultModal = false" @close-subgroup-prompt="subgroupPromptMode = null"
      @focus-modal-subgroup-list="focusModalSubgroupList" @open-default-subgroup-editor="openDefaultSubgroupEditor"
      @subscribe-any-subgroup="subscribeFromModal({ allowUnrestricted: true })"
    />
    <ScheduleDetailModal
      :selected-item="selectedItem" :selected-metadata="selectedMetadata" :meta-loading="metaLoading"
      :is-authenticated="isAuthenticated" :is-subscribed="selectedItem ? isItemSubscribed(selectedItem) : false"
      :subscribed-id="selectedItem ? resolveSubscribedId(selectedItem) : null"
      :cover-url="selectedItem ? getItemCover(selectedItem) : ''" :default-subgroups="defaultSubgroups"
      :modal-groups="modalGroups" :modal-groups-loading="modalGroupsLoading" :modal-groups-error="modalGroupsError"
      :modal-selected-subgroups="modalSelectedSubgroups" :modal-subscribing="modalSubscribing"
      :modal-sub-error="modalSubError" :highlight-subgroup-list="highlightSubgroupList"
      :common-subgroups="COMMON_SUBGROUPS" :is-default-subgroup="isDefaultSubgroup"
      @close="selectedItem = null" @open-default-editor="openDefaultSubgroupEditor"
      @toggle-subgroup="toggleModalSubgroup" @subscribe="subscribeFromModal()"
      @open-custom-form="openCustomFormFromModal"
      @view-detail="(id) => { selectedItem = null; router.push(`/subscriptions/${id}`) }"
      @search-anime="(title) => router.push(`/search?q=${encodeURIComponent(title)}`)"
    />
    <OnboardingModal />
    <ChangelogModal :show="showChangelog" :changelog="changelog" @close="showChangelog = false" />
  </div>
</template>
