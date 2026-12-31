<script setup lang="ts">
import { Pause, Play, Trash2, ArrowUp, ArrowDown } from 'lucide-vue-next'
import { type DownloadTask, formatSpeed } from '../../utils/downloadFormat'

defineProps<{
  task: DownloadTask
  disabled: boolean
  statusBadge: { label: string; cls: string }
  pipelineBadge: { label: string; cls: string } | null
}>()

const emit = defineEmits<{
  (e: 'resume', task: DownloadTask): void
  (e: 'pause', task: DownloadTask): void
  (e: 'delete', task: DownloadTask): void
}>()
</script>

<template>
  <div class="flex items-center gap-2 flex-wrap justify-between sm:justify-end sm:shrink-0 w-full sm:w-auto min-w-0">
    <div class="flex items-center gap-1.5 flex-wrap min-w-0 flex-1 sm:flex-initial sm:justify-end">
      <span v-if="task.speed_down > 0 || task.display_status === 'downloading'" class="text-xs font-mono font-semibold text-[var(--v2-accent)] flex items-center gap-0.5 tabular-nums whitespace-nowrap">
        <ArrowDown :size="12" class="shrink-0" /> {{ formatSpeed(task.speed_down) }}
      </span>
      <span v-if="task.speed_up && task.speed_up > 0" class="text-xs font-mono font-semibold text-emerald-400 flex items-center gap-0.5 tabular-nums whitespace-nowrap">
        <ArrowUp :size="12" class="shrink-0" /> {{ formatSpeed(task.speed_up) }}
      </span>

      <span class="text-[11px] font-semibold px-2 py-0.5 rounded-full border whitespace-nowrap" :class="statusBadge.cls">
        {{ statusBadge.label }}
      </span>
      <span v-if="pipelineBadge" class="text-[11px] font-semibold px-2 py-0.5 rounded-full border whitespace-nowrap" :class="pipelineBadge.cls">
        {{ pipelineBadge.label }}
      </span>
    </div>

    <div class="flex items-center gap-1 shrink-0">
      <button
        v-if="task.can_resume"
        type="button"
        class="v2-btn v2-btn-sm w-9 h-9 min-w-[36px] min-h-[36px] px-0 text-[var(--v2-accent)]"
        :title="$t('downloads.action.resume')"
        :aria-label="$t('downloads.action.resume')"
        :disabled="disabled"
        @click="emit('resume', task)"
      >
        <Play :size="12" />
      </button>
      <button
        v-else-if="task.can_pause"
        type="button"
        class="v2-btn v2-btn-sm w-9 h-9 min-w-[36px] min-h-[36px] px-0"
        :title="$t('downloads.action.pause')"
        :aria-label="$t('downloads.action.pause')"
        :disabled="disabled"
        @click="emit('pause', task)"
      >
        <Pause :size="12" />
      </button>
      <button
        type="button"
        class="v2-btn v2-btn-sm w-9 h-9 min-w-[36px] min-h-[36px] px-0 hover:text-red-400 hover:border-red-500/40"
        :title="$t('downloads.action.delete')"
        :aria-label="$t('downloads.action.delete')"
        :disabled="disabled"
        @click="emit('delete', task)"
      >
        <Trash2 :size="12" />
      </button>
    </div>
  </div>
</template>
