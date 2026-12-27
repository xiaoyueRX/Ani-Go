<script setup lang="ts">
import { AlertTriangle, CheckCircle, XCircle } from 'lucide-vue-next'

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
  <!-- 默认字幕组设置弹窗 -->
  <dialog :class="['modal z-[1050]', { 'modal-open': defaultSubgroupPickerOpen }]" @cancel.prevent="emit('skipDefaultSubgroups')">
    <div class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto">
      <h3 class="text-base font-bold mb-1">{{ $t('schedule.picker.defaultTitle') }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)] mb-4">{{ $t('schedule.picker.defaultDesc') }}</p>
      <div class="space-y-1.5 max-h-48 overflow-y-auto mb-3">
        <button
          v-for="name in commonSubgroups"
          :key="name"
          type="button"
          class="w-full text-left px-3 py-2 rounded-lg text-xs font-semibold border transition-colors"
          :class="currentSubgroupSet.has(name) ? 'bg-[var(--v2-accent)] text-white border-[var(--v2-accent)]' : 'bg-[var(--v2-surface-2)] border-[var(--v2-border)]'"
          @click="emit('toggleSubgroup', name)"
        >
          {{ name }}
        </button>
      </div>
      <div class="flex gap-2 mb-4">
        <input
          :value="customSubgroupInput"
          type="text"
          :placeholder="$t('schedule.picker.customPlaceholder')"
          class="v2-input h-8 text-xs flex-1 min-w-0"
          @input="emit('update:customSubgroupInput', ($event.target as HTMLInputElement).value)"
          @keyup.enter="emit('addCustomSubgroup')"
        />
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="emit('addCustomSubgroup')">{{ $t('schedule.picker.add') }}</button>
      </div>
      <div class="flex gap-2 justify-between items-center">
        <button
          v-if="currentSubgroupSet.size > 0"
          type="button"
          class="text-xs text-[var(--v2-ink-muted)] hover:text-red-400 cursor-pointer"
          @click="emit('clearSubgroups')"
        >
          {{ $t('schedule.picker.clear') }}
        </button>
        <span v-else></span>
        <div class="flex gap-2">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('skipDefaultSubgroups')">
            {{ batchMode ? $t('schedule.picker.skip') : $t('common.cancel') }}
          </button>
          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm"
            :disabled="batchMode && currentSubgroupSet.size === 0"
            @click="emit('confirmDefaultSubgroups')"
          >
            {{ $t('schedule.picker.confirm') }}
          </button>
        </div>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('skipDefaultSubgroups')"></div>
  </dialog>

  <!-- 单部番剧字幕组选择弹窗 -->
  <dialog :class="['modal', { 'modal-open': subgroupPickerOpen }]" @cancel.prevent="emit('cancelSubgroupPicker')">
    <div class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto">
      <h3 class="text-base font-bold mb-1">{{ $t('schedule.picker.singleTitle') }}</h3>
      <p v-if="subgroupPickerItemTitle" class="text-xs text-[var(--v2-ink-muted)] mb-4 truncate">{{ subgroupPickerItemTitle }}</p>
      <div class="space-y-1.5 max-h-48 overflow-y-auto mb-3">
        <button
          v-for="name in commonSubgroups"
          :key="name"
          type="button"
          class="w-full text-left px-3 py-2 rounded-lg text-xs font-semibold border transition-colors"
          :class="currentSubgroupSet.has(name) ? 'bg-[var(--v2-accent)] text-white border-[var(--v2-accent)]' : 'bg-[var(--v2-surface-2)] border-[var(--v2-border)]'"
          @click="emit('toggleSubgroup', name)"
        >
          {{ name }}
        </button>
      </div>
      <div class="flex gap-2 mb-4">
        <input
          :value="customSubgroupInput"
          type="text"
          :placeholder="$t('schedule.picker.customPlaceholder')"
          class="v2-input h-8 text-xs flex-1 min-w-0"
          @input="emit('update:customSubgroupInput', ($event.target as HTMLInputElement).value)"
          @keyup.enter="emit('addCustomSubgroup')"
        />
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="emit('addCustomSubgroup')">{{ $t('schedule.picker.add') }}</button>
      </div>
      <div class="flex gap-2 justify-end">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('cancelSubgroupPicker')">{{ $t('common.cancel') }}</button>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="emit('confirmSubgroupPicker')">{{ $t('schedule.picker.confirm') }}</button>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('cancelSubgroupPicker')"></div>
  </dialog>

  <!-- 批量订阅结果弹窗 -->
  <dialog :class="['modal', { 'modal-open': batchResultModal }]" @cancel.prevent="emit('closeBatchResult')">
    <div class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto space-y-4">
      <div class="flex items-center gap-3">
        <CheckCircle v-if="batchResult.failed.length === 0" :size="22" class="text-emerald-400 shrink-0" />
        <XCircle v-else :size="22" class="text-amber-400 shrink-0" />
        <div class="min-w-0">
          <h3 class="text-base font-bold">{{ $t('schedule.batch.result') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)]">
            {{ $t('schedule.picker.batchDoneSummary', { success: batchResult.success.length, failed: batchResult.failed.length }) }}
          </p>
        </div>
      </div>
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm w-full" @click="emit('closeBatchResult')">
        {{ $t('schedule.picker.gotIt') }}
      </button>
    </div>
    <div class="modal-backdrop" @click="emit('closeBatchResult')"></div>
  </dialog>

  <!-- 缺失默认字幕组 / 未选择字幕组提示弹窗 -->
  <dialog :class="['modal z-[1100]', { 'modal-open': !!subgroupPromptMode }]" @cancel.prevent="emit('closeSubgroupPrompt')">
    <div v-if="subgroupPromptMode" class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto space-y-4">
      <div class="flex items-start gap-3">
        <div class="w-9 h-9 rounded-xl bg-amber-500/15 text-amber-400 flex items-center justify-center shrink-0">
          <AlertTriangle :size="18" />
        </div>
        <div class="space-y-1 min-w-0">
          <h3 class="text-base font-bold text-[var(--v2-ink)]">
            {{ subgroupPromptMode === 'missing_default' ? $t('schedule.modal.missingDefaultTitle') : $t('schedule.modal.noSelectionTitle') }}
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
            {{ subgroupPromptMode === 'missing_default'
              ? $t('schedule.modal.missingDefaultDesc', { groups: defaultSubgroups.join('、') })
              : $t('schedule.modal.noSelectionDesc') }}
          </p>
        </div>
      </div>

      <div class="space-y-2 pt-1">
        <button type="button" class="v2-btn v2-btn-primary w-full" @click="emit('focusModalSubgroupList')">
          {{ $t('schedule.modal.goChooseSubgroup') }}
        </button>
        <button
          v-if="subgroupPromptMode === 'no_selection'"
          type="button"
          class="v2-btn w-full"
          @click="emit('openDefaultSubgroupEditor')"
        >
          {{ $t('schedule.modal.setDefault') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-ghost w-full"
          :disabled="modalSubscribing"
          @click="emit('subscribeAnySubgroup')"
        >
          {{ $t('schedule.modal.subscribeAnySubgroup') }}
        </button>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('closeSubgroupPrompt')"></div>
  </dialog>
</template>
