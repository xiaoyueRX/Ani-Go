<script setup lang="ts">
import ScheduleGridItem, { type ScheduleCardItem } from './ScheduleGridItem.vue'

type ScheduleItem = ScheduleCardItem

interface ScheduleDay {
  day_of_week: number
  label: string
  items: ScheduleItem[]
}

defineProps<{
  activeTab: 'schedule' | 'mysub'
  filteredDays: ScheduleDay[]
  subscribedSchedule: Record<string, ScheduleItem[]>
  todayWeekday: number
  batchMode: boolean
  showSourceBadge?: boolean
  isSelected: (item: ScheduleItem) => boolean
  isItemSubscribed: (item: ScheduleItem) => boolean
  getItemCover: (item: ScheduleItem) => string
  getItemStats: (item: ScheduleItem) => { downloaded: number; total: number } | null
  handleCoverError: (item: ScheduleItem, e: Event) => void
}>()

const emit = defineEmits<{
  (e: 'item-click', item: ScheduleItem): void
}>()
</script>

<template>
  <div class="space-y-9">
    <template v-if="activeTab === 'schedule'">
      <div v-for="day in filteredDays" :key="day.day_of_week + day.label" class="space-y-3.5">
        <div class="flex items-center justify-between border-b border-[var(--v2-border)] pb-2">
          <div class="flex items-center gap-2.5">
            <span
              class="w-1.5 h-5 rounded-full"
              :class="day.day_of_week === todayWeekday ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-border-strong)]'"
            ></span>
            <h2 class="text-base sm:text-lg font-bold tracking-tight text-[var(--v2-ink)]">{{ day.label }}</h2>
            <span v-if="day.day_of_week === todayWeekday" class="px-2 py-0.5 rounded-full bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] text-[10px] font-bold">
              {{ $t('schedule.todayBadge') }}
            </span>
          </div>
          <span class="text-xs text-[var(--v2-ink-subtle)]"><span class="font-mono tabular-nums">{{ day.items.length }}</span> {{ $t('schedule.entriesUnit') }}</span>
        </div>

        <div class="grid gap-3.5 sm:gap-4 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7">
          <ScheduleGridItem
            v-for="item in day.items"
            :key="item.title"
            :item="item"
            :variant="'schedule'"
            :batch-mode="batchMode"
            :show-source-badge="showSourceBadge"
            :selected="isSelected(item)"
            :subscribed="isItemSubscribed(item)"
            :cover="getItemCover(item)"
            :stats="getItemStats(item)"
            @select="emit('item-click', $event)"
            @cover-error="handleCoverError"
          />
        </div>
      </div>
    </template>

    <template v-else>
      <div v-for="(items, label) in subscribedSchedule" :key="label" class="space-y-3.5">
        <div class="flex items-center gap-2.5 border-b border-[var(--v2-border)] pb-2">
          <span class="w-1.5 h-5 rounded-full bg-emerald-500"></span>
          <h2 class="text-base sm:text-lg font-bold tracking-tight text-[var(--v2-ink)]">{{ label }}</h2>
        </div>

        <div class="grid gap-3.5 sm:gap-4 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7">
          <ScheduleGridItem
            v-for="item in items"
            :key="item.title"
            :item="item"
            variant="mysub"
            :cover="getItemCover(item)"
            :stats="getItemStats(item)"
            @select="emit('item-click', $event)"
            @cover-error="handleCoverError"
          />
        </div>
      </div>
    </template>
  </div>
</template>
