<script setup lang="ts">
import { computed } from 'vue'
import { Check, Pause, Play, AlertTriangle, Trash2, User, History } from 'lucide-vue-next'
import { useSubscriptionCover, type SubscriptionCoverTarget } from '../composables/useSubscriptionCover'
import SubscriptionCardPoster from './subscription/SubscriptionCardPoster.vue'

interface Subscription extends SubscriptionCoverTarget {
  year: number
  season: number
  bangumi_id: string
  subgroup_name: string
  anime_type: string
  total_episodes: number
  current_episodes: number
  stalled_episodes: number
  enabled: boolean
  completed: boolean
  created_at: string
  updated_at: string
}

const props = defineProps<{
  sub: Subscription
  deleting?: boolean
  pending?: boolean
  batchDeleteMode?: boolean
  batchSelected?: boolean
}>()

const emit = defineEmits<{
  (e: 'click' | 'toggle' | 'delete' | 'supplement'): void
}>()

const { coverSrc, isImageLoaded, coverLoaded, coverFailed } = useSubscriptionCover(() => props.sub)

function openTitle(event: MouseEvent) {
  if (props.pending || event.defaultPrevented || event.button !== 0 ||
      event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
  event.preventDefault()
  emit('click')
}

const progress = computed(() => {
  if (props.sub.total_episodes <= 0) return null
  return Math.min(100, (props.sub.current_episodes / props.sub.total_episodes) * 100)
})

const progressBarColor = computed(() => {
  if (props.sub.completed) return 'bg-emerald-500'
  if (props.sub.stalled_episodes > 0) return 'bg-amber-500'
  return 'bg-[var(--v2-accent)]'
})
</script>

<template>
  <div
    role="button"
    :tabindex="pending ? -1 : 0"
    class="group relative flex flex-col v2-panel overflow-hidden hover:border-[var(--v2-accent)]/50 transition-all duration-200 cursor-pointer h-full shadow-sm hover:shadow-xl"
    :class="{ 'opacity-75 grayscale-[0.3]': !sub.enabled, 'opacity-40 pointer-events-none': pending }"
    :inert="pending"
    @click="!pending && emit('click')"
    @keydown.enter.prevent="!pending && emit('click')"
    @keydown.space.prevent="!pending && emit('click')"
  >
    <SubscriptionCardPoster
      :title-cn="sub.title_cn" :season="sub.season"
      :current-episodes="sub.current_episodes" :total-episodes="sub.total_episodes"
      :cover-src="coverSrc" :is-image-loaded="isImageLoaded"
      :progress="progress" :progress-bar-color="progressBarColor"
      :batch-delete-mode="batchDeleteMode" :batch-selected="batchSelected"
      @cover-load="coverLoaded" @cover-error="coverFailed"
    >
      <template #badges>
        <div v-if="sub.completed" class="bg-emerald-500/90 backdrop-blur-md text-white text-[10px] font-bold py-0.5 px-2 rounded-full shadow-sm flex items-center gap-1">
          <Check :size="10" /><span>{{ $t('card.completed') }}</span>
        </div>
        <div v-if="!sub.enabled" class="bg-black/75 backdrop-blur-md text-white text-[10px] font-semibold py-0.5 px-2 rounded-full border border-white/15 shadow-sm flex items-center gap-1">
          <Pause :size="10" /><span>{{ $t('card.paused') }}</span>
        </div>
        <div v-if="sub.stalled_episodes > 0" class="bg-amber-500/95 backdrop-blur-md text-zinc-950 text-[10px] font-bold py-0.5 px-2 rounded-full shadow-sm inline-flex items-center gap-1 whitespace-nowrap shrink-0">
          <AlertTriangle :size="10" /><span>{{ $t('card.stalled', { count: sub.stalled_episodes }) }}</span>
        </div>
      </template>
    </SubscriptionCardPoster>

    <div class="p-2.5 flex flex-col gap-1.5 flex-1">
      <h3 class="font-semibold text-[13px] leading-snug line-clamp-2 text-[var(--v2-ink)]" :title="sub.title_cn">
        <button
          v-if="batchDeleteMode" type="button"
          class="cursor-pointer text-left hover:text-[var(--v2-accent)] transition-colors bg-transparent border-0 p-0"
          :aria-pressed="!!batchSelected" :disabled="pending" @click.stop="emit('click')"
        >{{ sub.title_cn }}</button>
        <a
          v-else :href="pending ? undefined : `/subscriptions/${sub.id}`"
          class="hover:text-[var(--v2-accent)] transition-colors" @click.stop="openTitle"
        >{{ sub.title_cn }}</a>
      </h3>

      <div
        class="absolute top-2.5 right-2.5 flex flex-col gap-1.5 max-sm:opacity-100 max-sm:translate-x-0 sm:opacity-0 sm:translate-x-2 group-hover:opacity-100 group-hover:translate-x-0 group-focus-within:opacity-100 group-focus-within:translate-x-0 transition-all duration-200 z-10"
        @click.stop
      >
        <button
          v-if="sub.enabled && !sub.completed" type="button"
          class="w-8 h-8 sm:w-7 sm:h-7 rounded-full bg-black/75 backdrop-blur-md border border-white/15 flex items-center justify-center text-white hover:bg-[var(--v2-accent)] hover:border-[var(--v2-accent)] shadow transition-colors cursor-pointer"
          :title="$t('card.supplement')" :aria-label="$t('card.supplement')" :disabled="pending" @click="emit('supplement')"
        ><History :size="13" /></button>
        <button
          type="button"
          class="w-8 h-8 sm:w-7 sm:h-7 rounded-full bg-black/75 backdrop-blur-md border border-white/15 flex items-center justify-center text-white hover:bg-[var(--v2-accent)] hover:border-[var(--v2-accent)] shadow transition-colors cursor-pointer"
          :aria-label="$t(sub.enabled ? 'detail.actions.suspend' : 'detail.actions.resume')" :disabled="pending" @click="emit('toggle')"
        ><component :is="sub.enabled ? Pause : Play" :size="13" /></button>
        <button
          type="button"
          class="w-8 h-8 sm:w-7 sm:h-7 rounded-full bg-black/75 backdrop-blur-md border border-white/15 flex items-center justify-center text-white hover:bg-red-500 hover:border-red-500 shadow transition-colors cursor-pointer"
          :aria-label="$t('common.delete')" :disabled="deleting || pending" @click="emit('delete')"
        ><span v-if="deleting" class="loading loading-spinner loading-xs"></span><Trash2 v-else :size="13" /></button>
      </div>

      <div class="flex flex-wrap items-center gap-x-1.5 gap-y-1 min-w-0 mt-auto">
        <span class="inline-flex items-center gap-1 text-[11px] font-semibold text-[var(--v2-accent)] bg-[var(--v2-accent)]/12 px-1.5 py-0.5 rounded-md min-w-0 max-w-full">
          <User :size="10" class="shrink-0" /><span class="truncate">{{ sub.subgroup_name || $t('card.generic') }}</span>
        </span>
        <span v-if="sub.anime_type" class="text-[10px] font-mono text-[var(--v2-ink-muted)] bg-[var(--v2-surface-2)] px-1.5 py-0.5 rounded border border-[var(--v2-border)] shrink-0">{{ sub.anime_type }}</span>
        <span v-if="sub.year" class="text-[11px] text-[var(--v2-ink-subtle)] font-mono tabular-nums ml-auto shrink-0">{{ sub.year }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
:is(a, button):focus-visible { outline: 2px solid var(--v2-accent); outline-offset: -2px; }
.line-clamp-2 { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
