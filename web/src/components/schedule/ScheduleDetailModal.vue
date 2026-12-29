<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Calendar, Check, Clock, X } from 'lucide-vue-next'
import ScheduleDetailPoster from './ScheduleDetailPoster.vue'
import ScheduleDetailSubgroups from './ScheduleDetailSubgroups.vue'
import ScheduleDetailFooter from './ScheduleDetailFooter.vue'

const props = defineProps<{
  selectedItem: any | null
  selectedMetadata: any | null
  metaLoading: boolean
  isAuthenticated: boolean
  isSubscribed: boolean
  subscribedId: string | number | null
  coverUrl: string
  defaultSubgroups: string[]
  modalGroups: { name: string; rss_url: string }[]
  modalGroupsLoading: boolean
  modalGroupsError: string
  modalSelectedSubgroups: Set<string>
  modalSubscribing: boolean
  modalSubError: string
  highlightSubgroupList: boolean
  commonSubgroups: string[]
  isDefaultSubgroup: (name: string) => boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'openDefaultEditor'): void
  (e: 'toggleSubgroup', name: string): void
  (e: 'subscribe'): void
  (e: 'openCustomForm'): void
  (e: 'viewDetail', id: string | number): void
  (e: 'searchAnime', title: string): void
}>()

const dialogBoxRef = ref<HTMLElement | null>(null)
watch(() => props.selectedItem, async item => {
  if (item) { await nextTick(); dialogBoxRef.value?.focus() }
})
function handleEscapeKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.selectedItem) emit('close')
}
onMounted(() => { window.addEventListener?.('keydown', handleEscapeKey) })
onBeforeUnmount(() => { window.removeEventListener?.('keydown', handleEscapeKey) })
</script>

<template>
  <!-- 番剧快速详情弹窗（桌面左右双栏 / 手机紧凑自适应） -->
  <dialog role="dialog" aria-modal="true" :class="['modal', { 'modal-open': !!selectedItem }]" @cancel.prevent="emit('close')">
    <div
      v-if="selectedItem"
      ref="dialogBoxRef"
      tabindex="-1"
      class="modal-box w-[calc(100vw-1.5rem)] sm:w-full max-w-md md:max-w-3xl p-0 max-h-[90vh] overflow-y-auto md:overflow-hidden md:max-h-[600px] flex flex-col md:flex-row focus:outline-none"
    >
      <ScheduleDetailPoster
        :cover-url="coverUrl"
        :title="selectedMetadata?.anime?.title_cn || selectedItem.title"
        :source="selectedItem.source"
        :is-subscribed="isSubscribed"
      />
      <div class="flex-1 min-w-0 flex flex-col min-h-0">
        <div class="shrink-0 px-3.5 sm:px-5 pt-3.5 sm:pt-5 pb-3 border-b border-[var(--v2-border)] flex items-start gap-2.5 sm:gap-3">
          <ScheduleDetailPoster
            variant="mobile"
            :cover-url="coverUrl"
            :title="selectedMetadata?.anime?.title_cn || selectedItem.title"
            :source="selectedItem.source"
            :is-subscribed="isSubscribed"
          />
          <div class="flex-1 min-w-0 space-y-1.5">
            <div class="flex items-start justify-between gap-2 min-w-0">
              <h3 class="text-sm sm:text-lg font-bold text-[var(--v2-ink)] leading-snug line-clamp-2 break-words min-w-0 flex-1">
                {{ selectedMetadata?.anime?.title_cn || selectedItem.title }}
              </h3>
              <button
                type="button"
                :aria-label="$t('schedule.modal.closeModal')"
                class="w-8 h-8 rounded-full bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] flex items-center justify-center shrink-0 cursor-pointer"
                @click="emit('close')"
              >
                <X :size="15" />
              </button>
            </div>
            <div v-if="selectedMetadata?.anime?.year" class="text-xs font-mono text-[var(--v2-accent)] font-semibold">
              {{ selectedMetadata.anime.year }} • {{ selectedMetadata.anime.total_eps || '?' }} EP
            </div>
            <div class="flex flex-wrap gap-1.5 text-[11px] text-[var(--v2-ink-muted)]">
              <span class="v2-pill whitespace-nowrap"><Clock :size="11" /> {{ selectedItem.aired_time || 'TBA' }}</span>
              <span class="v2-pill whitespace-nowrap"><Calendar :size="11" /> {{ selectedItem.aired_date || 'TBA' }}</span>
              <span class="v2-pill md:hidden whitespace-nowrap">{{ selectedItem.source || 'Mikan' }}</span>
            </div>
          </div>
        </div>
        <div class="flex-1 min-h-0 overflow-y-auto px-3.5 sm:px-5 py-3.5 space-y-3.5">
          <div v-if="metaLoading" data-testid="schedule-detail-skeleton" class="space-y-2 animate-pulse py-1">
            <div class="h-3 w-full rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-11/12 rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-2/3 rounded bg-[var(--v2-surface-2)]"></div>
          </div>
          <p v-else-if="selectedMetadata?.anime?.description" class="text-xs text-[var(--v2-ink-muted)] leading-relaxed line-clamp-3 md:line-clamp-4 break-words">
            {{ selectedMetadata.anime.description }}
          </p>
          <div v-if="isSubscribed" class="rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-3 py-2.5 text-xs font-semibold text-emerald-400 flex items-center gap-2">
            <Check :size="14" class="shrink-0" />
            <span>{{ $t('schedule.modal.alreadySubscribed') }}</span>
          </div>
          <div v-else-if="isAuthenticated" class="space-y-3 pt-1" :class="{ 'border-t border-[var(--v2-border)] pt-3': !metaLoading && !!selectedMetadata?.anime?.description }">
            <p v-if="modalSubError" role="alert" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 rounded-lg px-2.5 py-1.5 break-words">{{ modalSubError }}</p>
            <ScheduleDetailSubgroups
              :source="selectedItem.source || ''" :default-subgroups="defaultSubgroups" :modal-groups="modalGroups"
              :modal-groups-loading="modalGroupsLoading" :modal-groups-error="modalGroupsError" :modal-selected-subgroups="modalSelectedSubgroups"
              :modal-subscribing="modalSubscribing" :highlight-subgroup-list="highlightSubgroupList" :common-subgroups="commonSubgroups"
              :is-default-subgroup="isDefaultSubgroup" @open-default-editor="emit('openDefaultEditor')" @toggle-subgroup="emit('toggleSubgroup', $event)"
            />
          </div>
        </div>
        <ScheduleDetailFooter
          :selected-item="selectedItem" :is-authenticated="isAuthenticated" :is-subscribed="isSubscribed"
          :subscribed-id="subscribedId" :modal-selected-subgroups-count="modalSelectedSubgroups.size" :modal-subscribing="modalSubscribing"
          @subscribe="emit('subscribe')" @open-custom-form="emit('openCustomForm')" @view-detail="emit('viewDetail', $event)" @search-anime="emit('searchAnime', $event)"
        />
      </div>
    </div>
    <button type="button" class="modal-backdrop border-0 bg-transparent cursor-default" :aria-label="$t('schedule.modal.closeModal')" @click="emit('close')"></button>
  </dialog>
</template>
