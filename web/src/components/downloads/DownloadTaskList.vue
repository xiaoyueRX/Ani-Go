<script setup lang="ts">
import type { DownloadTask } from '../../utils/downloadFormat'
import DownloadTaskRow from './DownloadTaskRow.vue'

defineProps<{
  tasks: DownloadTask[]
  batchActionLoading: boolean
  changingTasks: Set<string>
  embedded?: boolean
}>()

const emit = defineEmits<{
  (e: 'resume', task: DownloadTask): void
  (e: 'pause', task: DownloadTask): void
  (e: 'delete', task: DownloadTask): void
}>()
</script>

<template>
  <div :class="embedded ? 'divide-y divide-[var(--v2-border)]' : 'v2-panel overflow-hidden divide-y divide-[var(--v2-border)]'">
    <div
      v-if="tasks.length === 0"
      data-testid="download-task-list-empty"
      class="p-6 text-center text-xs text-[var(--v2-ink-muted)]"
    >
      {{ $t('downloads.empty.all') }}
    </div>
    <DownloadTaskRow
      v-for="task in tasks"
      :key="task.hash"
      :task="task"
      :disabled="batchActionLoading || changingTasks.has(task.hash)"
      @resume="emit('resume', $event)"
      @pause="emit('pause', $event)"
      @delete="emit('delete', $event)"
    />
  </div>
</template>
