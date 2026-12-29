<script setup lang="ts">
import { Check, Image } from 'lucide-vue-next'

defineProps<{
  titleCn: string
  season: number
  currentEpisodes: number
  totalEpisodes: number
  coverSrc: string
  isImageLoaded: boolean
  progress: number | null
  progressBarColor: string
  batchDeleteMode?: boolean
  batchSelected?: boolean
}>()

const emit = defineEmits<{
  (e: 'cover-load' | 'cover-error', event: Event): void
}>()
</script>

<template>
  <div class="relative aspect-[2/3] overflow-hidden bg-[var(--v2-surface-2)]">
    <div v-if="coverSrc && !isImageLoaded" class="absolute inset-0 [content-visibility:auto]" aria-hidden="true">
      <div class="skeleton h-full w-full rounded-none"></div>
    </div>

    <img
      v-if="coverSrc"
      :src="coverSrc"
      :alt="titleCn"
      class="w-full h-full object-cover transition-transform duration-500 group-hover:scale-[1.04]"
      :class="{ 'opacity-0': !isImageLoaded, 'opacity-100': isImageLoaded }"
      @load="emit('cover-load', $event)"
      @error="emit('cover-error', $event)"
      loading="lazy"
      decoding="async"
    />
    <div
      v-else
      class="w-full h-full flex flex-col items-center justify-center gap-2 text-[var(--v2-ink-subtle)] px-3 text-center"
      style="background: radial-gradient(circle at 30% 20%, color-mix(in srgb, var(--v2-accent) 18%, transparent), transparent 65%), var(--v2-surface-2);"
    >
      <Image :size="28" class="opacity-65" />
      <span class="text-[11px] font-medium line-clamp-2 opacity-75">{{ titleCn }}</span>
    </div>

    <div class="absolute top-2.5 left-2.5 flex flex-col gap-1 z-10">
      <slot name="badges" />
    </div>

    <div
      v-if="batchDeleteMode"
      class="absolute inset-0 z-20 pointer-events-none transition-colors"
      :class="batchSelected ? 'ring-2 ring-inset ring-red-500 bg-red-500/20' : ''"
    >
      <div v-if="batchSelected" class="absolute top-2.5 right-2.5 bg-red-500 text-white rounded-full p-1 shadow">
        <Check :size="12" />
      </div>
    </div>

    <div class="absolute bottom-0 inset-x-0 px-3 pb-2.5 pt-12 bg-gradient-to-t from-black/90 via-black/45 to-transparent">
      <div class="flex items-baseline justify-between gap-2 mb-1.5">
        <span class="text-[11px] font-mono font-bold text-white tabular-nums leading-none">
          S{{ season || 1 }} · {{ currentEpisodes }}<span class="text-white/55 font-normal">/{{ totalEpisodes || '?' }}</span>
        </span>
        <span v-if="progress !== null" class="text-[10px] text-white/85 font-mono tabular-nums leading-none">
          {{ Math.round(progress) }}%
        </span>
      </div>
      <div v-if="progress !== null" class="h-1 w-full bg-white/20 rounded-full overflow-hidden">
        <div
          class="h-full rounded-full transition-all duration-500"
          :class="progressBarColor"
          :style="{ width: `${progress}%` }"
        ></div>
      </div>
    </div>
  </div>
</template>
