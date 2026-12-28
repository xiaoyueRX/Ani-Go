<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { listView } from '../utils/subscriptionListHistory'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import { ChevronLeft, RefreshCw, AlertTriangle, FileText, FileCheck2 } from 'lucide-vue-next'
import SubscriptionEditModal from '../components/subscription/SubscriptionEditModal.vue'
import SubscriptionDeleteModal from '../components/subscription/SubscriptionDeleteModal.vue'
import StalledCleanupModal from '../components/subscription/StalledCleanupModal.vue'
import SubscriptionDetailCover from '../components/subscription/SubscriptionDetailCover.vue'
import SubscriptionDetailHero from '../components/subscription/SubscriptionDetailHero.vue'
import SubscriptionDetailStalledBanner from '../components/subscription/SubscriptionDetailStalledBanner.vue'
import SubscriptionBulkToolbar from '../components/subscription/SubscriptionBulkToolbar.vue'
import SubscriptionDetailFilters from '../components/subscription/SubscriptionDetailFilters.vue'
import SubscriptionEpisodeTable from '../components/subscription/SubscriptionEpisodeTable.vue'
import { summarizeRules } from '../utils/subscriptionRules'
import {
  useSubscriptionDetailActions,
  type Subscription,
  type Episode,
} from '../composables/useSubscriptionDetailActions'

const route = useRoute()
const router = useRouter()
function returnToList() {
  if (listView(window.history.state?.subscriptionListOrigin, localStorage.getItem('token'))) router.back()
  else router.push('/subscriptions')
}
const id = Number(route.params.id)
const routeParamId = computed(() => route.params.id)

const { t, locale } = useI18n({ useScope: 'global' })

function proxyImage(url: string | undefined): string {
  if (!url) return ''
  if (url.includes('api/proxy/image')) return url
  let target = url
  if (url.startsWith('//')) target = 'https:' + url
  return `/api/proxy/image?url=${encodeURIComponent(target)}`
}

const sub = ref<Subscription | null>(null)
const episodes = ref<Episode[]>([])
const loading = ref(true)
const error = ref('')
const actionError = ref('')
let detailRead = 0
const showEdit = ref(false)
const editDialog = ref<HTMLDialogElement | null>(null)
const updatingEps = ref<Set<number>>(new Set())
const selectedEpisodes = ref<Set<number>>(new Set())
const showBulkActions = ref(false)
const bulkActionLoading = ref(false)

function episodeLabel(ep: Episode): string {
  if (ep.number === 0 && ['movie', 'film', '剧场版', '劇場版'].includes(sub.value?.anime_type?.trim().toLowerCase() ?? '')) {
    return t('detail.logs.unnumbered')
  }
  const season = ep.season === 0 || ep.season > 1 ? `S${ep.season}` : ''
  return `${season}E${ep.number}`
}

function openEditDialog() {
  showEdit.value = true
  editDialog.value?.showModal()
}
function closeEditDialog() {
  showEdit.value = false
  editDialog.value?.close()
}

function clearSelection() {
  selectedEpisodes.value.clear()
  showBulkActions.value = false
}

async function fetchDetail() {
  const sequence = ++detailRead
  loading.value = true
  try {
    const { data } = await request.get(`/subscriptions/${id}`)
    if (sequence !== detailRead) return
    error.value = ''
    sub.value = data.subscription
    episodes.value = data.episodes || []
    const visible = new Set(episodes.value.map(ep => ep.id))
    selectedEpisodes.value = new Set([...selectedEpisodes.value].filter(id => visible.has(id)))
    showBulkActions.value = selectedEpisodes.value.size > 0
  } catch (e: any) {
    if (sequence !== detailRead) return
    error.value = e.response?.data?.error || t('detail.error.load')
    if ([401, 403, 404].includes(e.response?.status)) {
      sub.value = null
      episodes.value = []
      clearSelection()
    }
  } finally {
    if (sequence === detailRead) loading.value = false
  }
}

const {
  boundTaskKey, taskScope, taskCheckFailed, checkingTasks, checkedTasksAt, hasMissingTask,
  episodeTaskState, checkDownloadTasks, fileReport, verifyingFiles, hasOrganizedFiles,
  verifyFiles, restoreFile, recheckResults, recheckCounts, reviewErrors, assignment,
  validAssignment, reviewConfirmation, editAssignment, retryWithAssignment, retryOrganize,
  setEpisodeMark, supplementing, triggerSupplement, showDeleteModal, deleteFiles, deletingSub,
  openDeleteModal, confirmDeleteSub, cleanupStalledModalOpen, cleanupStalledLoading,
  cleanupStalledSubmitting, cleanupStalledMode, cleanupStalledItems, cleanupStalledError,
  openCleanupStalledModal, previewCleanupStalled, confirmCleanupStalled, handleSaveEdit,
  bulkRecheck, bulkUpdateStatus, bulkDeleteEpisodes, addToBlacklist, cleanup,
} = useSubscriptionDetailActions({
  id, routeParamId, sub, episodes, updatingEps, selectedEpisodes, showBulkActions,
  bulkActionLoading, actionError, t, router, fetchDetail, clearSelection, episodeLabel,
  closeEditDialog,
  markDetailSaved: () => {
    ++detailRead
    loading.value = false
  },
  confirmFn: message => confirm(message),
})

const activeRuleBadges = computed(() => (sub.value ? summarizeRules(sub.value) : []))
const progress = computed(() => {
  if (!sub.value || sub.value.total_episodes <= 0) return null
  return Math.min(100, (sub.value.current_episodes / sub.value.total_episodes) * 100)
})

type EpFilterStatus = 'all' | 'needs_review' | 'downloading' | 'organized' | 'failed'
const epStatusFilter = ref<EpFilterStatus>('all')
const epSearchQuery = ref('')

const epFilterCounts = computed(() => {
  const counts: Record<EpFilterStatus, number> = {
    all: episodes.value.length, needs_review: 0, downloading: 0, organized: 0, failed: 0,
  }
  for (const ep of episodes.value) {
    if (ep.status === 'needs_review') counts.needs_review++
    else if (ep.status === 'failed') counts.failed++
    else if (ep.status === 'organized' || ep.status === 'completed') counts.organized++
    else counts.downloading++
  }
  return counts
})

const filteredEpisodes = computed(() => {
  let list = episodes.value
  if (epStatusFilter.value === 'needs_review') list = list.filter(ep => ep.status === 'needs_review')
  else if (epStatusFilter.value === 'failed') list = list.filter(ep => ep.status === 'failed')
  else if (epStatusFilter.value === 'organized') list = list.filter(ep => ep.status === 'organized' || ep.status === 'completed')
  else if (epStatusFilter.value === 'downloading') list = list.filter(ep => !['needs_review', 'failed', 'organized', 'completed'].includes(ep.status))
  const q = epSearchQuery.value.trim().toLowerCase()
  if (q) {
    list = list.filter(ep =>
      (ep.original_name || '').toLowerCase().includes(q)
      || (ep.title || '').toLowerCase().includes(q)
      || (ep.group_name || '').toLowerCase().includes(q)
      || episodeLabel(ep).toLowerCase().includes(q),
    )
  }
  return list
})

const groupedEpisodes = computed(() => {
  const groups: Record<string, Episode[]> = {}
  for (const ep of filteredEpisodes.value) {
    const key = ep.group_name || t('detail.logs.ungrouped')
    if (!groups[key]) groups[key] = []
    groups[key].push(ep)
  }
  return Object.entries(groups).sort(([a], [b]) => {
    if (a === t('detail.logs.ungrouped')) return 1
    if (b === t('detail.logs.ungrouped')) return -1
    return a.localeCompare(b)
  })
})

function toggleEpisodeSelect(epId: number) {
  if (bulkActionLoading.value) return
  if (selectedEpisodes.value.has(epId)) selectedEpisodes.value.delete(epId)
  else selectedEpisodes.value.add(epId)
  showBulkActions.value = selectedEpisodes.value.size > 0
}

function toggleSelectAll(groupEps: Episode[]) {
  if (bulkActionLoading.value) return
  const allSelected = groupEps.every(ep => selectedEpisodes.value.has(ep.id))
  if (allSelected) groupEps.forEach(ep => selectedEpisodes.value.delete(ep.id))
  else groupEps.forEach(ep => selectedEpisodes.value.add(ep.id))
  showBulkActions.value = selectedEpisodes.value.size > 0
}

function clearAssignment() {
  assignment.value = null
}

function refreshVisibleDetail() {
  if (!document.hidden && !loading.value && !showEdit.value && !bulkActionLoading.value && !updatingEps.value.size) {
    void fetchDetail()
  }
}

function handleDetailModalKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (cleanupStalledModalOpen.value && !cleanupStalledSubmitting.value) {
    cleanupStalledModalOpen.value = false
    return
  }
  if (showDeleteModal.value && !deletingSub.value) {
    showDeleteModal.value = false
    return
  }
  if (showEdit.value) closeEditDialog()
}

let refreshTimer: number
onMounted(() => {
  void fetchDetail()
  refreshTimer = window.setInterval(refreshVisibleDetail, 30_000)
  window.addEventListener('focus', refreshVisibleDetail)
  if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
    window.addEventListener('keydown', handleDetailModalKeydown)
  }
  document.addEventListener('visibilitychange', refreshVisibleDetail)
})
onUnmounted(() => {
  cleanup()
  ++detailRead
  window.clearInterval(refreshTimer)
  window.removeEventListener('focus', refreshVisibleDetail)
  if (typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
    window.removeEventListener('keydown', handleDetailModalKeydown)
  }
  document.removeEventListener('visibilitychange', refreshVisibleDetail)
})
</script>

<template>
  <div class="space-y-6 pb-24">
    <!-- 顶部操作导航 -->
    <div class="flex items-center justify-between gap-3">
      <button type="button" class="v2-btn v2-btn-sm" @click="returnToList">
        <ChevronLeft :size="15" />
        <span>{{ t('detail.back') }}</span>
      </button>

      <div class="flex items-center gap-2">
        <button type="button" class="v2-btn v2-btn-sm px-2.5" :aria-label="t('common.refresh')" @click="fetchDetail" :disabled="loading">
          <RefreshCw :size="15" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </div>

    <div v-if="actionError" role="alert" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 px-4 py-3 text-xs font-medium break-words">
      {{ actionError }}
    </div>

    <div v-if="loading && !sub" class="space-y-5" data-testid="subscription-detail-skeleton">
      <section class="v2-panel p-5 sm:p-7 flex flex-col lg:flex-row gap-6 lg:gap-8 animate-pulse">
        <div class="w-full lg:w-52 xl:w-60 shrink-0 flex justify-center lg:justify-start">
          <div class="w-full max-w-[210px] lg:max-w-none aspect-[2/3] rounded-xl bg-[var(--v2-surface-2)]"></div>
        </div>
        <div class="flex-1 min-w-0 space-y-4">
          <div class="h-7 w-2/3 rounded-lg bg-[var(--v2-surface-2)]"></div>
          <div class="flex flex-wrap gap-2">
            <div class="h-5 w-16 rounded-full bg-[var(--v2-surface-2)]"></div>
            <div class="h-5 w-20 rounded-full bg-[var(--v2-surface-2)]"></div>
            <div class="h-5 w-24 rounded-full bg-[var(--v2-surface-2)]"></div>
          </div>
          <div class="space-y-2 pt-2">
            <div class="h-3.5 w-full rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3.5 w-5/6 rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3.5 w-2/3 rounded bg-[var(--v2-surface-2)]"></div>
          </div>
          <div class="flex flex-wrap gap-2 pt-3">
            <div class="h-9 w-28 rounded-lg bg-[var(--v2-surface-2)]"></div>
            <div class="h-9 w-24 rounded-lg bg-[var(--v2-surface-2)]"></div>
          </div>
        </div>
      </section>
      <section class="v2-panel p-5 space-y-3 animate-pulse">
        <div class="h-5 w-40 rounded bg-[var(--v2-surface-2)]"></div>
        <div v-for="i in 4" :key="i" class="h-12 w-full rounded-xl bg-[var(--v2-surface-2)]"></div>
      </section>
    </div>

    <div v-if="error" role="alert" class="max-w-3xl mx-auto">
      <div class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex items-start gap-3">
        <AlertTriangle :size="19" class="shrink-0 mt-0.5" />
        <div class="flex-1 min-w-0">
          <h3 class="font-bold text-sm">{{ t('detail.error.load') }}</h3>
          <p class="text-xs opacity-85 mt-0.5">{{ error }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15" @click="fetchDetail">
          <RefreshCw :size="13" />
          <span>{{ t('common.refresh') }}</span>
        </button>
      </div>
    </div>

    <template v-if="sub">
      <!-- 放映厅作品档案主卡 Hero -->
      <SubscriptionDetailHero
        :sub="sub"
        :cover-backdrop-src="sub.cover_url ? proxyImage(sub.cover_url) : ''"
        :supplementing="supplementing"
        :progress="progress"
        :active-rule-badges="activeRuleBadges"
        @edit="openEditDialog"
        @supplement="triggerSupplement"
        @toggle-enabled="handleSaveEdit({ enabled: !sub.enabled })"
        @delete="openDeleteModal"
      >
        <template #cover>
          <SubscriptionDetailCover
            :id="sub.id"
            :src="sub.cover_url ? proxyImage(sub.cover_url) : ''"
            :alt="sub.title_cn"
          />
        </template>
      </SubscriptionDetailHero>

      <!-- 停滞告警条 -->
      <SubscriptionDetailStalledBanner
        :stalled-episodes="sub.stalled_episodes"
        :stall-timeout-hours="sub.stall_timeout_hours"
        @cleanup="openCleanupStalledModal"
      />

      <!-- 剧集与核验区域 -->
      <div class="space-y-4">
        <!-- 悬浮批量操作栏 -->
        <SubscriptionBulkToolbar
          :show="showBulkActions"
          :disabled="bulkActionLoading || updatingEps.size > 0"
          :selected-count="selectedEpisodes.size"
          :verifying-files="verifyingFiles"
          @verify-selected="verifyFiles('selected')"
          @bulk-recheck="bulkRecheck"
          @bulk-update-status="bulkUpdateStatus"
          @bulk-delete="bulkDeleteEpisodes"
          @add-to-blacklist="addToBlacklist"
          @clear-selection="clearSelection"
        />

        <!-- 标题行与文件/任务核验操作 -->
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-1">
          <div class="flex items-center gap-3">
            <h2 class="text-base sm:text-lg font-bold tracking-tight text-[var(--v2-ink)]">{{ t('detail.logs.title') }}</h2>
            <span class="v2-pill font-mono text-[11px]">{{ t('detail.logs.count', { count: episodes.length }) }}</span>
          </div>

          <div v-if="hasOrganizedFiles || taskScope" class="flex flex-wrap items-center gap-2">
            <button v-if="taskScope" class="v2-btn v2-btn-sm" type="button" @click="checkDownloadTasks" :disabled="checkingTasks">
              <RefreshCw :size="14" :class="{ 'animate-spin': checkingTasks }" />
              <span>{{ t(checkingTasks ? 'detail.tasks.checking' : 'detail.tasks.check') }}</span>
            </button>
            <span v-if="checkedTasksAt" class="text-xs text-[var(--v2-ink-muted)] font-mono">
              {{ t('detail.tasks.checkedAt', { time: new Date(checkedTasksAt).toLocaleTimeString(locale) }) }}
            </span>
            <button v-if="hasOrganizedFiles" type="button" class="v2-btn v2-btn-sm" :disabled="verifyingFiles || bulkActionLoading || updatingEps.size > 0" @click="verifyFiles('organized')">
              <FileCheck2 :size="14" />
              <span>{{ t('detail.files.all') }}</span>
            </button>
          </div>
        </div>

        <p v-if="taskCheckFailed" role="status" class="text-xs text-amber-400 px-1">{{ t('detail.tasks.failed') }}</p>
        <p v-if="hasMissingTask" role="status" class="text-xs text-[var(--v2-ink-muted)] px-1">{{ t('detail.tasks.restoreHelp') }}</p>
        <p v-if="verifyingFiles" role="status" class="text-xs text-[var(--v2-ink-muted)] px-1">{{ t('detail.files.checking') }}</p>

        <!-- 媒体库文件校验报告（<ul><li> 结构供单测直接渲染解析） -->
        <details v-if="fileReport" open class="v2-panel p-4 text-xs sm:text-sm space-y-2">
          <summary class="cursor-pointer font-semibold text-[var(--v2-ink)]" aria-live="polite">
            {{ t('detail.files.result', { count: fileReport.rows.length, time: new Date(fileReport.checkedAt).toLocaleTimeString(locale) }) }}
          </summary>
          <p v-if="fileReport.volumeGuarded === false" class="mt-2 text-xs text-[var(--v2-ink-muted)]">{{ t('detail.files.currentPath') }}</p>
          <p v-if="fileReport.rows.some(row => row.status === 'missing')" class="mt-2 text-xs text-[var(--v2-ink-muted)]">{{ t('detail.files.restoreHelp') }}</p>
          <ul class="mt-2 max-h-60 space-y-1.5 overflow-y-auto break-words">
            <li v-for="row in fileReport.rows" :key="row.id">
              <span class="font-medium">{{ row.name }}</span> · {{ t(`detail.files.${row.status}`) }}
              <template v-if="row.status === 'size_mismatch'"> · {{ t('detail.files.sizes', { expected: row.expected_size?.toLocaleString(locale), actual: row.actual_size?.toLocaleString(locale) }) }}</template>
              <template v-if="row.reason"> · {{ t(`detail.files.reason.${row.reason}`) }}</template>
              <button
                v-if="row.status === 'missing'"
                type="button"
                class="btn btn-outline btn-xs ms-2"
                :disabled="verifyingFiles || bulkActionLoading || updatingEps.has(row.id)"
                @click="restoreFile(row)"
              >
                {{ t(row.restoring ? 'detail.files.restoring' : 'detail.files.restore') }}
              </button>
              <span v-if="row.restoreError" role="alert" class="block text-error">{{ row.restoreError }}</span>
            </li>
          </ul>
        </details>

        <!-- 批量复核结果详情 -->
        <details v-if="recheckResults.length" open class="v2-panel p-4 text-xs sm:text-sm space-y-2">
          <summary class="cursor-pointer font-semibold text-[var(--v2-ink)]">
            <span aria-live="polite">{{ t('detail.bulk.recheckResults', recheckCounts) }}</span>
          </summary>
          <ul class="mt-2 max-h-60 space-y-1 overflow-y-auto break-words">
            <li v-for="result in recheckResults" :key="result.id">
              <span class="font-medium">{{ result.name }}</span> · {{ t(`detail.bulk.${result.status}`) }}<template v-if="result.reason"> · {{ result.reason }}</template>
            </li>
          </ul>
        </details>

        <!-- 剧集状态筛选与关键词过滤 -->
        <SubscriptionDetailFilters
          v-if="episodes.length > 0"
          :status-filter="epStatusFilter"
          :search-query="epSearchQuery"
          :counts="epFilterCounts"
          @update:status-filter="epStatusFilter = $event"
          @update:search-query="epSearchQuery = $event"
        />

        <!-- 无剧集空状态 -->
        <div v-if="episodes.length === 0" class="v2-panel py-16 flex flex-col items-center justify-center gap-3 text-center">
          <div class="w-12 h-12 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-subtle)] flex items-center justify-center">
            <FileText :size="24" />
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.logs.empty') }}</p>
        </div>

        <div v-else-if="filteredEpisodes.length === 0" class="v2-panel py-12 flex flex-col items-center justify-center gap-3 text-center">
          <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.filter.noMatch') }}</p>
          <button type="button" class="v2-btn v2-btn-sm" @click="epStatusFilter = 'all'; epSearchQuery = ''">
            {{ t('detail.filter.reset') }}
          </button>
        </div>

        <!-- 按字幕组分组的原生可折叠剧集面板 -->
        <SubscriptionEpisodeTable
          v-else
          :grouped-episodes="groupedEpisodes"
          :selected-episodes="selectedEpisodes"
          :bulk-action-loading="bulkActionLoading"
          :updating-eps="updatingEps"
          :review-errors="reviewErrors"
          :assignment="assignment"
          :valid-assignment="validAssignment"
          :checking-tasks="checkingTasks"
          :episode-label="episodeLabel"
          :review-confirmation="reviewConfirmation"
          :episode-task-state="episodeTaskState"
          :bound-task-key="boundTaskKey"
          :toggle-select-all="toggleSelectAll"
          :toggle-episode-select="toggleEpisodeSelect"
          :set-episode-mark="setEpisodeMark"
          :retry-organize="retryOrganize"
          :retry-with-assignment="retryWithAssignment"
          :edit-assignment="editAssignment"
          :clear-assignment="clearAssignment"
        />
      </div>

      <!-- 编辑订阅弹窗 -->
      <SubscriptionEditModal
        :show="showEdit"
        :sub="sub"
        @save="handleSaveEdit"
        @close="closeEditDialog"
      />

      <!-- 删除订阅确认弹窗 -->
      <SubscriptionDeleteModal
        :open="showDeleteModal"
        :title="sub.title_cn"
        :delete-files="deleteFiles"
        :deleting="deletingSub"
        @update:delete-files="deleteFiles = $event"
        @close="showDeleteModal = false"
        @confirm="confirmDeleteSub"
      />

      <!-- 残留停滞剧集核销清理 Modal -->
      <StalledCleanupModal
        :open="cleanupStalledModalOpen"
        :mode="cleanupStalledMode"
        :loading="cleanupStalledLoading"
        :submitting="cleanupStalledSubmitting"
        :items="cleanupStalledItems"
        :error="cleanupStalledError"
        @update:mode="cleanupStalledMode = $event"
        @preview="previewCleanupStalled"
        @close="cleanupStalledModalOpen = false"
        @confirm="confirmCleanupStalled"
      />
    </template>
  </div>
</template>
