<script setup lang="ts">
import { Check, Image } from 'lucide-vue-next'

interface ScheduleItem {
  title: string
  url: string
  source: string
  bangumi_id: string
  info_hash: string
  cover_url: string
  aired_time?: string
  aired_date?: string
  total_episodes?: number
  is_finished?: boolean
}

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
          <span class="text-xs font-mono text-[var(--v2-ink-subtle)]">{{ day.items.length }} {{ $t('schedule.entriesUnit') }}</span>
        </div>

        <div class="grid gap-3.5 sm:gap-4 grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-7">
          <div
            v-for="item in day.items"
            :key="item.title"
            role="button"
            tabindex="0"
            class="group relative v2-panel overflow-hidden hover:border-[var(--v2-accent)]/50 transition-all duration-200 cursor-pointer flex flex-col"
            @click.stop="emit('item-click', item)"
            @keydown.enter.prevent="emit('item-click', item)"
            @keydown.space.prevent="emit('item-click', item)"
          >
            <div class="relative aspect-[2/3] w-full overflow-hidden bg-[var(--v2-surface-2)]">
              <div
                v-if="batchMode"
                class="absolute top-2.5 left-2.5 z-20 w-6 h-6 rounded-full flex items-center justify-center pointer-events-none"
                :class="isSelected(item) ? 'bg-[var(--v2-accent)] text-white shadow' : 'bg-black/60 border border-white/30'"
              >
                <Check v-if="isSelected(item)" :size="13" />
              </div>

              <div class="absolute inset-0 flex items-center justify-center text-[var(--v2-ink-subtle)]/40 pointer-events-none">
                <Image :size="28" />
              </div>

              <img
                v-if="getItemCover(item)"
                :src="getItemCover(item)"
                :alt="item.title"
                class="relative z-10 w-full h-full object-cover transition-transform duration-500 group-hover:scale-105"
                loading="lazy"
                decoding="async"
                referrerpolicy="no-referrer"
                @error="(e: Event) => handleCoverError(item, e)"
              />

              <div class="absolute inset-0 z-10 bg-gradient-to-t from-black/90 via-black/25 to-transparent"></div>

              <div v-if="isItemSubscribed(item)" class="absolute top-2.5 right-2.5 z-20 flex items-center gap-1">
                <span v-if="getItemStats(item)" class="px-1.5 py-0.5 rounded bg-black/75 font-mono text-[10px] font-bold text-white">
                  {{ getItemStats(item)?.downloaded }}<span v-if="getItemStats(item)?.total">/{{ getItemStats(item)?.total }}</span>
                </span>
                <div class="w-6 h-6 rounded-full bg-[var(--v2-accent)] flex items-center justify-center text-white shadow">
                  <Check :size="13" />
                </div>
              </div>

              <div class="absolute bottom-0 inset-x-0 p-3 z-20">
                <p class="text-xs font-semibold leading-snug text-white line-clamp-2 group-hover:text-[var(--v2-accent-hover)] transition-colors">
                  {{ item.title }}
                </p>
              </div>
            </div>
          </div>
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
          <div
            v-for="item in items"
            :key="item.title"
            role="button"
            tabindex="0"
            class="group relative v2-panel overflow-hidden hover:border-emerald-500/50 transition-all duration-200 cursor-pointer flex flex-col"
            @click.stop="emit('item-click', item)"
            @keydown.enter.prevent="emit('item-click', item)"
            @keydown.space.prevent="emit('item-click', item)"
          >
            <div class="relative aspect-[2/3] w-full overflow-hidden bg-[var(--v2-surface-2)]">
              <div class="absolute inset-0 flex items-center justify-center text-[var(--v2-ink-subtle)]/40 pointer-events-none">
                <Image :size="28" />
              </div>
              <img
                v-if="getItemCover(item)"
                :src="getItemCover(item)"
                :alt="item.title"
                class="relative z-10 w-full h-full object-cover transition-transform duration-500 group-hover:scale-105"
                loading="lazy"
                decoding="async"
                referrerpolicy="no-referrer"
                @error="(e: Event) => handleCoverError(item, e)"
              />
              <div class="absolute inset-0 z-10 bg-gradient-to-t from-black/90 via-black/25 to-transparent"></div>
              <div class="absolute top-2.5 right-2.5 z-20 flex items-center gap-1">
                <span v-if="getItemStats(item)" class="px-1.5 py-0.5 rounded bg-black/75 font-mono text-[10px] font-bold text-white">
                  {{ getItemStats(item)?.downloaded }}<span v-if="getItemStats(item)?.total">/{{ getItemStats(item)?.total }}</span>
                </span>
                <div class="w-6 h-6 rounded-full bg-emerald-500 flex items-center justify-center text-white shadow">
                  <Check :size="13" />
                </div>
              </div>
              <div class="absolute bottom-0 inset-x-0 p-3 z-20">
                <p class="text-xs font-semibold leading-snug text-white line-clamp-2">{{ item.title }}</p>
              </div>
            </div>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
