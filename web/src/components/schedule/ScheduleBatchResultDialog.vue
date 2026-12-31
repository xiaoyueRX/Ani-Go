<script setup lang="ts">
import { ref } from 'vue'
import { CheckCircle, XCircle } from 'lucide-vue-next'
import { useFocusTrap } from '../../composables/useFocusTrap'

const props = defineProps<{
  open: boolean
  batchResult: { success: any[]; failed: any[] }
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const dialogRef = ref<HTMLElement | null>(null)
useFocusTrap(dialogRef, {
  active: () => props.open,
  onEscape: () => emit('close'),
})
</script>

<template>
  <div
    v-if="open"
    data-testid="schedule-batch-result-modal"
    class="fixed inset-0 z-[120] flex items-center justify-center p-4"
  >
    <button
      type="button"
      class="fixed inset-0 bg-black/60 backdrop-blur-xs border-0 cursor-default"
      :aria-label="$t('common.close')"
      @click="emit('close')"
    ></button>
    <div
      ref="dialogRef"
      role="dialog"
      aria-modal="true"
      aria-labelledby="schedule-batch-result-title"
      tabindex="-1"
      class="relative z-10 w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90dvh] overflow-y-auto overscroll-contain rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] p-5 shadow-2xl space-y-4 focus:outline-none"
    >
      <div class="flex items-center gap-3">
        <CheckCircle v-if="batchResult.failed.length === 0" :size="22" class="text-emerald-400 shrink-0" />
        <XCircle v-else :size="22" class="text-amber-400 shrink-0" />
        <div class="min-w-0">
          <h3 id="schedule-batch-result-title" class="text-base font-bold text-[var(--v2-ink)]">{{ $t('schedule.batch.result') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)]">
            {{ $t('schedule.picker.batchDoneSummary', { success: batchResult.success.length, failed: batchResult.failed.length }) }}
          </p>
        </div>
      </div>
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm w-full" @click="emit('close')">
        {{ $t('schedule.picker.gotIt') }}
      </button>
    </div>
  </div>
</template>
