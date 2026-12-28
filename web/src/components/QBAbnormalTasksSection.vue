<script setup lang="ts">
import { ArrowRight, CheckCircle2 } from 'lucide-vue-next'
import type { QueueTaskSummary } from '../composables/useQBHealthPanel'

export interface AbnormalTaskEntry {
  task: QueueTaskSummary
  severity: 'critical' | 'warning'
  rawStatus: string
}

defineProps<{
  abnormalTasks: AbnormalTaskEntry[]
  formatSize: (bytes: number) => string
  formatProgress: (p: number) => string
}>()

const emit = defineEmits<{
  (e: 'locate-task', hash: string): void
}>()
</script>

<template>
  <div class="p-4 sm:px-5 space-y-2.5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h3 class="text-xs font-bold text-[var(--v2-ink)]">
          {{ $t('downloads.health.abnormalTitle') }}
        </h3>
        <span
          class="inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-mono font-semibold border"
          :class="abnormalTasks.length > 0
            ? 'bg-red-500/15 text-red-400 border-red-500/35'
            : 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25'"
        >
          {{ abnormalTasks.length }}
        </span>
      </div>
      <span class="text-[11px] text-[var(--v2-ink-subtle)]">
        {{ $t('downloads.health.abnormalHint') }}
      </span>
    </div>

    <div v-if="abnormalTasks.length === 0" class="flex items-center gap-2 text-xs text-emerald-400/90 py-1">
      <CheckCircle2 :size="14" class="shrink-0" />
      <span>{{ $t('downloads.health.abnormalEmpty') }}</span>
    </div>

    <div v-else class="space-y-2 max-h-60 overflow-y-auto pr-0.5">
      <div
        v-for="item in abnormalTasks"
        :key="item.task.hash"
        class="v2-panel-muted px-3 py-2.5 flex flex-col sm:flex-row sm:items-center justify-between gap-2"
        :class="item.severity === 'critical' ? 'border-red-500/35' : 'border-amber-500/30'"
      >
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="flex items-center gap-2 min-w-0">
            <span
              class="shrink-0 px-2 py-0.5 rounded-md border font-mono text-[11px] font-semibold"
              :class="item.severity === 'critical'
                ? 'bg-red-500/15 text-red-400 border-red-500/40'
                : 'bg-amber-500/15 text-amber-400 border-amber-500/35'"
            >
              {{ item.rawStatus }}
            </span>
            <span class="text-xs font-semibold text-[var(--v2-ink)] truncate" :title="item.task.name">
              {{ item.task.name }}
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--v2-ink-subtle)]">
            <span>#{{ item.task.hash.slice(0, 8) }}</span>
            <span>•</span>
            <span>{{ formatSize(item.task.done) }} / {{ formatSize(item.task.size) }} ({{ formatProgress(item.task.progress) }})</span>
            <template v-if="item.task.save_path">
              <span>•</span>
              <span class="min-w-0 max-w-full sm:max-w-xs truncate">{{ item.task.save_path }}</span>
            </template>
          </div>
        </div>

        <button
          type="button"
          class="v2-btn v2-btn-sm shrink-0 w-full sm:w-auto justify-center"
          @click="emit('locate-task', item.task.hash)"
        >
          <span>{{ $t('downloads.health.locateTask') }}</span>
          <ArrowRight :size="12" />
        </button>
      </div>
    </div>
  </div>
</template>
