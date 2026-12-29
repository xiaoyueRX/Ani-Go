<script setup lang="ts">
defineProps<{
  open: boolean
  title: string
  subtitle?: string
  commonSubgroups: string[]
  currentSubgroupSet: Set<string>
  customSubgroupInput: string
  cancelLabel: string
  showClear?: boolean
  confirmDisabled?: boolean
  dialogClass?: string
  testId: string
}>()

const emit = defineEmits<{
  (e: 'toggleSubgroup', name: string): void
  (e: 'update:customSubgroupInput', value: string): void
  (e: 'addCustomSubgroup'): void
  (e: 'clearSubgroups'): void
  (e: 'cancel'): void
  (e: 'confirm'): void
}>()
</script>

<template>
  <dialog :class="['modal', dialogClass, { 'modal-open': open }]" :data-testid="testId" @cancel.prevent="emit('cancel')">
    <div class="modal-box w-[calc(100vw-2rem)] sm:w-full max-w-sm max-h-[90vh] overflow-y-auto">
      <h3 class="text-base font-bold mb-1">{{ title }}</h3>
      <p v-if="subtitle" class="text-xs text-[var(--v2-ink-muted)] mb-4" :class="{ truncate: !showClear }">{{ subtitle }}</p>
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
      <div class="flex gap-2 items-center" :class="showClear ? 'justify-between' : 'justify-end'">
        <button
          v-if="showClear && currentSubgroupSet.size > 0"
          type="button"
          class="text-xs text-[var(--v2-ink-muted)] hover:text-red-400 cursor-pointer"
          @click="emit('clearSubgroups')"
        >
          {{ $t('schedule.picker.clear') }}
        </button>
        <span v-else-if="showClear"></span>
        <div class="flex gap-2">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('cancel')">{{ cancelLabel }}</button>
          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm"
            :disabled="confirmDisabled"
            @click="emit('confirm')"
          >
            {{ $t('schedule.picker.confirm') }}
          </button>
        </div>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('cancel')"></div>
  </dialog>
</template>
