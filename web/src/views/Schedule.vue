<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import OnboardingModal from '../components/OnboardingModal.vue'
import ChangelogModal from '../components/ChangelogModal.vue'
import ScheduleToolbar from '../components/schedule/ScheduleToolbar.vue'
import ScheduleWeekdayStrip from '../components/schedule/ScheduleWeekdayStrip.vue'
import ScheduleStatusBanners from '../components/schedule/ScheduleStatusBanners.vue'
import ScheduleWeekGrid from '../components/schedule/ScheduleWeekGrid.vue'
import ScheduleBatchBar from '../components/schedule/ScheduleBatchBar.vue'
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
const { isAuthenticated, isOfflineMode, authStatus, authError, initAuth, checkAuth, logout } = useAuth()
type TorrentItem = ScheduleTorrentItem

const router = useRouter()
const activeTab = ref<'schedule' | 'mysub'>('schedule')
const { defaultSubgroups, loadDefaultSubgroups, saveDefaultSubgroups, isDefaultSubgroup } = useDefaultSubgroups()
const COMMON_SUBGROUPS = [
  '桜都字幕组', '千夏字幕组', '喵萌奶茶屋', 'LoliHouse', 'Airota', 'ANi',
  '极影字幕社', 'SweetSub', 'Haruhana', 'MingY', '星空字幕组',
]
const { getItemCover, handleCoverError, hydrateMissingCovers } = useScheduleCovers<TorrentItem>()
const {
  weekDays, subscribedIds, loading, scheduleSource, activeFallbackSource, effectiveScheduleSource, isYucPluginEnabled, error, fallbackSourceNotice,
  selectedDayFilter, scheduleSearch, seasonNotice, seasonNoticeDetail, selectedYear, selectedSeason,
  years, seasons, dayNames, todayWeekday, dayCounts, totalEntriesCount, filteredDays,
  subscribedSchedule, subscribedCount, registerSubId, loadSubscribedMap, resolveSubscribedId,
  isItemSubscribed, getItemStats, checkYucPlugin, setScheduleSource, gotoPreviousSeason, fetchSchedule,
} = useScheduleData<TorrentItem>({ t, isAuthenticated, checkAuth, hydrateMissingCovers })
const weekOrder = computed(() => [1, 2, 3, 4, 5, 6, 7, ...[8, 9].filter(d => (dayCounts.value[d] || 0) > 0)])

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
  selectedItem, selectedMetadata, metaLoading, metaError, modalGroups, modalGroupsLoading, modalGroupsError,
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
  window.addEventListener?.('keydown', handleScheduleModalKeydown)
  await checkYucPlugin()
  await initAuth()
  await Promise.all([fetchSchedule(true), loadSubscribedMap(), loadDefaultSubgroups()])
  checkVersion()
})
onUnmounted(() => {
  window.removeEventListener?.('keydown', handleScheduleModalKeydown)
  abortModalGroups()
})
</script>

<template>
  <div class="space-y-3 sm:space-y-5 min-w-0" :class="batchMode ? 'pb-24 sm:pb-16' : 'pb-2'">
    <section class="v2-panel p-3 sm:p-5 space-y-2.5 sm:space-y-4 min-w-0">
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

    <div
      v-if="authStatus === 'unavailable' || authError"
      class="v2-panel px-3.5 py-2.5 sm:px-4 sm:py-3 border-amber-500/35 bg-amber-500/10 flex flex-col sm:flex-row sm:items-center justify-between gap-2 text-xs"
      role="status"
    >
      <span class="text-amber-300 font-medium">{{ authError ? $t(authError) : $t('auth.serviceUnavailable') }}</span>
      <div class="flex items-center gap-2 shrink-0">
        <button type="button" class="v2-btn v2-btn-sm" @click="checkAuth()">{{ $t('auth.retryVerify') }}</button>
        <button type="button" class="v2-btn v2-btn-sm v2-btn-primary" @click="logout()">{{ $t('auth.reLogin') }}</button>
      </div>
    </div>

    <ScheduleStatusBanners
      :loading="loading" :fallback-source-notice="fallbackSourceNotice"
      :season-notice="seasonNotice" :season-notice-detail="seasonNoticeDetail" :error="error"
      @dismiss-fallback="fallbackSourceNotice = ''" @dismiss-season="seasonNotice = ''"
      @dismiss-error="error = ''" @use-bangumi="setScheduleSource('bangumi')"
    />

    <ScheduleWeekGrid
      :loading="loading" :active-tab="activeTab" :filtered-days="filteredDays"
      :subscribed-schedule="subscribedSchedule" :today-weekday="todayWeekday" :batch-mode="batchMode"
      :has-filter="Boolean(scheduleSearch || selectedDayFilter !== 'all')" :schedule-source="effectiveScheduleSource" :show-source-badge="Boolean(activeFallbackSource)"
      :is-selected="isSelected" :is-item-subscribed="isItemSubscribed" :get-item-cover="getItemCover"
      :get-item-stats="getItemStats" :handle-cover-error="handleCoverError"
      @goto-previous-season="gotoPreviousSeason" @reset-filters="scheduleSearch = ''; selectedDayFilter = 'all'"
      @item-click="(item) => (batchMode ? toggleSelect(item) : handleItemClick(item))"
    />

    <ScheduleBatchBar :visible="batchMode" :selected-count="selectedCount" :default-subgroups="defaultSubgroups" :batch-submitting="batchSubmitting" @cancel="exitBatchMode" @confirm="confirmBatchSubscribe" />
    <ScheduleSubgroupModals :common-subgroups="COMMON_SUBGROUPS" :default-subgroup-picker-open="defaultSubgroupPickerOpen" :subgroup-picker-open="subgroupPickerOpen" :subgroup-picker-item-title="subgroupPickerItem?.title" :current-subgroup-set="currentSubgroupSet" :custom-subgroup-input="customSubgroupInput" :batch-mode="batchMode" :batch-result-modal="batchResultModal" :batch-result="batchResult" :subgroup-prompt-mode="subgroupPromptMode" :default-subgroups="defaultSubgroups" :modal-subscribing="modalSubscribing" @toggle-subgroup="toggleSubgroup" @update:custom-subgroup-input="customSubgroupInput = $event" @add-custom-subgroup="addCustomSubgroup" @clear-subgroups="currentSubgroupSet = new Set()" @skip-default-subgroups="skipDefaultSubgroups" @confirm-default-subgroups="confirmDefaultSubgroups" @cancel-subgroup-picker="cancelSubgroupPicker" @confirm-subgroup-picker="confirmSubgroupPicker" @close-batch-result="batchResultModal = false" @close-subgroup-prompt="subgroupPromptMode = null" @focus-modal-subgroup-list="focusModalSubgroupList" @open-default-subgroup-editor="openDefaultSubgroupEditor" @subscribe-any-subgroup="subscribeFromModal({ allowUnrestricted: true })" />
    <ScheduleDetailModal
      :selected-item="selectedItem" :selected-metadata="selectedMetadata" :meta-loading="metaLoading" :meta-error="metaError"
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
