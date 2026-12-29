<script setup lang="ts">
import { History, Image, Pause, Play, Trash2 } from 'lucide-vue-next'

interface ListSubscription {
  id: number
  title_cn: string
  year: number
  season: number
  subgroup_name: string
  cover_url: string
  anime_type: string
  total_episodes: number
  current_episodes: number
  stalled_episodes: number
  enabled: boolean
  completed: boolean
}

defineProps<{
  items: ListSubscription[]
  batchDeleteMode: boolean
  batchDeleteSelected: Set<number>
  isPending: (id: number) => boolean
  proxyImage: (url: string | undefined) => string
  listCoverFailed: (event: Event) => void
}>()

const emit = defineEmits<{
  (e: 'toggle-select', id: number): void
  (e: 'open-detail', id: number): void
  (e: 'supplement', sub: ListSubscription): void
  (e: 'toggle-enabled', sub: ListSubscription): void
  (e: 'delete', sub: ListSubscription): void
}>()
</script>

<template>
  <div class="v2-panel overflow-hidden divide-y divide-[var(--v2-border)]">
    <div
      v-for="sub in items"
      :key="sub.id"
      role="button"
      :tabindex="isPending(sub.id) ? -1 : 0"
      :data-subscription-id="sub.id"
      class="p-3.5 sm:px-5 flex items-center justify-between gap-4 hover:bg-[var(--v2-surface-2)]/65 transition-colors cursor-pointer"
      :class="{ 'opacity-65': !sub.enabled, 'opacity-40 pointer-events-none': isPending(sub.id) }"
      @click="batchDeleteMode ? (!isPending(sub.id) && emit('toggle-select', sub.id)) : emit('open-detail', sub.id)"
      @keydown.enter.prevent="batchDeleteMode ? (!isPending(sub.id) && emit('toggle-select', sub.id)) : emit('open-detail', sub.id)"
      @keydown.space.prevent="batchDeleteMode ? (!isPending(sub.id) && emit('toggle-select', sub.id)) : emit('open-detail', sub.id)"
    >
      <div class="flex items-center gap-3.5 min-w-0 flex-1">
        <input
          v-if="batchDeleteMode && !isPending(sub.id)"
          type="checkbox"
          :checked="batchDeleteSelected.has(sub.id)"
          class="checkbox checkbox-primary checkbox-sm shrink-0"
          @click.stop
          @change="emit('toggle-select', sub.id)"
        />
        <div class="w-11 h-16 rounded-lg overflow-hidden bg-[var(--v2-surface-2)] border border-[var(--v2-border)] shrink-0 flex items-center justify-center">
          <img
            v-if="sub.cover_url"
            :src="proxyImage(sub.cover_url)"
            :alt="sub.title_cn"
            class="w-full h-full object-cover"
            loading="lazy"
            decoding="async"
            @error="listCoverFailed"
          />
          <Image v-else :size="18" class="text-[var(--v2-ink-subtle)]" />
        </div>
        <div class="min-w-0 flex-1 space-y-1">
          <div class="flex items-center gap-2 flex-wrap">
            <a
              :href="`/subscriptions/${sub.id}`"
              class="font-semibold text-sm text-[var(--v2-ink)] hover:text-[var(--v2-accent)] truncate"
              @click.stop.prevent="emit('open-detail', sub.id)"
            >
              {{ sub.title_cn }}
            </a>
            <span v-if="sub.completed" class="text-[10px] font-bold px-2 py-0.5 rounded-full bg-emerald-500/15 text-emerald-400">{{ $t('subsP10.statusCompleted') }}</span>
            <span v-else-if="!sub.enabled" class="text-[10px] font-bold px-2 py-0.5 rounded-full bg-zinc-500/20 text-[var(--v2-ink-muted)]">{{ $t('subsP10.statusPaused') }}</span>
            <span v-if="sub.stalled_episodes > 0" class="text-[10px] font-bold px-2 py-0.5 rounded-full bg-amber-500/15 text-amber-400 whitespace-nowrap shrink-0">{{ $t('subsP10.statusStalledCount', { count: sub.stalled_episodes }) }}</span>
          </div>
          <div class="flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] flex-wrap">
            <span class="font-medium text-[var(--v2-accent)]">{{ sub.subgroup_name || $t('card.generic') }}</span>
            <span>•</span>
            <span class="font-mono">S{{ sub.season || 1 }}</span>
            <span v-if="sub.year">•</span>
            <span v-if="sub.year" class="font-mono">{{ sub.year }}</span>
            <span v-if="sub.anime_type" class="v2-pill text-[10px] h-5">{{ sub.anime_type }}</span>
          </div>
        </div>
      </div>

      <div class="flex items-center gap-4 shrink-0" @click.stop>
        <div class="hidden sm:block w-32 space-y-1">
          <div class="flex items-center justify-between text-[11px] font-mono tabular-nums text-[var(--v2-ink-muted)]">
            <span>{{ sub.current_episodes }} / {{ sub.total_episodes || '?' }}</span>
            <span v-if="sub.total_episodes > 0">{{ Math.round(Math.min(100, (sub.current_episodes / sub.total_episodes) * 100)) }}%</span>
          </div>
          <div class="h-1.5 w-full bg-[var(--v2-surface-3)] rounded-full overflow-hidden">
            <div
              class="h-full rounded-full transition-all"
              :class="sub.completed ? 'bg-emerald-500' : 'bg-[var(--v2-accent)]'"
              :style="{ width: `${sub.total_episodes > 0 ? Math.min(100, (sub.current_episodes / sub.total_episodes) * 100) : 0}%` }"
            ></div>
          </div>
        </div>

        <div class="flex items-center gap-1.5">
          <button type="button" class="v2-btn v2-btn-sm w-8 px-0" :title="$t('card.supplement')" :aria-label="$t('card.supplement')" @click="emit('supplement', sub)">
            <History :size="13" />
          </button>
          <button type="button" class="v2-btn v2-btn-sm w-8 px-0" :title="$t(sub.enabled ? 'detail.actions.suspend' : 'detail.actions.resume')" :aria-label="$t(sub.enabled ? 'detail.actions.suspend' : 'detail.actions.resume')" @click="emit('toggle-enabled', sub)">
            <component :is="sub.enabled ? Pause : Play" :size="13" />
          </button>
          <button type="button" class="v2-btn v2-btn-sm w-8 px-0 hover:text-red-400 hover:border-red-500/40" :title="$t('common.delete')" :aria-label="$t('common.delete')" @click="emit('delete', sub)">
            <Trash2 :size="13" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
