<script setup lang="ts">
import { CheckCircle, XCircle } from 'lucide-vue-next'

defineProps<{
  open: boolean
  batchResult: { success: any[]; failed: any[] }
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()
</script>

<template>
  <dialog :class="['modal', { 'modal-open': open }]" data-testid="schedule-batch-result-modal" @cancel.prevent="emit('close')">
    <div class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto space-y-4">
      <div class="flex items-center gap-3">
        <CheckCircle v-if="batchResult.failed.length === 0" :size="22" class="text-emerald-400 shrink-0" />
        <XCircle v-else :size="22" class="text-amber-400 shrink-0" />
        <div class="min-w-0">
          <h3 class="text-base font-bold">{{ $t('schedule.batch.result') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)]">
            {{ $t('schedule.picker.batchDoneSummary', { success: batchResult.success.length, failed: batchResult.failed.length }) }}
          </p>
        </div>
      </div>
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm w-full" @click="emit('close')">
        {{ $t('schedule.picker.gotIt') }}
      </button>
    </div>
    <div class="modal-backdrop" @click="emit('close')"></div>
  </dialog>
</template>
