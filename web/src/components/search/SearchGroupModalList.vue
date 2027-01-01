<script setup lang="ts">
import { Loader2, User } from 'lucide-vue-next'
import type { SearchSubgroupInfo } from './SearchGroupModal.vue'

defineProps<{
  groupLoading: boolean
  groupError: string
  groupSubmitting: boolean
  subgroups: SearchSubgroupInfo[]
  filteredSubgroups: SearchSubgroupInfo[]
  selectedModalSubgroups: Set<string>
  highlightSearchGroups: boolean
  isDefaultSubgroup: (name: string) => boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'subscribe-empty'): void
  (e: 'toggle-subgroup', name: string): void
}>()
</script>

<template>
  <div v-if="groupLoading" class="flex flex-col items-center justify-center py-10 gap-2">
    <Loader2 :size="22" class="animate-spin text-[var(--v2-accent)]" />
    <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('search.modal.fetching') }}</p>
  </div>

  <div v-else-if="groupError" role="alert" data-testid="search-groups-error" class="v2-panel-muted border border-red-500/30 text-red-400 p-4 text-center text-xs space-y-3">
    <p class="break-words leading-relaxed">{{ groupError }}</p>
    <div class="flex flex-wrap justify-center gap-2">
      <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="groupSubmitting" @click="emit('close')">
        {{ $t('search.modal.cancel') }}
      </button>
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="groupSubmitting" @click="emit('subscribe-empty')">
        {{ $t('search.modal.proceed') }}
      </button>
    </div>
  </div>

  <div v-else-if="subgroups.length === 0" class="text-center py-6 space-y-4">
    <p class="text-sm font-semibold">{{ $t('search.modal.empty') }}</p>
    <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('search.modal.emptyDesc') }}</p>
    <div class="flex justify-center gap-2">
      <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="groupSubmitting" @click="emit('close')">
        {{ $t('search.modal.cancel') }}
      </button>
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="groupSubmitting" @click="emit('subscribe-empty')">
        {{ $t('search.modal.proceed') }}
      </button>
    </div>
  </div>

  <div v-else class="space-y-2 max-h-72 overflow-y-auto overscroll-contain pr-0.5" :class="{ 'ring-2 ring-[var(--v2-accent)]/60 rounded-xl p-1 -m-1 transition-all': highlightSearchGroups }">
    <label
      v-for="g in filteredSubgroups"
      :key="g.rss_url"
      class="w-full rounded-xl border p-3 flex items-center gap-3 text-left transition-colors cursor-pointer select-none"
      :class="selectedModalSubgroups.has(g.name)
        ? 'bg-[var(--v2-accent)]/12 border-[var(--v2-accent)]'
        : 'v2-panel-muted hover:border-[var(--v2-accent)]/40'"
    >
      <input
        type="checkbox"
        class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0"
        :checked="selectedModalSubgroups.has(g.name)"
        :disabled="groupSubmitting"
        @change="emit('toggle-subgroup', g.name)"
      />
      <div class="flex items-center gap-2 min-w-0 flex-1">
        <User :size="14" class="text-[var(--v2-accent)] shrink-0" />
        <span class="font-semibold text-xs truncate text-[var(--v2-ink)]">{{ g.name }}</span>
      </div>
      <span v-if="isDefaultSubgroup(g.name)" class="px-1.5 py-0.5 rounded bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] text-[10px] font-semibold shrink-0">
        {{ $t('schedule.modal.defaultTag') }}
      </span>
    </label>
  </div>
</template>
