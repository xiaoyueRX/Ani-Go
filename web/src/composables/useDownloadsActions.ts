import { ref, watch } from 'vue'
import request from '../utils/request'
import type { DownloadTask } from '../utils/downloadFormat'

interface UseDownloadsActionsOptions {
  fetchDownloads: () => Promise<void>
  t: (key: string) => string
}

export function useDownloadsActions({ fetchDownloads, t }: UseDownloadsActionsOptions) {
  const showDeleteModal = ref(false)
  const taskToDelete = ref<DownloadTask | null>(null)
  const deleteLocalFiles = ref(false)
  const deleting = ref(false)
  const deleteError = ref('')

  const showAddModal = ref(false)
  const addUrl = ref('')
  const addTitle = ref('')
  const addSavePath = ref('')
  const adding = ref(false)
  const addError = ref('')

  const changingTasks = ref(new Set<string>())
  const batchActionLoading = ref(false)

  watch(showAddModal, open => {
    if (open) addError.value = ''
  })

  async function changeTask(task: DownloadTask, command: 'pause' | 'resume') {
    if (changingTasks.value.has(task.hash) || batchActionLoading.value) return
    changingTasks.value.add(task.hash)
    try {
      await request.post(`/downloads/${encodeURIComponent(task.hash)}/${command}`)
      window.showToast?.(t(command === 'pause' ? 'downloads.action.pausedSuccess' : 'downloads.action.resumedSuccess'), 'success')
      await fetchDownloads()
    } catch (e: any) {
      window.showToast?.(e.response?.data?.error || t('downloads.action.changeFailed'), 'error')
    } finally {
      changingTasks.value.delete(task.hash)
    }
  }

  function pauseTask(task: DownloadTask) { return changeTask(task, 'pause') }
  function resumeTask(task: DownloadTask) { return changeTask(task, 'resume') }

  function openDeleteModal(task: DownloadTask) {
    if (changingTasks.value.has(task.hash) || batchActionLoading.value || deleting.value) return
    deleteError.value = ''
    taskToDelete.value = task
    deleteLocalFiles.value = false
    showDeleteModal.value = true
  }

  async function confirmDelete() {
    if (!taskToDelete.value || deleting.value) return
    deleteError.value = ''
    deleting.value = true
    try {
      await request.delete(`/downloads/${encodeURIComponent(taskToDelete.value.hash)}`, {
        params: { delete_files: deleteLocalFiles.value },
      })
      window.showToast?.(t('downloads.action.deletedSuccess') || t('downloadsP6.deletedSuccess'), 'success')
      showDeleteModal.value = false
      taskToDelete.value = null
      fetchDownloads()
    } catch (e: any) {
      deleteError.value = e.response?.data?.error || t('downloads.action.deleteFailed')
    } finally {
      deleting.value = false
    }
  }

  async function submitNewDownload() {
    if (adding.value) return
    addError.value = ''
    const target = addUrl.value.trim()
    if (!target) {
      addError.value = t('downloads.action.link')
      return
    }
    adding.value = true
    try {
      const isMagnet = /^magnet:/i.test(target)
      await request.post('/downloads', {
        url: isMagnet ? '' : target,
        magnet: isMagnet ? target : '',
        title: addTitle.value.trim() || undefined,
        save_path: addSavePath.value.trim() || undefined,
      })
      window.showToast?.(t('downloads.action.submitted'), 'success')
      showAddModal.value = false
      addUrl.value = ''
      addTitle.value = ''
      addSavePath.value = ''
      fetchDownloads()
    } catch (e: any) {
      addError.value = e.response?.data?.error || t('downloads.action.addFailed')
      window.showToast?.(addError.value, 'error')
    } finally {
      adding.value = false
    }
  }

  async function pauseAllTasks() {
    if (batchActionLoading.value || changingTasks.value.size || !confirm(t('downloads.action.pauseAllConfirm'))) return
    batchActionLoading.value = true
    try {
      const { data } = await request.post('/downloads/pause-all')
      window.showToast?.(data.message || t('downloads.action.pausedSuccess'), 'success')
      fetchDownloads()
    } catch (e: any) {
      window.showToast?.(e.response?.data?.error || t('downloads.action.changeFailed'), 'error')
    } finally {
      batchActionLoading.value = false
    }
  }

  async function resumeAllTasks() {
    if (batchActionLoading.value || changingTasks.value.size) return
    batchActionLoading.value = true
    try {
      const { data } = await request.post('/downloads/resume-all')
      window.showToast?.(data.message || t('downloads.action.resumedSuccess'), 'success')
      fetchDownloads()
    } catch (e: any) {
      window.showToast?.(e.response?.data?.error || t('downloads.action.changeFailed'), 'error')
    } finally {
      batchActionLoading.value = false
    }
  }

  return {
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
  }
}
