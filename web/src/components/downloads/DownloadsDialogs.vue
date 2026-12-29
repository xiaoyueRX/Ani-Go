<script setup lang="ts">
import DownloadDeleteDialog from './DownloadDeleteDialog.vue'
import DownloadAddDialog from './DownloadAddDialog.vue'

defineProps<{
  showDeleteModal: boolean
  taskName: string
  deleteFiles: boolean
  deleting: boolean
  deleteError: string
  showAddModal: boolean
  addUrl: string
  addTitle: string
  addSavePath: string
  adding: boolean
  addError: string
}>()

const emit = defineEmits<{
  (e: 'close-delete'): void
  (e: 'update:deleteFiles', val: boolean): void
  (e: 'confirm-delete'): void
  (e: 'close-add'): void
  (e: 'update:addUrl', val: string): void
  (e: 'update:addTitle', val: string): void
  (e: 'update:addSavePath', val: string): void
  (e: 'submit-add'): void
}>()
</script>

<template>
  <DownloadDeleteDialog
    :open="showDeleteModal"
    :task-name="taskName"
    :delete-files="deleteFiles"
    :deleting="deleting"
    :error="deleteError"
    @close="emit('close-delete')"
    @update:delete-files="emit('update:deleteFiles', $event)"
    @confirm="emit('confirm-delete')"
  />

  <DownloadAddDialog
    :open="showAddModal"
    :url="addUrl"
    :title="addTitle"
    :save-path="addSavePath"
    :adding="adding"
    :error="addError"
    @close="emit('close-add')"
    @update:url="emit('update:addUrl', $event)"
    @update:title="emit('update:addTitle', $event)"
    @update:save-path="emit('update:addSavePath', $event)"
    @submit="emit('submit-add')"
  />
</template>
