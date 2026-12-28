<script setup lang="ts">
import { Calendar, History } from 'lucide-vue-next'

defineProps<{
  hasFilter: boolean
}>()

defineEmits<{
  (e: 'goto-previous-season'): void
  (e: 'reset-filters'): void
}>()
</script>

<template>
  <div class="v2-panel py-14 px-6 text-center space-y-3">
    <div class="w-12 h-12 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
      <Calendar :size="22" />
    </div>
    <h3 class="text-sm font-bold text-[var(--v2-ink)]">
      {{ hasFilter ? $t('schedule.empty.noMatch') : $t('schedule.empty.title') }}
    </h3>
    <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto">
      {{ hasFilter ? $t('schedule.empty.noMatchDesc') : $t('schedule.empty.desc') }}
    </p>
    <div class="pt-1 flex justify-center gap-2">
      <button v-if="!hasFilter" type="button" class="v2-btn v2-btn-sm" @click="$emit('goto-previous-season')">
        <History :size="13" /><span>{{ $t('schedule.empty.viewPrevious') }}</span>
      </button>
      <button v-else type="button" class="v2-btn v2-btn-sm" @click="$emit('reset-filters')">
        {{ $t('schedule.showFullWeek') }}
      </button>
    </div>
  </div>
</template>
