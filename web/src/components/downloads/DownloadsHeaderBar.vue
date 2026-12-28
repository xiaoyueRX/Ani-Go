<script setup lang="ts">
import { RefreshCw, Pause, Play, Plus } from 'lucide-vue-next'

defineProps<{
  taskCount: number
  autoRefresh: boolean
  busy: boolean
  canPauseAll: boolean
  canResumeAll: boolean
  batchActionLoading: boolean
  changingCount: number
}>()

const emit = defineEmits<{
  'pause-all': []
  'resume-all': []
  'open-add': []
  'refresh': []
  'update:autoRefresh': [value: boolean]
}>()
</script>

<template>
  <section class="v2-panel p-4 sm:p-5 flex flex-col lg:flex-row lg:items-center justify-between gap-4">
    <div class="flex items-center gap-3 min-w-0">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2.5">
          <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('downloads.title') }}</h1>
          <span class="v2-pill font-mono text-[11px] shrink-0">{{ taskCount }} {{ $t('downloads.countUnit') }}</span>
        </div>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('downloads.subtitle') }}</p>
      </div>
    </div>

    <div class="flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-2 shrink-0 w-full lg:w-auto">
      <div class="flex items-center gap-2 w-full sm:w-auto">
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm flex-1 sm:flex-initial justify-center" @click="emit('open-add')">
          <Plus :size="14" /><span>{{ $t('downloads.action.newDownload') }}</span>
        </button>
        <label class="flex items-center gap-1.5 cursor-pointer text-xs font-medium border border-[var(--v2-border)] bg-[var(--v2-surface-2)] px-2.5 h-[1.9rem] rounded-lg shrink-0">
          <input
            type="checkbox"
            :checked="autoRefresh"
            class="checkbox checkbox-primary checkbox-xs"
            @change="emit('update:autoRefresh', ($event.target as HTMLInputElement).checked)"
          /><span>4s</span>
        </label>
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="emit('refresh')" :disabled="busy">
          <RefreshCw :size="13" :class="{ 'animate-spin': busy }" /><span>{{ $t('downloads.refresh') }}</span>
        </button>
      </div>

      <div class="flex items-center gap-2 w-full sm:w-auto">
        <button
          type="button"
          class="v2-btn v2-btn-sm flex-1 sm:flex-initial justify-center"
          @click="emit('pause-all')"
          :disabled="batchActionLoading || changingCount > 0 || !canPauseAll"
        >
          <Pause :size="13" /><span>{{ $t('downloads.action.pauseAll') }}</span>
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm flex-1 sm:flex-initial justify-center"
          @click="emit('resume-all')"
          :disabled="batchActionLoading || changingCount > 0 || !canResumeAll"
        >
          <Play :size="13" /><span>{{ $t('downloads.action.resumeAll') }}</span>
        </button>
      </div>
    </div>
  </section>
</template>
