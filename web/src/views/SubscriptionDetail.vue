<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { listView } from '../utils/subscriptionListHistory'
import { useI18n } from 'vue-i18n'
import { ChevronLeft, RefreshCw, AlertTriangle, FileText } from 'lucide-vue-next'
import SubscriptionEditModal from '../components/subscription/SubscriptionEditModal.vue'
import SubscriptionDeleteModal from '../components/subscription/SubscriptionDeleteModal.vue'
import StalledCleanupModal from '../components/subscription/StalledCleanupModal.vue'
import SubscriptionDetailCover from '../components/subscription/SubscriptionDetailCover.vue'
import SubscriptionDetailHero from '../components/subscription/SubscriptionDetailHero.vue'
import SubscriptionDetailStalledBanner from '../components/subscription/SubscriptionDetailStalledBanner.vue'
import SubscriptionBulkToolbar from '../components/subscription/SubscriptionBulkToolbar.vue'
import SubscriptionDetailFilters from '../components/subscription/SubscriptionDetailFilters.vue'
import SubscriptionEpisodeTable from '../components/subscription/SubscriptionEpisodeTable.vue'
import SubscriptionDetailSkeleton from '../components/subscription/SubscriptionDetailSkeleton.vue'
import SubscriptionDetailLogsHeader from '../components/subscription/SubscriptionDetailLogsHeader.vue'
import {
  useSubscriptionDetailActions,
  type Subscription,
  type Episode,
} from '../composables/useSubscriptionDetailActions'
import { useSubscriptionDetailState } from '../composables/useSubscriptionDetailState'

const route = useRoute()
const router = useRouter()
function returnToList() {
  if (listView(window.history.state?.subscriptionListOrigin, localStorage.getItem('token'))) router.back()
  else router.push('/subscriptions')
}
const id = Number(route.params.id)
const routeParamId = computed(() => route.params.id)
const { t, locale } = useI18n({ useScope: 'global' })

const sub = ref<Subscription | null>(null)
const episodes = ref<Episode[]>([])
const loading = ref(true)
const error = ref('')
const actionError = ref('')
const showEdit = ref(false)
const editDialog = ref<HTMLDialogElement | null>(null)
const updatingEps = ref<Set<number>>(new Set())
const selectedEpisodes = ref<Set<number>>(new Set())
const showBulkActions = ref(false)
const bulkActionLoading = ref(false)

function openEditDialog() {
  showEdit.value = true
  editDialog.value?.showModal()
}
function closeEditDialog() {
  showEdit.value = false
  editDialog.value?.close()
}

const {
  proxyImage, episodeLabel, clearSelection, fetchDetail, markDetailSaved, invalidateDetailRead,
  activeRuleBadges, progress, epStatusFilter, epSearchQuery, epFilterCounts,
  filteredEpisodes, groupedEpisodes, toggleEpisodeSelect, toggleSelectAll, refreshVisibleDetail,
} = useSubscriptionDetailState({
  id, t, sub, episodes, loading, error, showEdit, updatingEps,
  selectedEpisodes, showBulkActions, bulkActionLoading,
})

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
  closeEditDialog, markDetailSaved,
  confirmFn: message => confirm(message),
})

function clearAssignment() {
  assignment.value = null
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
  invalidateDetailRead()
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

    <SubscriptionDetailSkeleton v-if="loading && !sub" data-testid="subscription-detail-skeleton" class="space-y-5 animate-pulse" />

    <div v-if="error" role="alert" class="max-w-3xl mx-auto">
      <div class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex items-start gap-3">
        <AlertTriangle :size="19" class="shrink-0 mt-0.5" />
        <div class="flex-1 min-w-0">
          <h3 class="font-bold text-sm">{{ t('detail.error.load') }}</h3>
          <p class="text-xs opacity-85 mt-0.5 break-words">{{ error }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15" @click="fetchDetail">
          <RefreshCw :size="13" />
          <span>{{ t('common.refresh') }}</span>
        </button>
      </div>
    </div>

    <template v-if="sub">
      <SubscriptionDetailHero
        :sub="sub" :cover-backdrop-src="sub.cover_url ? proxyImage(sub.cover_url) : ''"
        :supplementing="supplementing" :progress="progress" :active-rule-badges="activeRuleBadges"
        @edit="openEditDialog" @supplement="triggerSupplement"
        @toggle-enabled="handleSaveEdit({ enabled: !sub.enabled })" @delete="openDeleteModal"
      >
        <template #cover>
          <SubscriptionDetailCover :id="sub.id" :src="sub.cover_url ? proxyImage(sub.cover_url) : ''" :alt="sub.title_cn" />
        </template>
      </SubscriptionDetailHero>

      <SubscriptionDetailStalledBanner
        :stalled-episodes="sub.stalled_episodes" :stall-timeout-hours="sub.stall_timeout_hours"
        @cleanup="openCleanupStalledModal"
      />

      <div class="space-y-4">
        <SubscriptionBulkToolbar
          :show="showBulkActions" :disabled="bulkActionLoading || updatingEps.size > 0"
          :selected-count="selectedEpisodes.size" :verifying-files="verifyingFiles"
          @verify-selected="verifyFiles('selected')" @bulk-recheck="bulkRecheck"
          @bulk-update-status="bulkUpdateStatus" @bulk-delete="bulkDeleteEpisodes"
          @add-to-blacklist="addToBlacklist" @clear-selection="clearSelection"
        />

        <SubscriptionDetailLogsHeader
          :episodes-count="episodes.length" :has-organized-files="hasOrganizedFiles"
          :task-scope="taskScope" :checking-tasks="checkingTasks" :checked-tasks-at="checkedTasksAt"
          :verifying-files="verifyingFiles" :disabled="verifyingFiles || bulkActionLoading || updatingEps.size > 0"
          :task-check-failed="taskCheckFailed" :has-missing-task="hasMissingTask"
          @check-tasks="checkDownloadTasks" @verify-organized="verifyFiles('organized')"
        />

        <details v-if="fileReport" open class="v2-panel p-4 text-xs sm:text-sm space-y-2">
          <summary class="cursor-pointer font-semibold text-[var(--v2-ink)]" aria-live="polite">
            {{ t('detail.files.result', { count: fileReport.rows.length, time: new Date(fileReport.checkedAt).toLocaleTimeString(locale) }) }}
          </summary>
          <p v-if="fileReport.volumeGuarded === false" class="mt-2 text-xs text-[var(--v2-ink-muted)]">{{ t('detail.files.currentPath') }}</p>
          <p v-if="fileReport.rows.some(row => row.status === 'missing')" class="mt-2 text-xs text-[var(--v2-ink-muted)]">{{ t('detail.files.restoreHelp') }}</p>
          <ul class="mt-2 max-h-60 space-y-1.5 overflow-y-auto break-all">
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

        <details v-if="recheckResults.length" open class="v2-panel p-4 text-xs sm:text-sm space-y-2">
          <summary class="cursor-pointer font-semibold text-[var(--v2-ink)]">
            <span aria-live="polite">{{ t('detail.bulk.recheckResults', recheckCounts) }}</span>
          </summary>
          <ul class="mt-2 max-h-60 space-y-1 overflow-y-auto break-all">
            <li v-for="result in recheckResults" :key="result.id">
              <span class="font-medium">{{ result.name }}</span> · {{ t(`detail.bulk.${result.status}`) }}<template v-if="result.reason"> · {{ result.reason }}</template>
            </li>
          </ul>
        </details>

        <SubscriptionDetailFilters
          v-if="episodes.length > 0"
          :status-filter="epStatusFilter"
          :search-query="epSearchQuery"
          :counts="epFilterCounts"
          @update:status-filter="epStatusFilter = $event"
          @update:search-query="epSearchQuery = $event"
        />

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

      <SubscriptionEditModal
        :show="showEdit"
        :sub="sub"
        @save="handleSaveEdit"
        @close="closeEditDialog"
      />

      <SubscriptionDeleteModal
        :open="showDeleteModal"
        :title="sub.title_cn"
        :delete-files="deleteFiles"
        :deleting="deletingSub"
        @update:delete-files="deleteFiles = $event"
        @close="showDeleteModal = false"
        @confirm="confirmDeleteSub"
      />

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
