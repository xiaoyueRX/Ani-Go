<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { X, Search, AlertTriangle } from 'lucide-vue-next'
import SearchGroupModalList from './SearchGroupModalList.vue'

export interface SearchSubgroupInfo {
  name: string
  rss_url: string
}

const props = defineProps<{
  showGroupModal: boolean
  groupSubmitting: boolean
  groupLoading: boolean
  groupError: string
  selectedTitle: string
  subgroups: SearchSubgroupInfo[]
  filteredSubgroups: SearchSubgroupInfo[]
  subgroupSearch: string
  selectedModalSubgroups: Set<string>
  defaultSubgroups: string[]
  highlightSearchGroups: boolean
  searchSubgroupPromptMode: 'missing_default' | 'no_selection' | null
  isDefaultSubgroup: (name: string) => boolean
}>()

const emit = defineEmits<{
  (e: 'update:subgroupSearch', val: string): void
  (e: 'close'): void
  (e: 'toggle-subgroup', name: string): void
  (e: 'confirm', options?: { allowUnrestricted?: boolean }): void
  (e: 'subscribe-empty'): void
  (e: 'focus-subgroup-list'): void
}>()

const dialogRef = ref<HTMLElement | null>(null)
const promptDialogRef = ref<HTMLElement | null>(null)

watch(() => props.showGroupModal, async open => {
  if (open) { await nextTick(); dialogRef.value?.focus() }
})
watch(() => props.searchSubgroupPromptMode, async mode => {
  if (mode) { await nextTick(); promptDialogRef.value?.focus() }
})
function handleEscapeKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.showGroupModal && !props.groupSubmitting) emit('close')
}
onMounted(() => { window.addEventListener?.('keydown', handleEscapeKey) })
onBeforeUnmount(() => { window.removeEventListener?.('keydown', handleEscapeKey) })
</script>

<template>
  <!-- 字幕组选择 Modal -->
  <div v-if="showGroupModal" class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/70 backdrop-blur-sm" @click.self="!groupSubmitting && emit('close')">
    <div ref="dialogRef" role="dialog" aria-modal="true" tabindex="-1" class="w-full max-w-lg max-h-[90dvh] overflow-y-auto overscroll-contain v2-panel p-5 sm:p-6 space-y-4 sm:space-y-5 shadow-2xl border border-[var(--v2-border-strong)] focus:outline-none">
      <div class="flex items-center justify-between gap-2">
        <div class="min-w-0">
          <h3 class="text-base font-bold">{{ $t('search.modal.title') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('search.modal.subtitle') }}</p>
        </div>
        <button type="button" class="p-1.5 rounded-lg hover:bg-[var(--v2-surface-2)] shrink-0" :aria-label="$t('common.close')" :disabled="groupSubmitting" @click="emit('close')">
          <X :size="16" />
        </button>
      </div>
      <div class="v2-panel-muted p-3 text-xs font-medium text-[var(--v2-ink)] line-clamp-2">{{ selectedTitle }}</div>
      <div v-if="subgroups.length > 5" class="relative">
        <Search :size="14" class="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
        <input
          :value="subgroupSearch"
          type="text"
          :aria-label="$t('search.filterGroups')"
          :placeholder="$t('search.filterGroups')"
          class="v2-input pl-8 h-8 text-xs"
          @input="emit('update:subgroupSearch', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <SearchGroupModalList
        :group-loading="groupLoading" :group-error="groupError" :group-submitting="groupSubmitting"
        :subgroups="subgroups" :filtered-subgroups="filteredSubgroups" :selected-modal-subgroups="selectedModalSubgroups"
        :highlight-search-groups="highlightSearchGroups" :is-default-subgroup="isDefaultSubgroup"
        @close="emit('close')" @subscribe-empty="emit('subscribe-empty')" @toggle-subgroup="emit('toggle-subgroup', $event)"
      />
      <div v-if="subgroups.length > 0" class="pt-2 flex flex-wrap justify-between items-center gap-2 text-xs border-t border-[var(--v2-border)]">
        <span class="text-[var(--v2-ink-muted)] truncate min-w-0">
          <template v-if="selectedModalSubgroups.size > 0">{{ $t('schedule.modal.selectedCount', { count: selectedModalSubgroups.size }) }}</template>
          <template v-else-if="defaultSubgroups.length > 0">{{ $t('search.modal.willUseDefault', { groups: defaultSubgroups.join('、') }) }}</template>
          <template v-else>{{ $t('search.modal.proceed') }}</template>
        </span>
        <div class="flex items-center gap-2 shrink-0">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="groupSubmitting" @click="emit('close')">{{ $t('search.modal.cancel') }}</button>
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm px-4" :disabled="groupSubmitting" @click="emit('confirm')">
            <span>{{ $t('search.modal.confirm') }}</span>
            <span v-if="selectedModalSubgroups.size > 0" class="font-mono text-[11px] opacity-85">({{ selectedModalSubgroups.size }})</span>
          </button>
        </div>
      </div>
    </div>
  </div>
  <!-- 搜索页缺失默认字幕组 / 未选择字幕组提示弹窗 -->
  <div v-if="searchSubgroupPromptMode" class="fixed inset-0 z-[70] flex items-center justify-center p-4 bg-black/75 backdrop-blur-sm">
    <div ref="promptDialogRef" role="dialog" aria-modal="true" tabindex="-1" class="w-full max-w-sm max-h-[90dvh] overflow-y-auto overscroll-contain v2-panel p-5 space-y-4 shadow-2xl border border-[var(--v2-border-strong)] focus:outline-none">
      <div class="flex items-start gap-3">
        <div class="w-9 h-9 rounded-xl bg-amber-500/15 text-amber-400 flex items-center justify-center shrink-0">
          <AlertTriangle :size="18" />
        </div>
        <div class="space-y-1 min-w-0">
          <h3 class="text-base font-bold text-[var(--v2-ink)]">
            {{ searchSubgroupPromptMode === 'missing_default' ? $t('schedule.modal.missingDefaultTitle') : $t('schedule.modal.noSelectionTitle') }}
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
            {{ searchSubgroupPromptMode === 'missing_default' ? $t('schedule.modal.missingDefaultDesc', { groups: defaultSubgroups.join('、') }) : $t('schedule.modal.noSelectionDesc') }}
          </p>
        </div>
      </div>
      <div class="space-y-2 pt-1">
        <button type="button" class="v2-btn v2-btn-primary w-full" @click="emit('focus-subgroup-list')">{{ $t('schedule.modal.goChooseSubgroup') }}</button>
        <button type="button" class="v2-btn v2-btn-ghost w-full" :disabled="groupSubmitting" @click="emit('confirm', { allowUnrestricted: true })">{{ $t('schedule.modal.subscribeAnySubgroup') }}</button>
      </div>
    </div>
  </div>
</template>
