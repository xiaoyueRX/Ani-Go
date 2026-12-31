<script setup lang="ts">
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, ExternalLink, Film, FolderKanban } from 'lucide-vue-next'
import DownloadTaskList from './DownloadTaskList.vue'
import {
  type DownloadAnimeGroup,
  type DownloadTask,
  formatSize,
  formatSpeed,
  proxyCoverUrl,
} from '../../utils/downloadFormat'

const props = defineProps<{
  groups: DownloadAnimeGroup[]
  expandedMap: Record<string, boolean>
  batchActionLoading: boolean
  changingTasks: Set<string>
}>()

const emit = defineEmits<{
  (e: 'toggle-group', key: string): void
  (e: 'open-subscription', subscriptionId: number): void
  (e: 'resume', task: DownloadTask): void
  (e: 'pause', task: DownloadTask): void
  (e: 'delete', task: DownloadTask): void
}>()

function isExpanded(group: DownloadAnimeGroup): boolean {
  if (Object.prototype.hasOwnProperty.call(props.expandedMap, group.key)) {
    return props.expandedMap[group.key]
  }
  return group.defaultExpanded
}
</script>

<template>
  <div class="space-y-3">
    <section
      v-for="group in groups"
      :key="group.key"
      class="v2-panel overflow-hidden"
    >
      <div
        class="p-3 sm:px-5 flex flex-col sm:flex-row sm:items-center justify-between gap-2 sm:gap-3 bg-[var(--v2-surface-2)]/40 border-b border-[var(--v2-border)] select-none"
      >
        <button
          type="button"
          class="flex items-center gap-2.5 sm:gap-3 min-w-0 flex-1 text-left cursor-pointer"
          :aria-expanded="isExpanded(group)"
          @click="emit('toggle-group', group.key)"
        >
          <div class="w-10 h-14 rounded-lg overflow-hidden bg-[var(--v2-surface-3)] border border-[var(--v2-border)] shrink-0 flex items-center justify-center">
            <img
              v-if="group.coverUrl"
              :src="proxyCoverUrl(group.coverUrl)"
              :alt="group.animeTitle || $t('downloads.group.unlinked')"
              class="w-full h-full object-cover"
            />
            <FolderKanban v-else-if="group.isUnlinked" :size="18" class="text-[var(--v2-ink-muted)]" />
            <Film v-else :size="18" class="text-[var(--v2-ink-muted)]" />
          </div>

          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex items-center gap-1.5 sm:gap-2 flex-wrap min-w-0">
              <h2 class="text-sm font-bold text-[var(--v2-ink)] truncate max-w-full">
                {{ group.isUnlinked ? $t('downloads.group.unlinked') : group.animeTitle }}
              </h2>
              <span class="v2-pill text-[10px] tabular-nums whitespace-nowrap shrink-0">
                {{ $t('downloads.group.episodeCount', { count: group.tasks.length }) }}
              </span>
              <span
                v-if="!group.isUnlinked"
                class="text-[10px] font-semibold tabular-nums px-2 py-0.5 rounded-full border whitespace-nowrap shrink-0"
                :class="group.importedCount === group.tasks.length ? 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30' : 'bg-amber-500/15 text-amber-400 border-amber-500/30'"
              >
                {{ $t('downloads.group.importedSummary', { imported: group.importedCount, total: group.tasks.length }) }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] font-mono tabular-nums text-[var(--v2-ink-muted)]">
              <span>{{ formatSize(group.totalSize) }}</span>
              <span v-if="group.totalSpeedDown > 0" class="text-[var(--v2-accent)] flex items-center gap-0.5 whitespace-nowrap">
                <ArrowDown :size="11" /> {{ formatSpeed(group.totalSpeedDown) }}
              </span>
              <span v-if="group.totalSpeedUp > 0" class="text-emerald-400 flex items-center gap-0.5 whitespace-nowrap">
                <ArrowUp :size="11" /> {{ formatSpeed(group.totalSpeedUp) }}
              </span>
            </div>
          </div>
        </button>

        <div class="flex flex-wrap items-center gap-1.5 sm:gap-2 w-full sm:w-auto shrink-0 justify-end">
          <button
            v-if="group.subscriptionId"
            type="button"
            class="v2-btn v2-btn-sm text-xs whitespace-nowrap shrink-0"
            @click="emit('open-subscription', group.subscriptionId)"
          >
            <ExternalLink :size="12" class="shrink-0" />
            <span>{{ $t('downloads.group.viewSubscription') }}</span>
          </button>

          <button
            type="button"
            class="v2-btn v2-btn-ghost v2-btn-sm text-xs whitespace-nowrap shrink-0"
            :aria-expanded="isExpanded(group)"
            @click="emit('toggle-group', group.key)"
          >
            <ChevronDown v-if="isExpanded(group)" :size="14" class="shrink-0" />
            <ChevronRight v-else :size="14" class="shrink-0" />
            <span>{{ isExpanded(group) ? $t('downloads.group.collapse') : $t('downloads.group.expand') }}</span>
          </button>
        </div>
      </div>

      <DownloadTaskList
        v-if="isExpanded(group)"
        :tasks="group.tasks"
        :embedded="true"
        :batch-action-loading="batchActionLoading"
        :changing-tasks="changingTasks"
        @resume="task => emit('resume', task)"
        @pause="task => emit('pause', task)"
        @delete="task => emit('delete', task)"
      />
    </section>
  </div>
</template>
