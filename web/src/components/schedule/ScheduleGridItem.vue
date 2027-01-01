<script setup lang="ts">
import { Check, Image } from 'lucide-vue-next'

export interface ScheduleCardItem {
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

defineProps<{
  item: ScheduleCardItem
  variant: 'schedule' | 'mysub'
  batchMode?: boolean
  showSourceBadge?: boolean
  selected?: boolean
  subscribed?: boolean
  cover: string
  stats: { downloaded: number; total: number } | null
}>()

const emit = defineEmits<{
  (e: 'select', item: ScheduleCardItem): void
  (e: 'cover-error', item: ScheduleCardItem, event: Event): void
}>()
</script>

<template>
  <div
    role="button"
    tabindex="0"
    class="group relative v2-panel overflow-hidden transition-all duration-200 cursor-pointer flex flex-col"
    :class="variant === 'mysub' ? 'hover:border-emerald-500/50' : 'hover:border-[var(--v2-accent)]/50'"
    @click.stop="emit('select', item)"
    @keydown.enter.prevent="emit('select', item)"
    @keydown.space.prevent="emit('select', item)"
  >
    <div class="relative aspect-[2/3] w-full overflow-hidden bg-[var(--v2-surface-2)]">
      <div
        v-if="variant === 'schedule' && batchMode"
        class="absolute top-2.5 left-2.5 z-20 w-6 h-6 rounded-full flex items-center justify-center pointer-events-none"
        :class="selected ? 'bg-[var(--v2-accent)] text-white shadow' : 'bg-black/60 border border-white/30'"
      >
        <Check v-if="selected" :size="13" />
      </div>
      <span
        v-else-if="item.source && (showSourceBadge || item.source === 'Yuc')"
        data-testid="schedule-card-source-badge"
        class="absolute top-2 left-2 z-20 max-w-[calc(100%-3.75rem)] truncate px-1.5 py-0.5 rounded-md bg-black/70 backdrop-blur-xs text-[10px] font-semibold text-white/95 border border-white/15 pointer-events-none"
      >
        {{ item.source }}
      </span>

      <div class="absolute inset-0 flex items-center justify-center text-[var(--v2-ink-subtle)]/40 pointer-events-none">
        <Image :size="28" />
      </div>

      <img
        v-if="cover"
        :src="cover"
        :alt="item.title"
        class="relative z-10 w-full h-full object-cover transition-transform duration-500 group-hover:scale-105"
        loading="lazy"
        decoding="async"
        referrerpolicy="no-referrer"
        @error="(e: Event) => emit('cover-error', item, e)"
      />

      <div class="absolute inset-0 z-10 bg-gradient-to-t from-black/90 via-black/25 to-transparent"></div>

      <div v-if="variant === 'mysub' || subscribed" class="absolute top-2.5 right-2.5 z-20 flex items-center gap-1">
        <span v-if="stats" class="px-1.5 py-0.5 rounded bg-black/75 font-mono tabular-nums text-[10px] font-bold text-white">
          {{ stats.downloaded }}<span v-if="stats.total">/{{ stats.total }}</span>
        </span>
        <div
          class="w-6 h-6 rounded-full flex items-center justify-center text-white shadow"
          :class="variant === 'mysub' ? 'bg-emerald-500' : 'bg-[var(--v2-accent)]'"
        >
          <Check :size="13" />
        </div>
      </div>

      <div class="absolute bottom-0 inset-x-0 p-3 z-20">
        <p
          class="text-xs font-semibold leading-snug text-white line-clamp-2"
          :class="variant === 'schedule' ? 'group-hover:text-[var(--v2-accent-hover)] transition-colors' : ''"
        >
          {{ item.title }}
        </p>
      </div>
    </div>
  </div>
</template>
