<script setup lang="ts">
import ScheduleSkeleton from './ScheduleSkeleton.vue'
import ScheduleEmptyState from './ScheduleEmptyState.vue'
import ScheduleGrid from './ScheduleGrid.vue'
import type { ScheduleTorrentItem } from '../../composables/useScheduleData'

defineProps<{
  loading: boolean
  activeTab: 'schedule' | 'mysub'
  filteredDays: { day_of_week: number; label: string; items: ScheduleTorrentItem[] }[]
  subscribedSchedule: Record<string, ScheduleTorrentItem[]>
  todayWeekday: number
  batchMode: boolean
  hasFilter: boolean
  scheduleSource: string
  showSourceBadge?: boolean
  isSelected: (item: ScheduleTorrentItem) => boolean
  isItemSubscribed: (item: ScheduleTorrentItem) => boolean
  getItemCover: (item: ScheduleTorrentItem) => string
  getItemStats: (item: ScheduleTorrentItem) => { downloaded: number; total: number } | null
  handleCoverError: (item: ScheduleTorrentItem, e: Event) => void
}>()

const emit = defineEmits<{
  (e: 'goto-previous-season'): void
  (e: 'reset-filters'): void
  (e: 'item-click', item: ScheduleTorrentItem): void
}>()
</script>

<template>
  <ScheduleSkeleton v-if="loading" />
  <ScheduleEmptyState
    v-else-if="(activeTab === 'schedule' ? filteredDays.length === 0 : Object.keys(subscribedSchedule).length === 0)"
    :has-filter="hasFilter"
    @goto-previous-season="emit('goto-previous-season')"
    @reset-filters="emit('reset-filters')"
  />
  <ScheduleGrid
    v-else
    :active-tab="activeTab"
    :filtered-days="filteredDays"
    :subscribed-schedule="subscribedSchedule"
    :today-weekday="todayWeekday"
    :batch-mode="batchMode"
    :show-source-badge="showSourceBadge"
    :is-selected="isSelected"
    :is-item-subscribed="isItemSubscribed"
    :get-item-cover="getItemCover"
    :get-item-stats="getItemStats"
    :handle-cover-error="handleCoverError"
    @item-click="(item) => emit('item-click', item)"
  />

  <div class="text-center py-4">
    <p class="text-xs text-[var(--v2-ink-subtle)]">
      {{ scheduleSource === 'bangumi' ? $t('schedule.creditBangumi') : (scheduleSource === 'yuc' ? $t('schedule.credit') : $t('schedule.creditMikan')) }}
    </p>
  </div>
</template>
