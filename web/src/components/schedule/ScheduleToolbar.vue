<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Antenna, Calendar, ChevronDown, LayoutGrid, ListChecks, RefreshCw, SlidersHorizontal, Sparkles, WifiOff } from 'lucide-vue-next'

const props = defineProps<{
  isOfflineMode: boolean
  scheduleSource: 'bangumi' | 'mikan' | 'yuc'
  isYucPluginEnabled: boolean
  activeTab: 'schedule' | 'mysub'
  selectedYear: number
  selectedSeason: number
  years: number[]
  seasons: Array<{ value: number; label: string }>
  subscribedCount: number
  batchMode: boolean
  defaultSubgroups: string[]
  loading: boolean
}>()

const emit = defineEmits<{
  (e: 'set-source', source: 'bangumi' | 'mikan' | 'yuc'): void
  (e: 'update:selectedYear', year: number): void
  (e: 'update:selectedSeason', season: number): void
  (e: 'season-change'): void
  (e: 'update:activeTab', tab: 'schedule' | 'mysub'): void
  (e: 'open-default-subgroups'): void
  (e: 'enter-batch-mode'): void
  (e: 'refresh'): void
}>()

const mobileControlsOpen = ref(false)
const controlsPanelId = 'schedule-secondary-controls'
const sourceScrollRef = ref<HTMLElement | null>(null)
const sourceFadeLeft = ref(false)
const sourceFadeRight = ref(false)
let sourceResizeObserver: ResizeObserver | null = null

const activeSeasonLabel = computed(() =>
  props.seasons.find((s) => s.value === props.selectedSeason)?.label || ''
)

function updateSourceFades() {
  const el = sourceScrollRef.value
  if (!el) return
  sourceFadeLeft.value = el.scrollLeft > 2
  sourceFadeRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 2
}

watch(() => props.isYucPluginEnabled, () => {
  requestAnimationFrame(updateSourceFades)
})

onMounted(() => {
  updateSourceFades()
  if (typeof ResizeObserver !== 'undefined' && sourceScrollRef.value) {
    sourceResizeObserver = new ResizeObserver(updateSourceFades)
    sourceResizeObserver.observe(sourceScrollRef.value)
  }
})

onBeforeUnmount(() => {
  sourceResizeObserver?.disconnect()
  sourceResizeObserver = null
})
</script>

<template>
  <div class="space-y-2.5 sm:space-y-3.5 min-w-0">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2 sm:gap-3 min-w-0">
      <div class="flex items-center justify-between gap-2 min-w-0 w-full">
        <div class="min-w-0">
          <div class="flex items-center gap-2 flex-wrap min-w-0">
            <h1 class="text-base sm:text-xl font-bold tracking-tight text-[var(--v2-ink)] whitespace-nowrap">{{ $t('schedule.title') }}</h1>
            <span v-if="isOfflineMode" class="v2-pill text-amber-400 border-amber-500/30 bg-amber-500/10 shrink-0">
              <WifiOff :size="11" /><span>{{ $t('schedule.offlineMode') }}</span>
            </span>
          </div>
          <p class="hidden sm:block text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('schedule.subtitle') }}</p>
        </div>

        <div class="sm:hidden shrink-0 max-w-[60%]">
          <button
            type="button"
            class="inline-flex items-center justify-center gap-1.5 h-8 px-2.5 rounded-lg border text-xs font-semibold max-w-full transition-colors cursor-pointer whitespace-nowrap"
            :class="mobileControlsOpen
              ? 'border-[var(--v2-accent)]/50 bg-[var(--v2-accent)]/10 text-[var(--v2-accent)]'
              : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)] text-[var(--v2-ink)] hover:border-[var(--v2-border-strong)]'"
            :aria-expanded="mobileControlsOpen"
            :aria-controls="controlsPanelId"
            :aria-label="$t('common.actions')"
            @click="mobileControlsOpen = !mobileControlsOpen"
          >
            <SlidersHorizontal :size="13" class="shrink-0" />
            <span v-if="activeTab === 'schedule' && activeSeasonLabel" class="truncate font-medium">
              <span class="font-mono tabular-nums">{{ selectedYear }}</span> / {{ activeSeasonLabel }}
            </span>
            <span v-else class="truncate font-medium">{{ $t('common.actions') }}</span>
            <span
              v-if="defaultSubgroups.length > 0"
              class="inline-flex items-center justify-center min-w-[16px] h-4 px-1 rounded-full bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] text-[10px] font-mono tabular-nums font-bold shrink-0"
              :title="defaultSubgroups.join(', ')"
            >
              {{ defaultSubgroups.length }}
            </span>
            <ChevronDown
              :size="13"
              class="shrink-0 opacity-75 transition-transform duration-150"
              :class="{ 'rotate-180': mobileControlsOpen }"
            />
          </button>
        </div>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2 min-w-0">
      <div class="relative max-w-full min-w-0 rounded-lg overflow-hidden">
        <div
          ref="sourceScrollRef"
          class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-xs max-w-full min-w-0 overflow-x-auto scroll-smooth overscroll-x-contain touch-pan-x no-scrollbar"
          @scroll.passive="updateSourceFades"
        >
          <button type="button" @click="emit('set-source', 'bangumi')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer shrink-0 whitespace-nowrap" :class="scheduleSource === 'bangumi' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
            <Calendar :size="12" /><span>{{ $t('schedule.sourceBangumi') }}</span>
          </button>
          <button type="button" @click="emit('set-source', 'mikan')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer shrink-0 whitespace-nowrap" :class="scheduleSource === 'mikan' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
            <Sparkles :size="12" /><span>{{ $t('schedule.sourceMikan') }}</span>
          </button>
          <button v-if="isYucPluginEnabled" type="button" @click="emit('set-source', 'yuc')" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 transition-colors cursor-pointer shrink-0 whitespace-nowrap" :class="scheduleSource === 'yuc' ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'">
            <Antenna :size="12" /><span>{{ $t('schedule.sourceYuc') }}</span>
          </button>
        </div>
        <div
          v-show="sourceFadeLeft"
          aria-hidden="true"
          class="pointer-events-none absolute inset-y-px left-px w-5 rounded-l-lg bg-gradient-to-r from-[var(--v2-surface-2)] to-transparent"
        ></div>
        <div
          v-show="sourceFadeRight"
          aria-hidden="true"
          class="pointer-events-none absolute inset-y-px right-px w-5 rounded-r-lg bg-gradient-to-l from-[var(--v2-surface-2)] to-transparent"
        ></div>
      </div>

      <div class="inline-flex items-center p-0.5 rounded-lg bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-xs max-w-full min-w-0 overflow-x-auto scroll-smooth overscroll-x-contain touch-pan-x no-scrollbar">
        <button type="button" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 cursor-pointer shrink-0 whitespace-nowrap" :class="activeTab === 'schedule' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)]' : 'text-[var(--v2-ink-muted)]'" @click="emit('update:activeTab', 'schedule')">
          <Antenna :size="12" /><span>{{ $t('schedule.tabs.all') }}</span>
        </button>
        <button type="button" class="h-7 px-2.5 rounded-md font-semibold flex items-center gap-1 cursor-pointer shrink-0 whitespace-nowrap" :class="activeTab === 'mysub' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)]' : 'text-[var(--v2-ink-muted)]'" @click="emit('update:activeTab', 'mysub')">
          <LayoutGrid :size="12" /><span>{{ $t('schedule.tabs.mine') }}</span>
          <span v-if="subscribedCount > 0" class="font-mono tabular-nums text-[10px] text-[var(--v2-accent)]">({{ subscribedCount }})</span>
        </button>
      </div>

      <div
        :id="controlsPanelId"
        :class="mobileControlsOpen
          ? 'flex flex-wrap items-center gap-2 w-full p-2 rounded-xl bg-[var(--v2-surface-2)]/55 border border-[var(--v2-border)] sm:w-auto sm:p-0 sm:bg-transparent sm:border-0 sm:rounded-none'
          : 'hidden sm:flex sm:flex-wrap sm:items-center sm:gap-2'"
      >
        <div v-if="activeTab === 'schedule'" class="flex items-center gap-1 bg-[var(--v2-surface-2)] border border-[var(--v2-border)] rounded-lg px-1.5 h-8 shrink-0">
          <select
            :value="selectedYear"
            @change="emit('update:selectedYear', Number(($event.target as HTMLSelectElement).value)); emit('season-change')"
            class="bg-transparent text-xs font-semibold tabular-nums outline-none cursor-pointer"
          >
            <option v-for="y in years" :key="y" :value="y">{{ y }}</option>
          </select>
          <span class="text-[var(--v2-border-strong)]">/</span>
          <select
            :value="selectedSeason"
            @change="emit('update:selectedSeason', Number(($event.target as HTMLSelectElement).value)); emit('season-change')"
            class="bg-transparent text-xs font-semibold outline-none cursor-pointer"
          >
            <option v-for="s in seasons" :key="s.value" :value="s.value">{{ s.label }}</option>
          </select>
        </div>

        <button v-if="!batchMode" type="button" class="v2-btn v2-btn-sm max-w-full min-w-0" @click="emit('open-default-subgroups')" :title="$t('schedule.defaultBtnTooltip')">
          <SlidersHorizontal :size="13" class="shrink-0" />
          <span class="truncate">{{ defaultSubgroups.length > 0 ? $t('schedule.defaultBtnSet', { groups: defaultSubgroups.slice(0, 2).join(', ') + (defaultSubgroups.length > 2 ? '…' : '') }) : $t('schedule.defaultBtnEmpty') }}</span>
        </button>

        <button v-if="!batchMode" type="button" class="v2-btn v2-btn-sm shrink-0" @click="emit('enter-batch-mode')">
          <ListChecks :size="14" class="shrink-0" /><span>{{ $t('schedule.batchSubscribe') }}</span>
        </button>

        <button type="button" class="v2-btn v2-btn-sm w-8 px-0 shrink-0 ml-auto sm:ml-0" @click="emit('refresh')" :disabled="loading" :aria-label="$t('common.refresh')">
          <RefreshCw :size="14" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.no-scrollbar { -ms-overflow-style: none; scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
</style>
