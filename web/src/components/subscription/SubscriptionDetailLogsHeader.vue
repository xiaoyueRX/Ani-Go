<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { FileCheck2, RefreshCw } from 'lucide-vue-next'

defineProps<{
  episodesCount: number
  hasOrganizedFiles: boolean
  taskScope: string
  checkingTasks: boolean
  checkedTasksAt: number | null
  verifyingFiles: boolean
  disabled: boolean
  taskCheckFailed: boolean
  hasMissingTask: boolean
}>()

defineEmits<{
  (e: 'check-tasks'): void
  (e: 'verify-organized'): void
}>()

const { t, locale } = useI18n({ useScope: 'global' })
</script>

<template>
  <div class="space-y-2">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-1">
      <div class="flex flex-wrap items-center gap-3">
        <h2 class="text-base sm:text-lg font-bold tracking-tight text-[var(--v2-ink)]">
          {{ t('detail.logs.title') }}
        </h2>
        <span class="v2-pill tabular-nums text-[11px]">
          {{ t('detail.logs.count', { count: episodesCount }) }}
        </span>
      </div>

      <div v-if="hasOrganizedFiles || taskScope" class="flex flex-wrap items-center gap-2">
        <button
          v-if="taskScope"
          class="v2-btn v2-btn-sm"
          type="button"
          :disabled="checkingTasks"
          @click="$emit('check-tasks')"
        >
          <RefreshCw :size="14" :class="{ 'animate-spin': checkingTasks }" />
          <span>{{ t(checkingTasks ? 'detail.tasks.checking' : 'detail.tasks.check') }}</span>
        </button>
        <span v-if="checkedTasksAt" class="text-xs text-[var(--v2-ink-muted)] tabular-nums">
          {{ t('detail.tasks.checkedAt', { time: new Date(checkedTasksAt).toLocaleTimeString(locale) }) }}
        </span>
        <button
          v-if="hasOrganizedFiles"
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="disabled"
          @click="$emit('verify-organized')"
        >
          <FileCheck2 :size="14" />
          <span>{{ t('detail.files.all') }}</span>
        </button>
      </div>
    </div>

    <p v-if="taskCheckFailed" role="status" class="text-xs text-amber-400 px-1">{{ t('detail.tasks.failed') }}</p>
    <p v-if="hasMissingTask" role="status" class="text-xs text-[var(--v2-ink-muted)] px-1">{{ t('detail.tasks.restoreHelp') }}</p>
    <p v-if="verifyingFiles" role="status" class="text-xs text-[var(--v2-ink-muted)] px-1">{{ t('detail.files.checking') }}</p>
  </div>
</template>
