<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import request from '../utils/request'
import {
  RefreshCw, AlertTriangle, X,
  Download, Pause, Search,
  Play, Plus, Settings,
} from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import QBHealthPanel from '../components/QBHealthPanel.vue'
import DownloadDeleteDialog from '../components/downloads/DownloadDeleteDialog.vue'
import DownloadAddDialog from '../components/downloads/DownloadAddDialog.vue'
import DownloadTelemetryBar from '../components/downloads/DownloadTelemetryBar.vue'
import DownloadTaskList from '../components/downloads/DownloadTaskList.vue'
import { isDownloaderUnavailableError, useDownloadsPolling } from '../composables/useDownloadsPolling'
import { useDownloadsActions } from '../composables/useDownloadsActions'
import { calcPercent as calcDownloadPercent, type DownloadTask } from '../utils/downloadFormat'

const { t } = useI18n()
const router = useRouter()

const tasks = ref<DownloadTask[]>([])
const loading = ref(true)
const error = ref('')
const errorStatus = ref<number | null>(null)
const errorCode = ref('')
const searchQuery = ref('')
const currentFilter = ref<'all' | 'downloading' | 'seeding' | 'completed' | 'paused'>('all')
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

const filteredTasks = computed(() => {
  let list = tasks.value
  if (currentFilter.value !== 'all') {
    list = currentFilter.value === 'completed'
      ? list.filter(t => t.complete)
      : list.filter(t => t.display_status === currentFilter.value)
  }
  if (searchQuery.value.trim()) {
    const q = searchQuery.value.trim().toLowerCase()
    list = list.filter(t =>
      t.name.toLowerCase().includes(q) ||
      t.hash.toLowerCase().includes(q) ||
      (t.save_path && t.save_path.toLowerCase().includes(q))
    )
  }
  return list
})

const {
  showDeleteModal,
  taskToDelete,
  deleteLocalFiles,
  deleting,
  deleteError,
  showAddModal,
  addUrl,
  addTitle,
  addSavePath,
  adding,
  addError,
  changingTasks,
  batchActionLoading,
  pauseTask,
  resumeTask,
  openDeleteModal,
  confirmDelete,
  submitNewDownload,
  pauseAllTasks,
  resumeAllTasks,
} = useDownloadsActions({ fetchDownloads, t })

function refreshAll() {
  void fetchDownloads()
  void healthPanel.value?.fetchHealth()
}

function locateTaskByHash(hash: string) {
  currentFilter.value = 'all'
  searchQuery.value = hash.slice(0, 8)
}

function calcPercent(task: DownloadTask) {
  return calcDownloadPercent(task)
}

defineExpose({ calcPercent })

const {
  autoRefresh,
  mountPolling,
  unmountPolling,
} = useDownloadsPolling({
  onPoll: () => void fetchDownloads(),
  isBusy: () => activeReads.value > 0,
})

function handleDownloadModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (showAddModal.value && !adding.value) {
    showAddModal.value = false
    return
  }
  if (showDeleteModal.value && !deleting.value) {
    showDeleteModal.value = false
  }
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
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          @click="pauseAllTasks"
          :disabled="batchActionLoading || changingTasks.size > 0 || !tasks.some(task => task.can_pause)"
        >
          <Pause :size="13" />
          <span>{{ $t('downloads.action.pauseAll') }}</span>
        </button>

        <button
          type="button"
          class="v2-btn v2-btn-sm"
          @click="resumeAllTasks"
          :disabled="batchActionLoading || changingTasks.size > 0 || !tasks.some(task => task.can_resume)"
        >
          <Play :size="13" />
          <span>{{ $t('downloads.action.resumeAll') }}</span>
        </button>

        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="showAddModal = true">
          <Plus :size="14" />
          <span>{{ $t('downloads.action.newDownload') }}</span>
        </button>

        <label class="flex items-center gap-1.5 cursor-pointer text-xs font-medium border border-[var(--v2-border)] bg-[var(--v2-surface-2)] px-2.5 h-[1.9rem] rounded-lg">
          <input type="checkbox" v-model="autoRefresh" class="checkbox checkbox-primary checkbox-xs" />
          <span>4s</span>
        </label>

        <button type="button" class="v2-btn v2-btn-sm" @click="refreshAll" :disabled="activeReads > 0">
          <RefreshCw :size="13" :class="{ 'animate-spin': activeReads > 0 }" />
          <span>{{ $t('downloads.refresh') }}</span>
        </button>
      </div>
    </section>

    <!-- 4 卡实时遥测条 -->
    <DownloadTelemetryBar
      :total-speed-down="totalSpeedDown"
      :total-speed-up="totalSpeedUp"
      :downloading-count="downloadingCount"
      :seeding-count="seedingCount"
      :completed-count="completedCount"
    />

    <!-- qB 队列健康巡检与孤儿清理面板 -->
    <QBHealthPanel
      v-if="!(error && isDownloaderUnconfigured)"
      ref="healthPanel"
      :tasks="tasks"
      @refresh-queue="fetchDownloads"
      @locate-task="locateTaskByHash"
    />

    <!-- 分段筛选与搜索 -->
    <div class="v2-panel p-3 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="inline-flex flex-wrap items-center gap-1 p-1 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)]">
        <button
          v-for="tab in [
            { id: 'all', label: $t('downloads.action.all'), count: tasks.length },
            { id: 'downloading', label: $t('downloads.status.downloading'), count: downloadingCount },
            { id: 'seeding', label: $t('downloads.status.seeding'), count: seedingCount },
            { id: 'completed', label: $t('downloads.status.completed'), count: completedCount },
            { id: 'paused', label: $t('downloads.status.paused'), count: tasks.filter(t => t.display_status === 'paused').length }
          ]"
          :key="tab.id"
          type="button"
          class="px-3 py-1 rounded-lg text-xs font-semibold transition-all cursor-pointer"
          :class="currentFilter === tab.id ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-xs' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
          @click="currentFilter = tab.id as any"
        >
          {{ tab.label }} ({{ tab.count }})
        </button>
      </div>

      <div class="relative w-full sm:w-64">
        <Search :size="14" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
        <input
          v-model="searchQuery"
          type="text"
          :placeholder="$t('downloads.action.search')"
          :aria-label="$t('downloads.action.search')"
          class="v2-input pl-8 h-8 text-xs"
        />
      </div>
    </div>

    <!-- 未配置下载器引导卡 或 普通错误 -->
    <div v-if="error && isDownloaderUnconfigured" class="v2-panel p-8 sm:p-10 text-center space-y-4 border border-amber-500/25">
      <div class="w-12 h-12 rounded-2xl bg-amber-500/15 text-amber-400 flex items-center justify-center mx-auto">
        <Download :size="22" />
      </div>
      <div class="space-y-1 max-w-md mx-auto">
        <h3 class="text-base font-bold text-[var(--v2-ink)]">
          {{ $t('downloadsP6.disconnectedTitle') }}
        </h3>
        <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
          {{ $t('downloadsP6.disconnectedDesc') }}
        </p>
      </div>
      <div class="flex items-center justify-center gap-2.5 pt-1">
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="router.push('/settings?tab=downloader')">
          <Settings :size="14" />
          <span>{{ $t('downloadsP6.configureBtn') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" @click="fetchDownloads">
          <RefreshCw :size="13" />
          <span>{{ $t('downloadsP6.retryBtn') }}</span>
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
      <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="error = ''">
        <X :size="14" />
      </button>
    </div>

    <!-- 加载骨架 -->
    <div v-else-if="loading && tasks.length === 0" class="space-y-3">
      <div v-for="i in 4" :key="i" class="h-20 v2-panel animate-pulse"></div>
    </div>

    <!-- 空状态 -->
    <div v-else-if="filteredTasks.length === 0" class="v2-panel py-14 px-6 text-center space-y-2.5">
      <div class="w-11 h-11 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
        <Download :size="20" />
      </div>
      <h3 class="text-sm font-bold text-[var(--v2-ink)]">
        {{ searchQuery || currentFilter !== 'all' ? $t('downloads.action.noMatches') : $t('downloads.empty.title') }}
      </h3>
      <p class="text-xs text-[var(--v2-ink-muted)]">
        {{ searchQuery || currentFilter !== 'all' ? $t('downloads.action.filterHint') : $t('downloads.empty.desc') }}
      </p>
    </div>

    <!-- 传输队列表格/高密度行 -->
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
