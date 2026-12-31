<script setup lang="ts">
import { useI18n } from 'vue-i18n'

type EpFilterStatus = 'all' | 'needs_review' | 'downloading' | 'organized' | 'failed'

defineProps<{
  statusFilter: EpFilterStatus
  searchQuery: string
  counts: Record<EpFilterStatus, number>
}>()

defineEmits<{
  'update:statusFilter': [value: EpFilterStatus]
  'update:searchQuery': [value: string]
}>()

const { t } = useI18n({ useScope: 'global' })

const tabs: Array<{ key: EpFilterStatus; labelKey: string }> = [
  { key: 'all', labelKey: 'detail.filter.all' },
  { key: 'needs_review', labelKey: 'detail.filter.needsReview' },
  { key: 'downloading', labelKey: 'detail.filter.downloading' },
  { key: 'organized', labelKey: 'detail.filter.organized' },
  { key: 'failed', labelKey: 'detail.filter.failed' },
]
</script>

<template>
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 px-1">
    <div class="flex flex-wrap items-center gap-1.5 min-w-0">
      <button
        v-for="tab in tabs"
        :key="tab.key"
        type="button"
        class="v2-pill text-[11px] cursor-pointer transition-colors shrink-0"
        :class="statusFilter === tab.key ? 'bg-[var(--v2-accent)] text-white border-[var(--v2-accent)] font-semibold' : 'hover:text-[var(--v2-ink)]'"
        @click="$emit('update:statusFilter', tab.key)"
      >
        <span>{{ t(tab.labelKey) }}</span>
        <span class="font-mono tabular-nums opacity-80 ml-1">{{ counts[tab.key] }}</span>
      </button>
    </div>
    <input
      :value="searchQuery"
      type="search"
      class="v2-input h-8 w-full sm:w-56 text-xs"
      :placeholder="t('detail.filter.searchPlaceholder')"
      @input="$emit('update:searchQuery', ($event.target as HTMLInputElement).value)"
    />
  </div>
</template>
