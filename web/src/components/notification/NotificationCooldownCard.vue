<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Check, Clock } from 'lucide-vue-next'

defineProps<{
  modelValue: number
  saving: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: number): void
  (e: 'save'): void
}>()

const { t } = useI18n()

function onInput(event: Event) {
  const target = event.target as HTMLInputElement | null
  emit('update:modelValue', Number(target?.value ?? 0))
}
</script>

<template>
  <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60 p-4 flex flex-col md:flex-row md:items-center justify-between gap-4">
    <div class="space-y-1 min-w-0">
      <div class="text-xs font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
        <Clock :size="14" class="text-[var(--v2-accent)] shrink-0" />
        <span>{{ t('notifyCenter.cooldownTitle') }}</span>
      </div>
      <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">{{ t('notifyCenter.cooldownDesc') }}</p>
    </div>
    <div class="flex flex-wrap items-end gap-2 shrink-0">
      <div class="flex flex-col w-full sm:w-auto">
        <label class="text-[10px] text-[var(--v2-ink-subtle)] mb-0.5">{{ t('notifyCenter.cooldownLabel') }}</label>
        <input
          :value="modelValue"
          type="number"
          min="0"
          max="604800"
          step="60"
          class="input input-sm input-bordered w-full sm:w-28 font-mono text-xs bg-[var(--v2-surface)]"
          @input="onInput"
        />
      </div>
      <button
        type="button"
        class="v2-btn v2-btn-primary v2-btn-sm self-end"
        :disabled="saving"
        @click="$emit('save')"
      >
        <Check :size="13" />
        <span>{{ t('notifyCenter.saveCooldown') }}</span>
      </button>
    </div>
  </div>
</template>
