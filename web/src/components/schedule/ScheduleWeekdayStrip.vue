<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Search } from 'lucide-vue-next'

const props = defineProps<{
  selectedDayFilter: number | 'all'
  weekOrder: number[]
  todayWeekday: number
  dayNames: Record<number, string>
  dayCounts: Record<number, number>
  totalEntriesCount: number
  scheduleSearch: string
}>()

const emit = defineEmits<{
  (e: 'update:selectedDayFilter', value: number | 'all'): void
  (e: 'update:scheduleSearch', value: string): void
}>()

const stripScrollRef = ref<HTMLElement | null>(null)
const canScrollLeft = ref(false)
const canScrollRight = ref(false)
let stripResizeObserver: ResizeObserver | null = null

function updateScrollHints() {
  const el = stripScrollRef.value
  if (!el) return
  canScrollLeft.value = el.scrollLeft > 2
  canScrollRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 2
}

watch(
  () => [props.totalEntriesCount, props.weekOrder.length],
  () => requestAnimationFrame(updateScrollHints)
)

onMounted(() => {
  updateScrollHints()
  if (typeof ResizeObserver !== 'undefined' && stripScrollRef.value) {
    stripResizeObserver = new ResizeObserver(updateScrollHints)
    stripResizeObserver.observe(stripScrollRef.value)
  }
})

onBeforeUnmount(() => {
  stripResizeObserver?.disconnect()
  stripResizeObserver = null
})
</script>

<template>
  <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-2 sm:gap-3 pt-2.5 sm:pt-3 border-t border-[var(--v2-border)] min-w-0">
    <div class="relative flex-1 min-w-0 max-w-full">
      <div
        ref="stripScrollRef"
        class="flex items-center gap-1.5 overflow-x-auto scroll-smooth flex-nowrap no-scrollbar overscroll-x-contain touch-pan-x pb-0.5 max-w-full min-w-0"
        @scroll.passive="updateScrollHints"
      >
        <button
          type="button"
          @click="emit('update:selectedDayFilter', 'all')"
          class="h-8 px-3 rounded-full text-xs font-semibold border whitespace-nowrap shrink-0 flex items-center gap-1.5 transition-all cursor-pointer"
          :class="selectedDayFilter === 'all'
            ? 'bg-[var(--v2-accent)] text-white border-[var(--v2-accent)]'
            : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)] hover:text-[var(--v2-ink)]'"
        >
          <span>{{ $t('schedule.allWeek') }}</span>
          <span class="font-mono tabular-nums text-[10px] opacity-80">{{ totalEntriesCount }}</span>
        </button>

        <button
          v-for="d in weekOrder"
          :key="d"
          type="button"
          @click="emit('update:selectedDayFilter', d)"
          class="h-8 px-3 rounded-full text-xs font-semibold border whitespace-nowrap shrink-0 flex items-center gap-1.5 transition-all cursor-pointer"
          :class="selectedDayFilter === d
            ? 'bg-[var(--v2-accent)] text-white border-[var(--v2-accent)]'
            : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)] hover:text-[var(--v2-ink)]'"
        >
          <span
            v-if="d === todayWeekday"
            class="w-1.5 h-1.5 rounded-full shrink-0"
            :class="selectedDayFilter === d ? 'bg-white' : 'bg-[var(--v2-accent)]'"
            title="Today"
          ></span>
          <span>{{ dayNames[d] }}</span>
          <span class="font-mono tabular-nums text-[10px] opacity-75">{{ dayCounts[d] || 0 }}</span>
        </button>
      </div>

      <div
        v-show="canScrollLeft"
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 left-0 w-6 bg-gradient-to-r from-[var(--v2-surface)] to-transparent"
      ></div>
      <div
        v-show="canScrollRight"
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 right-0 w-6 bg-gradient-to-l from-[var(--v2-surface)] to-transparent"
      ></div>
    </div>

    <div class="relative w-full lg:w-64 shrink-0">
      <Search :size="13" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
      <input
        :value="scheduleSearch"
        type="text"
        :placeholder="$t('schedule.filterPlaceholder')"
        class="v2-input pl-8 h-8 text-xs w-full"
        @input="emit('update:scheduleSearch', ($event.target as HTMLInputElement).value)"
      />
    </div>
  </div>
</template>

<style scoped>
.no-scrollbar {
  -ms-overflow-style: none;
  scrollbar-width: none;
}
.no-scrollbar::-webkit-scrollbar {
  display: none;
}
</style>
