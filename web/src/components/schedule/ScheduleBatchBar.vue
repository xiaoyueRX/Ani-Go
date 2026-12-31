<script setup lang="ts">
defineProps<{
  visible: boolean
  selectedCount: number
  defaultSubgroups: string[]
  batchSubmitting: boolean
}>()

defineEmits<{
  (e: 'cancel'): void
  (e: 'confirm'): void
}>()
</script>

<template>
  <div v-if="visible" class="fixed bottom-[calc(4rem+env(safe-area-inset-bottom,0px))] lg:bottom-[calc(1.25rem+env(safe-area-inset-bottom,0px))] left-0 right-0 z-50 px-3 sm:px-4 pointer-events-none">
    <div class="max-w-3xl mx-auto v2-panel border border-[var(--v2-border-strong)] shadow-2xl px-4 sm:px-5 py-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 sm:gap-4 pointer-events-auto">
      <div class="flex items-center gap-2.5 text-xs font-semibold min-w-0">
        <span class="shrink-0 tabular-nums">{{ $t('schedule.batch.selected', { count: selectedCount }) }}</span>
        <span v-if="defaultSubgroups.length > 0" class="text-[var(--v2-ink-muted)] truncate">{{ defaultSubgroups.join(', ') }}</span>
      </div>
      <div class="flex items-center justify-end gap-2 shrink-0">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="$emit('cancel')">{{ $t('common.cancel') }}</button>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="selectedCount === 0 || selectedCount > 20 || batchSubmitting" @click="$emit('confirm')">
          <span>{{ $t('schedule.batch.confirm') }}</span>
          <span class="tabular-nums">({{ selectedCount }})</span>
        </button>
      </div>
    </div>
  </div>
</template>
