<script setup lang="ts">
import { RotateCcw } from 'lucide-vue-next'

interface DeletedSubscriptionItem {
  id: number
  title_cn: string
  cover_url?: string
  subgroup_name?: string
  season: number
  total_episodes?: number
}

defineProps<{
  items: DeletedSubscriptionItem[]
  proxyImage: (url: string) => string
}>()

const emit = defineEmits<{
  (e: 'restore', ids: number[]): void
}>()
</script>

<template>
  <!-- 回收站视图 -->
  <div class="space-y-4">
    <div class="v2-panel p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="min-w-0">
        <h3 class="font-bold text-sm text-[var(--v2-ink)]">{{ $t('subs.recycle.title') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('subs.recycle.desc') }}</p>
      </div>
      <button
        v-if="items.length > 0"
        type="button"
        class="v2-btn v2-btn-primary v2-btn-sm shrink-0 w-full sm:w-auto justify-center"
        @click="emit('restore', items.map(s => s.id))"
      >
        <RotateCcw :size="13" />
        <span>{{ $t('subs.recycle.batchRestore') }} ({{ items.length }})</span>
      </button>
    </div>

    <div class="grid gap-3 grid-cols-1 md:grid-cols-2 lg:grid-cols-3">
      <div
        v-for="sub in items"
        :key="sub.id"
        class="v2-panel p-4 flex items-center justify-between gap-4 hover:border-[var(--v2-accent)]/40 transition-colors"
      >
        <div class="flex items-center gap-3 min-w-0">
          <img
            v-if="sub.cover_url"
            :src="proxyImage(sub.cover_url)"
            class="w-12 h-16 object-cover rounded-lg shrink-0 bg-[var(--v2-surface-2)]"
          />
          <div v-else class="w-12 h-16 bg-[var(--v2-surface-2)] rounded-lg shrink-0 flex items-center justify-center font-mono font-bold text-xs text-[var(--v2-ink-subtle)]">
            S{{ sub.season }}
          </div>
          <div class="min-w-0 space-y-1">
            <h4 class="font-semibold text-sm truncate text-[var(--v2-ink)]" :title="sub.title_cn">{{ sub.title_cn }}</h4>
            <p class="text-xs text-[var(--v2-ink-muted)] truncate">
              {{ sub.subgroup_name || $t('subsP10.subgroupGeneral') }} · S{{ sub.season }} · {{ sub.total_episodes ? $t('subsP10.episodesCount', { count: sub.total_episodes }) : $t('subsP10.airingShort') }}
            </p>
          </div>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="emit('restore', [sub.id])">
          <RotateCcw :size="13" />
          <span>{{ $t('subs.recycle.restore') }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
