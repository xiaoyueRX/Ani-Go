<script setup lang="ts">
import { RefreshCw, X } from 'lucide-vue-next'

interface TaskCenterLog {
  id: string | number
  title: string
  message: string
}

interface TaskCenterState {
  active: boolean
  minimized: boolean
  completed: number
  total: number
  logs: TaskCenterLog[]
}

defineProps<{
  taskCenter: TaskCenterState
}>()

const emit = defineEmits<{
  (e: 'toggle-minimize'): void
  (e: 'close'): void
}>()
</script>

<template>
  <!-- 聚合任务中心 -->
  <div v-if="taskCenter.active" class="fixed bottom-20 right-4 z-[100] w-80 max-w-[calc(100%-2rem)] lg:bottom-6 lg:right-6">
    <div class="v2-panel border border-[var(--v2-border-strong)] shadow-2xl overflow-hidden" :class="{ 'h-12': taskCenter.minimized }">
      <div class="flex items-center justify-between px-4 py-3 bg-[var(--v2-accent)]/12 gap-2">
        <button
          type="button"
          class="flex items-center gap-2.5 min-w-0 flex-1 text-left cursor-pointer"
          :aria-expanded="!taskCenter.minimized"
          @click="emit('toggle-minimize')"
        >
          <RefreshCw :size="14" class="text-[var(--v2-accent)] shrink-0" :class="{ 'animate-spin': taskCenter.completed < taskCenter.total }" />
          <span class="text-xs font-bold text-[var(--v2-accent)] truncate">{{ $t('subsP10.supplementProgress', { completed: taskCenter.completed, total: taskCenter.total }) }}</span>
        </button>
        <button type="button" class="p-1 rounded hover:bg-black/10 shrink-0" :aria-label="$t('common.close')" @click="emit('close')"><X :size="13" /></button>
      </div>
      <div class="h-1 w-full bg-[var(--v2-surface-3)]">
        <div class="h-full bg-[var(--v2-accent)] transition-all" :style="{ width: (taskCenter.completed / Math.max(1, taskCenter.total)) * 100 + '%' }"></div>
      </div>
      <div v-if="!taskCenter.minimized" class="p-3 space-y-2 max-h-56 overflow-y-auto">
        <div v-for="log in taskCenter.logs.slice(0, 10)" :key="log.id" class="text-xs space-y-0.5">
          <div class="text-[10px] font-mono text-[var(--v2-ink-subtle)]">{{ log.title }}</div>
          <div class="text-[var(--v2-ink)]">{{ log.message }}</div>
        </div>
      </div>
    </div>
  </div>
</template>
