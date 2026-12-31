<script setup lang="ts">
import DownloadsStateView from './DownloadsStateView.vue'
import DownloadAnimeGroupList from './DownloadAnimeGroupList.vue'
import DownloadTaskList from './DownloadTaskList.vue'
import type { DownloadViewMode } from './DownloadFilterToolbar.vue'
import type { DownloadTask } from '../../utils/downloadFormat'

defineProps<{
  error: string
  isDownloaderUnconfigured: boolean
  loading: boolean
  totalTasks: number
  filteredTasks: DownloadTask[]
  groupedDownloads: any[]
  expandedGroups: Record<string, boolean>
  hasActiveFilter: boolean
  viewMode: DownloadViewMode
  batchActionLoading: boolean
  changingTasks: Set<string>
}>()

const emit = defineEmits<{
  configure: []
  retry: []
  dismissError: []
  toggleGroup: [key: string]
  openSubscription: [id: number | string]
  resume: [task: DownloadTask]
  pause: [task: DownloadTask]
  delete: [task: DownloadTask]
}>()
</script>

<template>
  <DownloadsStateView
    v-if="error && isDownloaderUnconfigured"
    mode="unconfigured"
    :error="error"
    @configure="emit('configure')"
    @retry="emit('retry')"
  />
  <DownloadsStateView v-else-if="error" mode="error" :error="error" @retry="emit('retry')" @dismiss-error="emit('dismissError')" />
  <DownloadsStateView v-else-if="loading && totalTasks === 0" mode="loading" />
  <DownloadsStateView v-else-if="filteredTasks.length === 0" mode="empty" :has-active-filter="hasActiveFilter" />

  <DownloadAnimeGroupList
    v-else-if="viewMode === 'grouped'"
    :groups="groupedDownloads"
    :expanded-map="expandedGroups"
    :batch-action-loading="batchActionLoading"
    :changing-tasks="changingTasks"
    @toggle-group="emit('toggleGroup', $event)"
    @open-subscription="emit('openSubscription', $event)"
    @resume="emit('resume', $event)"
    @pause="emit('pause', $event)"
    @delete="emit('delete', $event)"
  />

  <DownloadTaskList
    v-else
    :tasks="filteredTasks"
    :batch-action-loading="batchActionLoading"
    :changing-tasks="changingTasks"
    @resume="emit('resume', $event)"
    @pause="emit('pause', $event)"
    @delete="emit('delete', $event)"
  />
</template>
