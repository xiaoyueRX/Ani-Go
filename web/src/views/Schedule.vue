<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { Antenna, LayoutGrid, RefreshCw, Calendar, SlidersHorizontal, WifiOff, Sparkles, ListChecks } from 'lucide-vue-next'
import OnboardingModal from '../components/OnboardingModal.vue'
import ChangelogModal from '../components/ChangelogModal.vue'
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
  '桜都字幕组', '千夏字幕组', '喵萌奶茶屋', 'LoliHouse',
  'Airota', 'ANi', '极影字幕社', 'SweetSub',
  'Haruhana', 'MingY', '星空字幕组',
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
  weekDays, defaultSubgroups, saveDefaultSubgroups, t,
  onRefresh: () => fetchSchedule(false),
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
  <div class="space-y-5 pb-16">
    <section class="v2-panel p-4 sm:p-5 space-y-4">
      <div class="space-y-3.5">
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div class="min-w-0">
            <div class="flex items-center gap-2.5 flex-wrap">
              <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)] whitespace-nowrap">{{ $t('schedule.title') }}</h1>
              <span v-if="isOfflineMode" class="v2-pill text-amber-400 border-amber-500/30 bg-amber-500/10">
                <WifiOff :size="11" /><span>{{ $t('schedule.offlineMode') }}</span>
              </span>
            </div>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('schedule.subtitle') }}</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-xs max-w-full overflow-x-auto no-scrollbar">
            <button type="button" @click="setScheduleSource('bangumi')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer shrink-0 whitespace-nowrap" :class="scheduleSource === 'bangumi' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
              <Calendar :size="12" /><span>{{ $t('schedule.sourceBangumi') }}</span>
            </button>
            <button type="button" @click="setScheduleSource('mikan')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer shrink-0 whitespace-nowrap" :class="scheduleSource === 'mikan' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
              <Sparkles :size="12" /><span>{{ $t('schedule.sourceMikan') }}</span>
            </button>
            <button v-if="isYucPluginEnabled" type="button" @click="setScheduleSource('yuc')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer shrink-0 whitespace-nowrap" :class="scheduleSource === 'yuc' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
              <Antenna :size="12" /><span>{{ $t('schedule.sourceYuc') }}</span>
            </button>
          </div>

          <div v-if="activeTab === 'schedule'" class="flex items-center gap-1 bg-[var(--v2-surface-2)] border border-[var(--v2-border)] rounded-lg px-1.5 h-8">
            <select v-model="selectedYear" @change="fetchSchedule(false)" class="bg-transparent text-xs font-semibold outline-none cursor-pointer">
              <option v-for="y in years" :key="y" :value="y">{{ y }}</option>
            </select>
            <span class="text-[var(--v2-border-strong)]">/</span>
            <select v-model="selectedSeason" @change="fetchSchedule(false)" class="bg-transparent text-xs font-semibold outline-none cursor-pointer">
              <option v-for="s in seasons" :key="s.value" :value="s.value">{{ s.label }}</option>
            </select>
          </div>

          <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-xs">
            <button type="button" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 cursor-pointer" :class="activeTab === 'schedule' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)]' : 'text-[var(--v2-ink-muted)]'" @click="activeTab = 'schedule'">
              <Antenna :size="12" /><span>{{ $t('schedule.tabs.all') }}</span>
            </button>
            <button type="button" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 cursor-pointer" :class="activeTab === 'mysub' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)]' : 'text-[var(--v2-ink-muted)]'" @click="activeTab = 'mysub'">
              <LayoutGrid :size="12" /><span>{{ $t('schedule.tabs.mine') }}</span>
              <span v-if="subscribedCount > 0" class="font-mono text-[10px] text-[var(--v2-accent)]">({{ subscribedCount }})</span>
            </button>
          </div>

          <button v-if="!batchMode" type="button" class="v2-btn v2-btn-sm max-w-full" @click="openDefaultSubgroupEditor" :title="$t('schedule.defaultBtnTooltip')">
            <SlidersHorizontal :size="13" class="shrink-0" />
            <span class="truncate">{{ defaultSubgroups.length > 0 ? $t('schedule.defaultBtnSet', { groups: defaultSubgroups.slice(0, 2).join(', ') + (defaultSubgroups.length > 2 ? '…' : '') }) : $t('schedule.defaultBtnEmpty') }}</span>
          </button>

          <button v-if="!batchMode" type="button" class="v2-btn v2-btn-sm shrink-0" @click="enterBatchMode">
            <ListChecks :size="14" class="shrink-0" /><span>{{ $t('schedule.batchSubscribe') }}</span>
          </button>

          <button type="button" class="v2-btn v2-btn-sm w-8 px-0 shrink-0" @click="fetchSchedule(false, true)" :disabled="loading" :aria-label="$t('common.refresh')">
            <RefreshCw :size="14" :class="{ 'animate-spin': loading }" />
          </button>
        </div>
      </div>

      <ScheduleWeekdayStrip
        :selected-day-filter="selectedDayFilter" :week-order="weekOrder" :today-weekday="todayWeekday"
        :day-names="dayNames" :day-counts="dayCounts" :total-entries-count="totalEntriesCount"
        :schedule-search="scheduleSearch"
        @update:selected-day-filter="selectedDayFilter = $event"
        @update:schedule-search="scheduleSearch = $event"
      />
    </section>

    <ScheduleStatusBanners
      :loading="loading" :fallback-source-notice="fallbackSourceNotice"
      :season-notice="seasonNotice" :season-notice-detail="seasonNoticeDetail" :error="error"
      @dismiss-fallback="fallbackSourceNotice = ''" @dismiss-season="seasonNotice = ''"
      @dismiss-error="error = ''" @use-bangumi="setScheduleSource('bangumi')"
    />

    <div v-if="loading" class="grid gap-6">
      <div v-for="i in 2" :key="i" class="space-y-3">
        <div class="h-5 w-28 bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
        <div class="grid gap-4 grid-cols-2 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-7">
          <div v-for="j in 6" :key="j" class="space-y-2">
            <div class="aspect-[2/3] bg-[var(--v2-surface-2)] rounded-xl animate-pulse"></div>
            <div class="space-y-1.5 px-0.5">
              <div class="h-3 w-full bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
              <div class="h-3 w-2/3 bg-[var(--v2-surface-2)] rounded animate-pulse"></div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <ScheduleEmptyState
      v-else-if="(activeTab === 'schedule' ? filteredDays.length === 0 : Object.keys(subscribedSchedule).length === 0)"
      :has-filter="Boolean(scheduleSearch || selectedDayFilter !== 'all')"
      @goto-previous-season="gotoPreviousSeason"
      @reset-filters="scheduleSearch = ''; selectedDayFilter = 'all'"
    />

    <ScheduleGrid
      v-else
      :active-tab="activeTab" :filtered-days="filteredDays" :subscribed-schedule="subscribedSchedule"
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
      :visible="batchMode" :selected-count="selectedCount"
      :default-subgroups="defaultSubgroups" :batch-submitting="batchSubmitting"
      @cancel="exitBatchMode" @confirm="confirmBatchSubscribe"
    />

    <ScheduleSubgroupModals
      :common-subgroups="COMMON_SUBGROUPS" :default-subgroup-picker-open="defaultSubgroupPickerOpen"
      :subgroup-picker-open="subgroupPickerOpen" :subgroup-picker-item-title="subgroupPickerItem?.title"
      :current-subgroup-set="currentSubgroupSet" :custom-subgroup-input="customSubgroupInput"
      :batch-mode="batchMode" :batch-result-modal="batchResultModal" :batch-result="batchResult"
      :subgroup-prompt-mode="subgroupPromptMode" :default-subgroups="defaultSubgroups"
      :modal-subscribing="modalSubscribing"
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

<style scoped>
.no-scrollbar { -ms-overflow-style: none; scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
.line-clamp-2 { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
