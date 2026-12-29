<script setup lang="ts">
import { Check, StepForward } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'

const completed = defineModel<boolean>('completed', { required: true })
const skipBulkUpdate = defineModel<boolean>('skipBulkUpdate', { required: true })

const { t } = useI18n()
</script>

<template>
  <div class="space-y-3">
    <div class="v2-panel-muted p-3.5 flex items-center justify-between gap-4">
      <div class="flex items-center gap-3 min-w-0">
        <div class="w-9 h-9 rounded-full bg-emerald-500/15 flex items-center justify-center text-emerald-400 shrink-0"><Check :size="17" /></div>
        <div class="min-w-0">
          <p class="text-xs font-bold text-[var(--v2-ink)]">{{ t('edit.label.finalized') }}</p>
          <p class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ t('edit.label.finalizedDesc') }}</p>
        </div>
      </div>
      <input v-model="completed" type="checkbox" class="toggle" />
    </div>
    <div class="v2-panel-muted p-3.5 flex items-center justify-between gap-4">
      <div class="flex items-center gap-3 min-w-0">
        <div class="w-9 h-9 rounded-full bg-amber-500/15 flex items-center justify-center text-amber-400 shrink-0"><StepForward :size="17" /></div>
        <div class="min-w-0">
          <p class="text-xs font-bold text-[var(--v2-ink)]">{{ t('edit.label.skipBulkUpdate') }}</p>
          <p class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ t('edit.label.skipBulkUpdateDesc') }}</p>
        </div>
      </div>
      <input v-model="skipBulkUpdate" type="checkbox" class="toggle" />
    </div>
  </div>
</template>
