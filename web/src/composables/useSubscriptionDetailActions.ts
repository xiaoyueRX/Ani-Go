import { ref, computed, watch, type Ref, type ComputedRef } from 'vue'
import type { Router } from 'vue-router'
import request from '../utils/request'

export interface Subscription {
  id: number; title_cn: string; title_en: string; title_jp: string
  year: number; season: number; bangumi_id: string; subgroup_name: string
  metadata_id: string; metadata_provider: string; cover_url: string
  description: string; anime_type: string
  total_episodes: number; current_episodes: number; stalled_episodes: number
  enabled: boolean; completed: boolean
  rss_url?: string
  filter_json: string; custom_path: string
  created_at: string; updated_at: string
  avatar_url?: string
  excluded_keywords?: string
  skip_bulk_update?: boolean
  allowed_subgroups?: string
  stall_timeout_hours: number
}

export interface Episode {
  id: number; subscription_id: number; season: number; number: number
  title: string; status: string; manual_status?: string; torrent_hash: string; torrent_url: string
  original_name: string; final_path: string; file_size: number
  is_stalled: boolean; group_name?: string
  review_reason?: string; review_kind?: string; source_file?: string
  can_retry_organize?: boolean; can_assign_episode?: boolean; can_confirm_movie?: boolean
  download_started_at: string; created_at: string
}

export type ReviewCorrection = { season: number; number: number } | { confirm_movie: true }
export interface RecheckResult {
  id: number
  name: string
  status: 'queued' | 'failed' | 'skipped'
  reason?: string
}

export type FileStatus = 'size_matches' | 'present' | 'empty' | 'size_mismatch' | 'missing' | 'unverified' | 'not_applicable'
export interface FileVerification {
  id: number
  status: FileStatus
  reason?: 'path' | 'library_unavailable' | 'volume_unavailable' | 'file_type' | 'access'
  expected_size?: number
  actual_size?: number
}
export type FileReportRow = Omit<FileVerification, 'status'> & {
  name: string; status: FileStatus | 'request_failed'; restoring?: boolean; restoreError?: string
}
export type TaskState = 'present' | 'missing' | 'unknown'
export interface StalledCleanupItem {
  id: number
  season: number
  number: number
  title: string
  status: string
  reason: 'superseded' | 'stalled' | string
}

export interface UseSubscriptionDetailActionsOptions {
  id: number
  routeParamId: ComputedRef<string | string[] | undefined>
  sub: Ref<Subscription | null>
  episodes: Ref<Episode[]>
  updatingEps: Ref<Set<number>>
  selectedEpisodes: Ref<Set<number>>
  showBulkActions: Ref<boolean>
  bulkActionLoading: Ref<boolean>
  actionError: Ref<string>
  t: (key: string, params?: Record<string, any>) => string
  router: Router
  fetchDetail: () => Promise<void>
  clearSelection: () => void
  episodeLabel: (ep: Episode) => string
  closeEditDialog: () => void
  markDetailSaved: () => void
  confirmFn: (message: string) => boolean
  alertFn?: (message: string) => void
}

export function useSubscriptionDetailActions(opts: UseSubscriptionDetailActionsOptions) {
  const {
    id,
    routeParamId,
    sub,
    episodes,
    updatingEps,
    selectedEpisodes,
    showBulkActions,
    bulkActionLoading,
    actionError,
    t,
    router,
    fetchDetail,
    clearSelection,
    episodeLabel,
    closeEditDialog,
    markDetailSaved,
    confirmFn,
    alertFn = (msg: string) => window.alert?.(msg),
  } = opts

  function boundTaskKey(ep: Episode) {
    if (ep.status !== 'downloading' && ep.status !== 'downloaded') return ''
    const key = ep.torrent_hash?.trim().toLowerCase() || ''
    return key.startsWith('url:') ? '' : key
  }

  const taskScope = computed(() => [...new Set(episodes.value.map(boundTaskKey).filter(Boolean))].sort().join(','))
  const taskStates = ref<Record<string, TaskState>>({})
  const taskCheckFailed = ref(false)
  const checkingTasks = ref(false)
  const checkedTasksAt = ref(0)
  const hasMissingTask = computed(() => Object.values(taskStates.value).includes('missing'))
  let taskRequest: AbortController | undefined

  function episodeTaskState(ep: Episode) {
    return taskStates.value[boundTaskKey(ep)]
  }

  async function checkDownloadTasks() {
    taskRequest?.abort()
    const controller = new AbortController()
    taskRequest = controller
    taskStates.value = {}
    taskCheckFailed.value = false
    checkedTasksAt.value = 0
    checkingTasks.value = !!taskScope.value
    if (!checkingTasks.value) return
    try {
      const { data } = await request.get(`/subscriptions/${id}/download-tasks`, { signal: controller.signal })
      if (!controller.signal.aborted) {
        if (!data?.tasks || typeof data.tasks !== 'object' || Array.isArray(data.tasks)) {
          taskCheckFailed.value = true
          return
        }
        taskStates.value = data.tasks
        checkedTasksAt.value = Date.now()
      }
    } catch {
      if (!controller.signal.aborted) taskCheckFailed.value = true
    } finally {
      if (!controller.signal.aborted) checkingTasks.value = false
    }
  }

  watch(taskScope, () => { void checkDownloadTasks() })

  const fileReport = ref<{ rows: FileReportRow[]; checkedAt: number; volumeGuarded: boolean | null } | null>(null)
  const verifyingFiles = ref(false)
  const hasOrganizedFiles = computed(() => episodes.value.some(ep => ep.status === 'organized'))
  const fileScope = computed(() => [routeParamId.value, ...selectedEpisodes.value].join(','))
  let verificationRequest: AbortController | undefined
  let verifiedScope = ''

  function clearFileReport() {
    verificationRequest?.abort()
    verificationRequest = undefined
    verifyingFiles.value = false
    fileReport.value = null
  }

  watch(fileScope, scope => {
    if (scope !== verifiedScope) clearFileReport()
  })

  const recheckResults = ref<RecheckResult[]>([])
  const recheckCounts = computed(() => {
    const counts = { queued: 0, failed: 0, skipped: 0 }
    for (const result of recheckResults.value) counts[result.status]++
    return counts
  })
  const reviewErrors = ref<Record<number, string>>({})
  const assignment = ref<{ id: number; sourceFile: string; season: number | ''; number: number | '' } | null>(null)
  const validAssignment = computed(() => {
    if (!assignment.value) return false
    const { season, number } = assignment.value
    return typeof season === 'number' && Number.isInteger(season) && season >= 0 && season <= 99 &&
      typeof number === 'number' && number > 0 && number <= 2000
  })

  function reviewConfirmation(ep: Episode) {
    if (ep.status !== 'needs_review' || !ep.source_file) return
    if (ep.review_kind === 'episode_identity' && ep.can_assign_episode) return 'assign'
    if (ep.review_kind === 'movie_selection' && ep.can_confirm_movie) return 'movie'
  }

  function editAssignment(ep: Episode) {
    if (reviewConfirmation(ep) !== 'assign' || !ep.source_file || updatingEps.value.has(ep.id) || bulkActionLoading.value) return
    assignment.value = { id: ep.id, sourceFile: ep.source_file, season: ep.season, number: ep.number > 0 ? ep.number : '' }
  }

  async function queueOrganization(ep: Episode, correction?: ReviewCorrection) {
    delete reviewErrors.value[ep.id]
    const { data } = await request.post(`/episodes/${ep.id}/retry-organize`, correction)
    const current = episodes.value.find(row => row.id === ep.id)
    if (current) {
      current.status = data.status
      current.review_reason = ''
      if (correction && 'season' in correction) Object.assign(current, correction)
    }
    if (assignment.value?.id === ep.id) assignment.value = null
  }

  async function retryOrganize(ep: Episode, correction?: ReviewCorrection) {
    if (ep.status !== 'needs_review' || updatingEps.value.has(ep.id) || bulkActionLoading.value) return
    if (correction) {
      if (reviewConfirmation(ep) !== ('confirm_movie' in correction ? 'movie' : 'assign')) return
    } else if (!ep.can_retry_organize) return
    updatingEps.value.add(ep.id)
    actionError.value = ''
    try {
      await queueOrganization(ep, correction)
      await fetchDetail()
    } catch (e: any) {
      const message = e.response?.data?.error || t(!correction && ep.review_kind ? 'detail.review.recheckFailed' : 'detail.review.failed')
      if ([404, 409].includes(e.response?.status)) await fetchDetail()
      if (episodes.value.some(row => row.id === ep.id && row.status === 'needs_review')) reviewErrors.value[ep.id] = message
      else actionError.value = message
    } finally {
      updatingEps.value.delete(ep.id)
    }
  }

  async function retryWithAssignment(ep: Episode) {
    const draft = assignment.value
    if (!ep.can_assign_episode || !draft || ep.id !== draft.id || ep.source_file !== draft.sourceFile || !validAssignment.value) return
    await retryOrganize(ep, { season: Number(draft.season), number: Number(draft.number) })
  }

  async function setEpisodeMark(ep: Episode, event: Event) {
    const select = event.target as HTMLSelectElement
    const mark = select.value
    select.value = ep.manual_status || ''
    if (updatingEps.value.has(ep.id) || bulkActionLoading.value || mark === select.value) return
    updatingEps.value.add(ep.id)
    actionError.value = ''
    try {
      const { data } = await request.put(`/episodes/${ep.id}/status`, { status: mark })
      ep.manual_status = data.manual_status
      await fetchDetail()
    } catch (e: any) {
      actionError.value = e.response?.data?.error || t('detail.error.update')
    } finally {
      updatingEps.value.delete(ep.id)
    }
  }

  const supplementing = ref(false)
  const showDeleteModal = ref(false)
  const deleteFiles = ref(false)
  const deletingSub = ref(false)

  async function triggerSupplement() {
    if (supplementing.value) return
    supplementing.value = true
    actionError.value = ''
    try {
      await request.post(`/subscriptions/${id}/trigger-supplement`)
      window.showToast?.(t('detail.actions.supplementTriggered'), 'success')
      await fetchDetail()
    } catch (e: any) {
      actionError.value = e.response?.data?.error || t('detail.actions.supplementFailed')
    } finally {
      supplementing.value = false
    }
  }

  function openDeleteModal() {
    deleteFiles.value = false
    showDeleteModal.value = true
  }

  const cleanupStalledModalOpen = ref(false)
  const cleanupStalledLoading = ref(false)
  const cleanupStalledSubmitting = ref(false)
  const cleanupStalledMode = ref<'all_stalled' | 'mark_failed'>('all_stalled')
  const cleanupStalledItems = ref<StalledCleanupItem[]>([])
  const cleanupStalledError = ref('')

  async function previewCleanupStalled() {
    if (!sub.value) return
    cleanupStalledLoading.value = true
    cleanupStalledError.value = ''
    try {
      const { data } = await request.post(`/subscriptions/${sub.value.id}/episodes/cleanup-stalled`, {
        dry_run: true,
        mode: cleanupStalledMode.value,
      })
      cleanupStalledItems.value = data?.items || []
    } catch (e: any) {
      cleanupStalledError.value = e?.response?.data?.error || t('detail.stalledCleanup.previewError')
      cleanupStalledItems.value = []
    } finally {
      cleanupStalledLoading.value = false
    }
  }

  async function openCleanupStalledModal() {
    if (!sub.value) return
    cleanupStalledModalOpen.value = true
    cleanupStalledMode.value = 'all_stalled'
    cleanupStalledError.value = ''
    await previewCleanupStalled()
  }

  async function confirmCleanupStalled() {
    if (!sub.value || cleanupStalledSubmitting.value || cleanupStalledItems.value.length === 0) return
    cleanupStalledSubmitting.value = true
    cleanupStalledError.value = ''
    try {
      const { data } = await request.post(`/subscriptions/${sub.value.id}/episodes/cleanup-stalled`, {
        dry_run: false,
        mode: cleanupStalledMode.value,
      })
      const count = cleanupStalledMode.value === 'mark_failed'
        ? Number(data?.marked_count ?? 0)
        : Number(data?.cleaned_count ?? 0)
      window.showToast?.(
        cleanupStalledMode.value === 'mark_failed'
          ? t('detail.stalledCleanup.doneMarked', { count })
          : t('detail.stalledCleanup.doneDeleted', { count }),
        'success',
      )
      cleanupStalledModalOpen.value = false
      await fetchDetail()
    } catch (e: any) {
      cleanupStalledError.value = e?.response?.data?.error || t('detail.stalledCleanup.error')
    } finally {
      cleanupStalledSubmitting.value = false
    }
  }

  async function confirmDeleteSub() {
    if (deletingSub.value) return
    deletingSub.value = true
    actionError.value = ''
    try {
      await request.delete(`/subscriptions/${id}`, { params: { delete_files: deleteFiles.value } })
      showDeleteModal.value = false
      window.showToast?.(t('detail.deleteModal.success'), 'success')
      router.push('/subscriptions')
    } catch (e: any) {
      actionError.value = e.response?.data?.error || t('detail.deleteModal.failed')
      showDeleteModal.value = false
    } finally {
      deletingSub.value = false
    }
  }

  async function handleSaveEdit(updated: Record<string, any>) {
    try {
      const prev = sub.value
      const { data } = await request.put(`/subscriptions/${id}`, updated)
      markDetailSaved()
      sub.value = {
        ...data,
        current_episodes: data?.current_episodes || prev?.current_episodes || 0,
        stalled_episodes: data?.stalled_episodes || prev?.stalled_episodes || 0,
      }
      closeEditDialog()
      void fetchDetail()
      return true
    } catch (e: any) {
      alertFn(e.response?.data?.error || t('detail.error.update'))
      return false
    }
  }

  function checkFileIds(ids: number[], signal?: AbortSignal) {
    return request.post<{ results: FileVerification[]; volume_guarded: boolean }>(
      `/subscriptions/${id}/verify-files`, { ids }, { signal },
    )
  }

  async function verifyFiles(mode: 'organized' | 'selected') {
    if (verifyingFiles.value || bulkActionLoading.value || updatingEps.value.size) return
    const items = episodes.value.filter(ep => mode === 'organized' ? ep.status === 'organized' : selectedEpisodes.value.has(ep.id))
    if (!items.length) return
    const controller = new AbortController()
    verificationRequest = controller
    verifiedScope = fileScope.value
    verifyingFiles.value = true
    fileReport.value = null
    const rows: FileReportRow[] = []
    const statusRank: Record<string, number> = {
      size_matches: 7,
      size_mismatch: 6,
      missing: 5,
      empty: 4,
      present: 3,
      unverified: 2,
      not_applicable: 1,
      request_failed: 0,
    }
    const seenPathIdx = new Map<string, number>()
    let volumeGuarded: boolean | null = null
    try {
      for (let start = 0; start < items.length; start += 100) {
        if (controller.signal.aborted || fileScope.value !== verifiedScope) return
        const batch = items.slice(start, start + 100)
        let results: FileVerification[] = []
        try {
          const { data } = await checkFileIds(batch.map(ep => ep.id), controller.signal)
          results = data.results ?? []
          if (typeof data.volume_guarded === 'boolean') volumeGuarded = volumeGuarded !== false && data.volume_guarded
        } catch {
          if (controller.signal.aborted) return
        }
        for (const [index, ep] of batch.entries()) {
          const name = (ep.final_path || ep.source_file || ep.original_name || ep.title || '').split(/[\\/]/).pop() || episodeLabel(ep)
          const result = results[index]
          const row: FileReportRow = result?.id === ep.id ? { ...result, name } : { id: ep.id, name, status: 'request_failed' }
          const normPath = mode === 'organized' ? (ep.final_path || '').trim().toLowerCase() : ''
          if (normPath) {
            const prevIdx = seenPathIdx.get(normPath)
            if (prevIdx !== undefined) {
              const prev = rows[prevIdx]
              if (prev && (statusRank[row.status] ?? 0) > (statusRank[prev.status] ?? 0)) {
                rows[prevIdx] = row
              }
              continue
            }
            seenPathIdx.set(normPath, rows.length)
          }
          rows.push(row)
        }
      }
      if (!controller.signal.aborted && fileScope.value === verifiedScope) {
        fileReport.value = { rows, checkedAt: Date.now(), volumeGuarded }
      }
    } finally {
      if (verificationRequest === controller) {
        verificationRequest = undefined
        verifyingFiles.value = false
      }
    }
  }

  async function restoreFile(row: FileReportRow) {
    const report = fileReport.value
    if (!report?.rows.includes(row) || fileScope.value !== verifiedScope || row.status !== 'missing' ||
        updatingEps.value.has(row.id) || verifyingFiles.value || bulkActionLoading.value) return
    const unmarked = report.volumeGuarded !== true
    if (unmarked && !confirmFn(t('detail.files.confirmVolume', { name: row.name }))) return

    updatingEps.value.add(row.id)
    row.restoring = true
    delete row.restoreError
    let restored = false
    try {
      const { data } = await request.post<{ restored: boolean }>(`/subscriptions/${id}/episodes/${row.id}/restore-file`,
        { confirm_unmarked_volume: unmarked })
      if (data?.restored !== true) throw new Error()
      restored = true
      if (fileReport.value !== report || fileScope.value !== verifiedScope) return
      const { data: checked } = await checkFileIds([row.id])
      const result = checked.results?.[0]
      if (result?.id !== row.id) throw new Error()
      Object.assign(row, result)
      if (checked.volume_guarded === false) report.volumeGuarded = false
    } catch (e: any) {
      if (restored) {
        row.status = 'request_failed'
        row.restoreError = t('detail.files.restoredCheckFailed')
      } else {
        row.restoreError = e.response?.data?.error || t('detail.files.restoreFailed')
      }
    } finally {
      row.restoring = false
      updatingEps.value.delete(row.id)
    }
  }

  function recheckSkipReason(ep: Episode) {
    if (ep.status !== 'needs_review') return t('detail.bulk.notInReview')
    if (ep.review_kind === 'episode_identity') return t('detail.bulk.needsAssignment')
    if (ep.review_kind === 'movie_selection') return t('detail.bulk.needsConfirmation')
    if (ep.review_kind || !ep.can_retry_organize) return t('detail.bulk.recheckUnavailable')
  }

  async function bulkRecheck() {
    if (!selectedEpisodes.value.size || bulkActionLoading.value || updatingEps.value.size) return
    const selected = episodes.value.filter(ep => selectedEpisodes.value.has(ep.id))
    bulkActionLoading.value = true
    actionError.value = ''
    const results: RecheckResult[] = []
    try {
      for (const ep of selected) {
        const item = { id: ep.id, name: ep.source_file || ep.original_name || ep.title || episodeLabel(ep) }
        const reason = recheckSkipReason(ep)
        if (reason) {
          results.push({ ...item, status: 'skipped', reason })
          continue
        }
        try {
          await queueOrganization(ep)
          results.push({ ...item, status: 'queued' })
          selectedEpisodes.value.delete(ep.id)
        } catch (e: any) {
          results.push({ ...item, status: 'failed', reason: e.response?.data?.error || t('detail.review.recheckFailed') })
        }
      }
      recheckResults.value = results
      showBulkActions.value = selectedEpisodes.value.size > 0
      if (results.some(result => result.status !== 'skipped')) await fetchDetail()
    } finally {
      bulkActionLoading.value = false
    }
  }

  async function bulkUpdateStatus(newStatus: string) {
    if (!selectedEpisodes.value.size || bulkActionLoading.value || updatingEps.value.size) return
    const ids = [...selectedEpisodes.value]
    bulkActionLoading.value = true
    actionError.value = ''
    try {
      const failures = new Set<number>()
      for (const epId of ids) {
        try {
          await request.put(`/episodes/${epId}/status`, { status: newStatus })
        } catch {
          failures.add(epId)
        }
      }
      selectedEpisodes.value = failures
      showBulkActions.value = failures.size > 0
      if (failures.size) actionError.value = t('detail.error.partialUpdate', { count: failures.size, total: ids.length })
      await fetchDetail()
    } finally {
      bulkActionLoading.value = false
    }
  }

  async function bulkDeleteEpisodes(deleteFilesFlag: boolean) {
    if (!selectedEpisodes.value.size || bulkActionLoading.value || updatingEps.value.size) return
    if (!confirmFn(t(deleteFilesFlag ? 'detail.bulk.confirmFiles' : 'detail.bulk.confirmRecords', { count: selectedEpisodes.value.size }))) return

    bulkActionLoading.value = true
    try {
      const ids = Array.from(selectedEpisodes.value)
      await request.post(`/subscriptions/${id}/episodes/batch-delete`, { ids, delete_files: deleteFilesFlag })
      await fetchDetail()
      clearSelection()
    } catch (e: any) {
      await fetchDetail()
      actionError.value = e.response?.data?.error || t('detail.error.update')
    } finally {
      bulkActionLoading.value = false
    }
  }

  async function addToBlacklist() {
    if (!selectedEpisodes.value.size || !sub.value || bulkActionLoading.value || updatingEps.value.size) return

    const selectedEps = episodes.value.filter(ep => selectedEpisodes.value.has(ep.id))
    const keywords = new Set<string>()

    selectedEps.forEach(ep => {
      const name = ep.original_name || ep.title
      const parts = name.split(/[\s.\-_[\]()]+/)
      parts.forEach(p => {
        if (p.length > 3 && !/^\d+$/.test(p)) {
          keywords.add(p.toLowerCase())
        }
      })
    })

    let currentExcluded: string[] = []
    if (sub.value.excluded_keywords) {
      try {
        const parsed = JSON.parse(sub.value.excluded_keywords)
        if (Array.isArray(parsed)) currentExcluded = parsed
      } catch {
        currentExcluded = []
      }
    }
    const merged = Array.from(new Set([...currentExcluded, ...keywords]))

    try {
      bulkActionLoading.value = true
      if (!await handleSaveEdit({ excluded_keywords: JSON.stringify(merged) })) return
      window.showToast?.(t('detail.bulk.blocked', { count: merged.length - new Set(currentExcluded).size }), 'success')
      clearSelection()
    } catch (e: any) {
      actionError.value = e.response?.data?.error || t('detail.error.update')
    } finally {
      bulkActionLoading.value = false
    }
  }

  function cleanup() {
    taskRequest?.abort()
    clearFileReport()
  }

  return {
    boundTaskKey,
    taskScope,
    taskCheckFailed,
    checkingTasks,
    checkedTasksAt,
    hasMissingTask,
    episodeTaskState,
    checkDownloadTasks,
    fileReport,
    verifyingFiles,
    hasOrganizedFiles,
    clearFileReport,
    verifyFiles,
    restoreFile,
    recheckResults,
    recheckCounts,
    reviewErrors,
    assignment,
    validAssignment,
    reviewConfirmation,
    editAssignment,
    retryWithAssignment,
    queueOrganization,
    retryOrganize,
    setEpisodeMark,
    supplementing,
    triggerSupplement,
    showDeleteModal,
    deleteFiles,
    deletingSub,
    openDeleteModal,
    confirmDeleteSub,
    cleanupStalledModalOpen,
    cleanupStalledLoading,
    cleanupStalledSubmitting,
    cleanupStalledMode,
    cleanupStalledItems,
    cleanupStalledError,
    openCleanupStalledModal,
    previewCleanupStalled,
    confirmCleanupStalled,
    handleSaveEdit,
    bulkRecheck,
    bulkUpdateStatus,
    bulkDeleteEpisodes,
    addToBlacklist,
    cleanup,
  }
}
