<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import request from '../utils/request'
import { RefreshCw, AlertTriangle, X, Download, Pause, Play, Plus, Settings } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import QBHealthPanel from '../components/QBHealthPanel.vue'
import DownloadDeleteDialog from '../components/downloads/DownloadDeleteDialog.vue'
import DownloadAddDialog from '../components/downloads/DownloadAddDialog.vue'
import DownloadTelemetryBar from '../components/downloads/DownloadTelemetryBar.vue'
import DownloadFilterToolbar, { type DownloadFilterTab, type DownloadViewMode } from '../components/downloads/DownloadFilterToolbar.vue'
import DownloadAnimeGroupList from '../components/downloads/DownloadAnimeGroupList.vue'
import DownloadTaskList from '../components/downloads/DownloadTaskList.vue'
import { isDownloaderUnavailableError, useDownloadsPolling } from '../composables/useDownloadsPolling'
import { useDownloadsActions } from '../composables/useDownloadsActions'
import {
  calcPercent as calcDownloadPercent,
  groupDownloadsByAnime,
  sortDownloadTasks,
  type DownloadSortKey,
  type DownloadTask,
} from '../utils/downloadFormat'

const { t } = useI18n()
const router = useRouter()

const tasks = ref<DownloadTask[]>([])
const loading = ref(true)
const error = ref('')
const errorStatus = ref<number | null>(null)
const errorCode = ref('')
const searchQuery = ref('')
const currentFilter = ref<DownloadFilterTab>('all')
const viewMode = ref<DownloadViewMode>('grouped')
const unimportedOnly = ref(false)
const sortBy = ref<DownloadSortKey>('active')
const expandedGroups = ref<Record<string, boolean>>({})
const healthPanel = ref<InstanceType<typeof QBHealthPanel> | null>(null)

const activeReads = ref(0)
let nextRequest = 0
let lastApplied = 0

const isDownloaderUnconfigured = computed(() =>
  isDownloaderUnavailableError(error.value, errorStatus.value, errorCode.value)
)

async function fetchDownloads() {
  const order = ++nextRequest
  activeReads.value++
  try {
    const { data } = await request.get('/downloads')
    if (order < lastApplied) return
    error.value = ''
    errorStatus.value = null
    errorCode.value = ''
    tasks.value = Array.isArray(data) ? data : []
  } catch (e: any) {
    if (order < lastApplied) return
    errorStatus.value = typeof e?.response?.status === 'number' ? e.response.status : null
    errorCode.value = String(e?.response?.data?.code || e?.code || '')
    error.value = e.response?.data?.error || t('downloads.action.loadFailed')
  } finally {
    activeReads.value--
    lastApplied = Math.max(lastApplied, order)
    loading.value = false
  }
}

const totalSpeedDown = computed(() => tasks.value.reduce((acc, cur) => acc + (cur.speed_down || 0), 0))
const totalSpeedUp = computed(() => tasks.value.reduce((acc, cur) => acc + (cur.speed_up || 0), 0))
const downloadingCount = computed(() => tasks.value.filter(t => t.display_status === 'downloading').length)
const seedingCount = computed(() => tasks.value.filter(t => t.display_status === 'seeding').length)
const completedCount = computed(() => tasks.value.filter(t => t.complete).length)
const pausedCount = computed(() => tasks.value.filter(t => t.display_status === 'paused').length)

const filteredTasks = computed(() => {
  let list = tasks.value
  if (currentFilter.value !== 'all') {
    list = currentFilter.value === 'completed'
      ? list.filter(t => t.complete)
      : list.filter(t => t.display_status === currentFilter.value)
  }
  if (unimportedOnly.value) {
    list = list.filter(t => t.pipeline_status !== 'imported')
  }
  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(t =>
      t.name.toLowerCase().includes(q) ||
      t.hash.toLowerCase().includes(q) ||
      (t.anime_title && t.anime_title.toLowerCase().includes(q)) ||
      (t.release_group && t.release_group.toLowerCase().includes(q)) ||
      (t.save_path && t.save_path.toLowerCase().includes(q))
    )
  }
  return sortDownloadTasks(list, sortBy.value)
})

const groupedDownloads = computed(() => groupDownloadsByAnime(filteredTasks.value, sortBy.value))

function toggleGroup(key: string) {
  const group = groupedDownloads.value.find(g => g.key === key)
  const current = Object.prototype.hasOwnProperty.call(expandedGroups.value, key)
    ? expandedGroups.value[key]
    : (group ? group.defaultExpanded : true)
  expandedGroups.value = { ...expandedGroups.value, [key]: !current }
}

const {
  showDeleteModal, taskToDelete, deleteLocalFiles, deleting, deleteError,
  showAddModal, addUrl, addTitle, addSavePath, adding, addError,
  changingTasks, batchActionLoading,
  pauseTask, resumeTask, openDeleteModal, confirmDelete,
  submitNewDownload, pauseAllTasks, resumeAllTasks,
} = useDownloadsActions({ fetchDownloads, t })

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
    <!-- 顶部工作室操作栏 -->
    <section class="v2-panel p-4 sm:p-5 flex flex-col lg:flex-row lg:items-center justify-between gap-4">
      <div class="flex items-center gap-3 min-w-0">
        <div>
          <div class="flex items-center gap-2.5">
            <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('downloads.title') }}</h1>
            <span class="v2-pill font-mono text-[11px]">{{ tasks.length }} {{ $t('downloads.countUnit') }}</span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('downloads.subtitle') }}</p>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button type="button" class="v2-btn v2-btn-sm" @click="pauseAllTasks" :disabled="batchActionLoading || changingTasks.size > 0 || !tasks.some(task => task.can_pause)">
          <Pause :size="13" /><span>{{ $t('downloads.action.pauseAll') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" @click="resumeAllTasks" :disabled="batchActionLoading || changingTasks.size > 0 || !tasks.some(task => task.can_resume)">
          <Play :size="13" /><span>{{ $t('downloads.action.resumeAll') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="showAddModal = true">
          <Plus :size="14" /><span>{{ $t('downloads.action.newDownload') }}</span>
        </button>
        <label class="flex items-center gap-1.5 cursor-pointer text-xs font-medium border border-[var(--v2-border)] bg-[var(--v2-surface-2)] px-2.5 h-[1.9rem] rounded-lg">
          <input type="checkbox" v-model="autoRefresh" class="checkbox checkbox-primary checkbox-xs" /><span>4s</span>
        </label>
        <button type="button" class="v2-btn v2-btn-sm" @click="refreshAll" :disabled="activeReads > 0">
          <RefreshCw :size="13" :class="{ 'animate-spin': activeReads > 0 }" /><span>{{ $t('downloads.refresh') }}</span>
        </button>
      </div>
    </section>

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

    <!-- 未配置下载器引导卡 或 普通错误 -->
    <div v-if="error && isDownloaderUnconfigured" class="v2-panel p-8 sm:p-10 text-center space-y-4 border border-amber-500/25">
      <div class="w-12 h-12 rounded-2xl bg-amber-500/15 text-amber-400 flex items-center justify-center mx-auto"><Download :size="22" /></div>
      <div class="space-y-1 max-w-md mx-auto">
        <h3 class="text-base font-bold text-[var(--v2-ink)]">{{ $t('downloadsP6.disconnectedTitle') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('downloadsP6.disconnectedDesc') }}</p>
      </div>
      <div class="flex items-center justify-center gap-2.5 pt-1">
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="router.push('/settings?tab=downloader')">
          <Settings :size="14" /><span>{{ $t('downloadsP6.configureBtn') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" @click="fetchDownloads">
          <RefreshCw :size="13" /><span>{{ $t('downloadsP6.retryBtn') }}</span>
        </button>
      </div>
      <details class="text-[11px] text-[var(--v2-ink-subtle)] font-mono max-w-xl mx-auto">
        <summary class="cursor-pointer hover:text-[var(--v2-ink-muted)]">{{ $t('downloadsP6.rawDetails') }}</summary>
        <p class="mt-2 p-2.5 rounded-lg bg-[var(--v2-surface-2)] text-left break-all">{{ error }}</p>
      </details>
    </div>

    <div v-else-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex items-center justify-between gap-3">
      <div class="flex items-center gap-3 min-w-0">
        <AlertTriangle :size="18" class="shrink-0" />
        <div class="min-w-0">
          <h4 class="font-semibold text-xs">{{ $t('downloads.error.title') }}</h4>
          <p class="text-xs opacity-85 mt-0.5 truncate">{{ error }}</p>
        </div>
      </div>
      <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="error = ''"><X :size="14" /></button>
    </div>

    <div v-else-if="loading && tasks.length === 0" class="space-y-3">
      <div v-for="i in 4" :key="i" class="h-20 v2-panel animate-pulse"></div>
    </div>

    <div v-else-if="filteredTasks.length === 0" class="v2-panel py-14 px-6 text-center space-y-2.5">
      <div class="w-11 h-11 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto"><Download :size="20" /></div>
      <h3 class="text-sm font-bold text-[var(--v2-ink)]">
        {{ searchQuery || currentFilter !== 'all' || unimportedOnly ? $t('downloads.action.noMatches') : $t('downloads.empty.title') }}
      </h3>
      <p class="text-xs text-[var(--v2-ink-muted)]">
        {{ searchQuery || currentFilter !== 'all' || unimportedOnly ? $t('downloads.action.filterHint') : $t('downloads.empty.desc') }}
      </p>
    </div>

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
