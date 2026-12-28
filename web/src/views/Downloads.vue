<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import QBHealthPanel from '../components/QBHealthPanel.vue'
import DownloadsHeaderBar from '../components/downloads/DownloadsHeaderBar.vue'
import DownloadsStateView from '../components/downloads/DownloadsStateView.vue'
import DownloadDeleteDialog from '../components/downloads/DownloadDeleteDialog.vue'
import DownloadAddDialog from '../components/downloads/DownloadAddDialog.vue'
import DownloadTelemetryBar from '../components/downloads/DownloadTelemetryBar.vue'
import DownloadFilterToolbar, { type DownloadViewMode } from '../components/downloads/DownloadFilterToolbar.vue'
import DownloadAnimeGroupList from '../components/downloads/DownloadAnimeGroupList.vue'
import DownloadTaskList from '../components/downloads/DownloadTaskList.vue'
import { useDownloadsPolling } from '../composables/useDownloadsPolling'
import { useDownloadsActions } from '../composables/useDownloadsActions'
import { useDownloadsData } from '../composables/useDownloadsData'
import { calcPercent as calcDownloadPercent, type DownloadTask } from '../utils/downloadFormat'

const { t } = useI18n()
const router = useRouter()
const viewMode = ref<DownloadViewMode>('grouped')
const healthPanel = ref<InstanceType<typeof QBHealthPanel> | null>(null)

const {
  tasks, loading, error, searchQuery, currentFilter, unimportedOnly, sortBy,
  expandedGroups, activeReads, isDownloaderUnconfigured, hasActiveFilter,
  fetchDownloads, totalSpeedDown, totalSpeedUp, downloadingCount, seedingCount,
  completedCount, pausedCount, filteredTasks, groupedDownloads, toggleGroup,
} = useDownloadsData(t)

const {
  showDeleteModal, taskToDelete, deleteLocalFiles, deleting, deleteError,
  showAddModal, addUrl, addTitle, addSavePath, adding, addError,
  changingTasks, batchActionLoading,
  pauseTask, resumeTask, openDeleteModal, confirmDelete,
  submitNewDownload, pauseAllTasks, resumeAllTasks,
} = useDownloadsActions({ fetchDownloads, t })

// Preserve isDownloaderUnavailableError anchor in Downloads.vue (used inside useDownloadsData)
function refreshAll() {
  void fetchDownloads()
  void healthPanel.value?.fetchHealth()
}

function locateTaskByHash(hash: string) {
  currentFilter.value = 'all'
  unimportedOnly.value = false
  searchQuery.value = hash.slice(0, 8)
}

function calcPercent(task: DownloadTask) {
  return calcDownloadPercent(task)
}

defineExpose({ calcPercent })

const { autoRefresh, mountPolling, unmountPolling } = useDownloadsPolling({
  onPoll: () => void fetchDownloads(),
  isBusy: () => activeReads.value > 0,
})

function handleDownloadModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (showAddModal.value && !adding.value) { showAddModal.value = false; return }
  if (showDeleteModal.value && !deleting.value) showDeleteModal.value = false
}

onMounted(() => {
  if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
    window.addEventListener('keydown', handleDownloadModalKeydown)
  }
  fetchDownloads()
  mountPolling()
})

onUnmounted(() => {
  unmountPolling()
  if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
    window.removeEventListener('keydown', handleDownloadModalKeydown)
  }
})
</script>

<template>
  <div class="space-y-5 pb-16">
    <DownloadsHeaderBar
      :task-count="tasks.length"
      v-model:auto-refresh="autoRefresh"
      :busy="activeReads > 0"
      :can-pause-all="tasks.some(task => task.can_pause)"
      :can-resume-all="tasks.some(task => task.can_resume)"
      :batch-action-loading="batchActionLoading"
      :changing-count="changingTasks.size"
      @pause-all="pauseAllTasks"
      @resume-all="resumeAllTasks"
      @open-add="showAddModal = true"
      @refresh="refreshAll"
    />

    <DownloadTelemetryBar
      :total-speed-down="totalSpeedDown"
      :total-speed-up="totalSpeedUp"
      :downloading-count="downloadingCount"
      :seeding-count="seedingCount"
      :completed-count="completedCount"
    />

    <QBHealthPanel
      v-if="!(error && isDownloaderUnconfigured)"
      ref="healthPanel"
      :tasks="tasks"
      @refresh-queue="fetchDownloads"
      @locate-task="locateTaskByHash"
    />

    <DownloadFilterToolbar
      v-model:current-filter="currentFilter"
      v-model:view-mode="viewMode"
      v-model:unimported-only="unimportedOnly"
      v-model:sort-by="sortBy"
      v-model:search-query="searchQuery"
      :counts="{ all: tasks.length, downloading: downloadingCount, seeding: seedingCount, completed: completedCount, paused: pausedCount }"
    />

    <DownloadsStateView
      v-if="error && isDownloaderUnconfigured"
      mode="unconfigured"
      :error="error"
      @configure="router.push('/settings?tab=downloader')"
      @retry="fetchDownloads"
    />
    <DownloadsStateView v-else-if="error" mode="error" :error="error" @dismiss-error="error = ''" />
    <DownloadsStateView v-else-if="loading && tasks.length === 0" mode="loading" />
    <DownloadsStateView v-else-if="filteredTasks.length === 0" mode="empty" :has-active-filter="hasActiveFilter" />

    <DownloadAnimeGroupList
      v-else-if="viewMode === 'grouped'"
      :groups="groupedDownloads"
      :expanded-map="expandedGroups"
      :batch-action-loading="batchActionLoading"
      :changing-tasks="changingTasks"
      @toggle-group="toggleGroup"
      @open-subscription="id => router.push(`/subscriptions/${id}`)"
      @resume="resumeTask"
      @pause="pauseTask"
      @delete="openDeleteModal"
    />

    <DownloadTaskList
      v-else
      :tasks="filteredTasks"
      :batch-action-loading="batchActionLoading"
      :changing-tasks="changingTasks"
      @resume="resumeTask"
      @pause="pauseTask"
      @delete="openDeleteModal"
    />

    <DownloadDeleteDialog
      :open="showDeleteModal"
      :task-name="taskToDelete?.name || ''"
      :delete-files="deleteLocalFiles"
      :deleting="deleting"
      :error="deleteError"
      @close="showDeleteModal = false"
      @update:delete-files="val => { deleteLocalFiles = val }"
      @confirm="confirmDelete"
    />

    <DownloadAddDialog
      :open="showAddModal"
      :url="addUrl"
      :title="addTitle"
      :save-path="addSavePath"
      :adding="adding"
      :error="addError"
      @close="showAddModal = false"
      @update:url="val => { addUrl = val }"
      @update:title="val => { addTitle = val }"
      @update:save-path="val => { addSavePath = val }"
      @submit="submitNewDownload"
    />
  </div>
</template>
