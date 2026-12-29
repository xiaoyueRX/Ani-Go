<script setup lang="ts">
import { AlertTriangle } from 'lucide-vue-next'

defineProps<{
  mode: 'missing_default' | 'no_selection' | null
  defaultSubgroups: string[]
  modalSubscribing: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'focusList'): void
  (e: 'openDefaultEditor'): void
  (e: 'subscribeAny'): void
}>()
</script>

<template>
  <dialog :class="['modal z-[1100]', { 'modal-open': !!mode }]" data-testid="schedule-subgroup-prompt-modal" @cancel.prevent="emit('close')">
    <div v-if="mode" class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto space-y-4">
      <div class="flex items-start gap-3">
        <div class="w-9 h-9 rounded-xl bg-amber-500/15 text-amber-400 flex items-center justify-center shrink-0">
          <AlertTriangle :size="18" />
        </div>
        <div class="space-y-1 min-w-0">
          <h3 class="text-base font-bold text-[var(--v2-ink)]">
            {{ mode === 'missing_default' ? $t('schedule.modal.missingDefaultTitle') : $t('schedule.modal.noSelectionTitle') }}
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
            {{ mode === 'missing_default'
              ? $t('schedule.modal.missingDefaultDesc', { groups: defaultSubgroups.join('、') })
              : $t('schedule.modal.noSelectionDesc') }}
          </p>
        </div>
      </div>

      <div class="space-y-2 pt-1">
        <button type="button" class="v2-btn v2-btn-primary w-full" @click="emit('focusList')">
          {{ $t('schedule.modal.goChooseSubgroup') }}
        </button>
        <button
          v-if="mode === 'no_selection'"
          type="button"
          class="v2-btn w-full"
          @click="emit('openDefaultEditor')"
        >
          {{ $t('schedule.modal.setDefault') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-ghost w-full"
          :disabled="modalSubscribing"
          @click="emit('subscribeAny')"
        >
          {{ $t('schedule.modal.subscribeAnySubgroup') }}
        </button>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('close')"></div>
  </dialog>
</template>
