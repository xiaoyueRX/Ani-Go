import { ref, computed, type Ref } from 'vue'
import request from '../utils/request'

export interface DeletableSubscription {
  id: number
  title_cn: string
}

export interface UseSubscriptionsDeleteQueueOptions<T extends DeletableSubscription> {
  subs: Ref<T[]>
  error: Ref<string>
  t: (key: string, params?: Record<string, any>) => string
}

export const UNDO_TIMEOUT_SECONDS = 15

export function useSubscriptionsDeleteQueue<T extends DeletableSubscription>(
  options: UseSubscriptionsDeleteQueueOptions<T>
) {
  const { subs, error, t } = options

  const batchDeleteMode = ref(false)
  const batchDeleteSelected = ref<Set<number>>(new Set())

  const undoBarVisible = ref(false)
  const remainingSeconds = ref(UNDO_TIMEOUT_SECONDS)
  let undoInterval: ReturnType<typeof setInterval> | null = null

  const deleteModalOpen = ref(false)
  const deletingSub = ref<T | null>(null)
  const deleteFilesChecked = ref(true)

  const batchDeleteModalOpen = ref(false)
  const batchDeleteFilesChecked = ref(true)

  const pendingDeletes = ref(new Map<number, boolean>())
  const undoDeleteFiles = computed(() => [...pendingDeletes.value.values()].some(Boolean))
  const undoCount = computed(() => pendingDeletes.value.size)
  let deleteTimer: ReturnType<typeof setTimeout> | undefined

  function enterBatchDeleteMode() {
    batchDeleteMode.value = true
    batchDeleteSelected.value = new Set()
  }

  function exitBatchDeleteMode() {
    batchDeleteMode.value = false
    batchDeleteSelected.value = new Set()
  }

  function toggleBatchSelect(id: number) {
    const newSet = new Set(batchDeleteSelected.value)
    if (newSet.has(id)) newSet.delete(id)
    else newSet.add(id)
    batchDeleteSelected.value = newSet
  }

  function openBatchDeleteModal() {
    if (batchDeleteSelected.value.size === 0) return
    batchDeleteFilesChecked.value = true
    batchDeleteModalOpen.value = true
  }

  function confirmBatchDeleteWithFiles() {
    batchDeleteModalOpen.value = false
    const ids = Array.from(batchDeleteSelected.value)
    scheduleDelete(ids, batchDeleteFilesChecked.value)
    exitBatchDeleteMode()
  }

  function scheduleDelete(ids: number[], deleteFiles: boolean) {
    for (const id of ids) pendingDeletes.value.set(id, deleteFiles)
    clearTimeout(deleteTimer)
    clearUndoTimer()
    undoBarVisible.value = true
    startUndoCountdown()
    deleteTimer = setTimeout(executePendingDeletes, UNDO_TIMEOUT_SECONDS * 1000)
  }

  async function executePendingDeletes() {
    const pending = pendingDeletes.value
    undoDelete()
    for (const deleteFiles of [false, true]) {
      const ids = [...pending].filter(([, files]) => files === deleteFiles).map(([id]) => id)
      for (let start = 0; start < ids.length; start += 100) {
        const batch = ids.slice(start, start + 100)
        try {
          await request.post('/subscriptions/batch-delete', { ids: batch, delete_files: deleteFiles })
          subs.value = subs.value.filter(s => !batch.includes(s.id))
        } catch (e: any) {
          error.value = e.response?.data?.error || t('subsP10.batchDeleteFailed')
          window.showToast?.(error.value, 'error')
        }
      }
    }
  }

  function undoDelete() {
    clearTimeout(deleteTimer)
    clearUndoTimer()
    pendingDeletes.value = new Map()
    undoBarVisible.value = false
  }

  function isPending(id: number): boolean {
    return pendingDeletes.value.has(id)
  }

  function startUndoCountdown() {
    remainingSeconds.value = UNDO_TIMEOUT_SECONDS
    undoInterval = setInterval(() => {
      remainingSeconds.value--
      if (remainingSeconds.value <= 0) {
        clearUndoTimer()
        undoBarVisible.value = false
      }
    }, 1000)
  }

  function clearUndoTimer() {
    if (undoInterval) {
      clearInterval(undoInterval)
      undoInterval = null
    }
  }

  function handleDelete(sub: T) {
    deletingSub.value = sub
    deleteFilesChecked.value = true
    deleteModalOpen.value = true
  }

  function confirmSingleDelete() {
    const sub = deletingSub.value
    if (!sub) return
    deleteModalOpen.value = false
    scheduleDelete([sub.id], deleteFilesChecked.value)
  }

  function cleanup() {
    clearUndoTimer()
    if (pendingDeletes.value.size) void executePendingDeletes()
  }

  return {
    batchDeleteMode,
    batchDeleteSelected,
    undoBarVisible,
    remainingSeconds,
    deleteModalOpen,
    deletingSub,
    deleteFilesChecked,
    batchDeleteModalOpen,
    batchDeleteFilesChecked,
    pendingDeletes,
    undoDeleteFiles,
    undoCount,
    enterBatchDeleteMode,
    exitBatchDeleteMode,
    toggleBatchSelect,
    openBatchDeleteModal,
    confirmBatchDeleteWithFiles,
    scheduleDelete,
    executePendingDeletes,
    undoDelete,
    isPending,
    clearUndoTimer,
    handleDelete,
    confirmSingleDelete,
    cleanup,
  }
}
