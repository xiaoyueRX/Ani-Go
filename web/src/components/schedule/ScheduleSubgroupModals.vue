<script setup lang="ts">
import ScheduleSubgroupPickerDialog from './ScheduleSubgroupPickerDialog.vue'
import ScheduleBatchResultDialog from './ScheduleBatchResultDialog.vue'
import ScheduleSubgroupPromptDialog from './ScheduleSubgroupPromptDialog.vue'

defineProps<{
  commonSubgroups: string[]
  defaultSubgroupPickerOpen: boolean
  subgroupPickerOpen: boolean
  subgroupPickerItemTitle?: string
  currentSubgroupSet: Set<string>
  customSubgroupInput: string
  batchMode: boolean
  batchResultModal: boolean
  batchResult: { success: any[]; failed: any[] }
  subgroupPromptMode: 'missing_default' | 'no_selection' | null
  defaultSubgroups: string[]
  modalSubscribing: boolean
}>()

const emit = defineEmits<{
  (e: 'toggleSubgroup', name: string): void
  (e: 'update:customSubgroupInput', value: string): void
  (e: 'addCustomSubgroup'): void
  (e: 'clearSubgroups'): void
  (e: 'skipDefaultSubgroups'): void
  (e: 'confirmDefaultSubgroups'): void
  (e: 'cancelSubgroupPicker'): void
  (e: 'confirmSubgroupPicker'): void
  (e: 'closeBatchResult'): void
  (e: 'closeSubgroupPrompt'): void
  (e: 'focusModalSubgroupList'): void
  (e: 'openDefaultSubgroupEditor'): void
  (e: 'subscribeAnySubgroup'): void
}>()
</script>

<template>
  <ScheduleSubgroupPickerDialog
    :open="defaultSubgroupPickerOpen"
    :title="$t('schedule.picker.defaultTitle')"
    :subtitle="$t('schedule.picker.defaultDesc')"
    :common-subgroups="commonSubgroups"
    :current-subgroup-set="currentSubgroupSet"
    :custom-subgroup-input="customSubgroupInput"
    :cancel-label="batchMode ? $t('schedule.picker.skip') : $t('common.cancel')"
    :show-clear="true"
    :confirm-disabled="batchMode && currentSubgroupSet.size === 0"
    dialog-class="z-[1050]"
    test-id="default-subgroup-picker-modal"
    @toggle-subgroup="emit('toggleSubgroup', $event)"
    @update:custom-subgroup-input="emit('update:customSubgroupInput', $event)"
    @add-custom-subgroup="emit('addCustomSubgroup')"
    @clear-subgroups="emit('clearSubgroups')"
    @cancel="emit('skipDefaultSubgroups')"
    @confirm="emit('confirmDefaultSubgroups')"
  />

  <ScheduleSubgroupPickerDialog
    :open="subgroupPickerOpen"
    :title="$t('schedule.picker.singleTitle')"
    :subtitle="subgroupPickerItemTitle"
    :common-subgroups="commonSubgroups"
    :current-subgroup-set="currentSubgroupSet"
    :custom-subgroup-input="customSubgroupInput"
    :cancel-label="$t('common.cancel')"
    test-id="single-subgroup-picker-modal"
    @toggle-subgroup="emit('toggleSubgroup', $event)"
    @update:custom-subgroup-input="emit('update:customSubgroupInput', $event)"
    @add-custom-subgroup="emit('addCustomSubgroup')"
    @cancel="emit('cancelSubgroupPicker')"
    @confirm="emit('confirmSubgroupPicker')"
  />

  <ScheduleBatchResultDialog
    :open="batchResultModal"
    :batch-result="batchResult"
    @close="emit('closeBatchResult')"
  />

  <ScheduleSubgroupPromptDialog
    :mode="subgroupPromptMode"
    :default-subgroups="defaultSubgroups"
    :modal-subscribing="modalSubscribing"
    @close="emit('closeSubgroupPrompt')"
    @focus-list="emit('focusModalSubgroupList')"
    @open-default-editor="emit('openDefaultSubgroupEditor')"
    @subscribe-any="emit('subscribeAnySubgroup')"
  />
</template>
