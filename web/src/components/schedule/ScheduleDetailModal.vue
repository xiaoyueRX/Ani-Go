<script setup lang="ts">
import { ref } from 'vue'
import { Calendar, Check, Clock, X } from 'lucide-vue-next'
import { useFocusTrap } from '../../composables/useFocusTrap'
import ScheduleDetailPoster from './ScheduleDetailPoster.vue'
import ScheduleDetailSubgroups from './ScheduleDetailSubgroups.vue'
import ScheduleDetailFooter from './ScheduleDetailFooter.vue'

const props = defineProps<{
  selectedItem: any | null
  selectedMetadata: any | null
  metaLoading: boolean
  metaError?: string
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
useFocusTrap(dialogBoxRef, {
  active: () => !!props.selectedItem,
  onEscape: () => emit('close'),
})
</script>

<template>
  <!-- 番剧快速详情弹窗（桌面左右双栏 / 手机紧凑自适应） -->
  <div v-if="selectedItem" class="fixed inset-0 z-[115] flex items-center justify-center p-3 sm:p-4">
    <button type="button" class="fixed inset-0 bg-black/65 backdrop-blur-xs border-0 cursor-default" :aria-label="$t('schedule.modal.closeModal')" @click="emit('close')"></button>
    <div
      ref="dialogBoxRef"
      role="dialog"
      aria-modal="true"
      aria-labelledby="schedule-detail-modal-title"
      tabindex="-1"
      class="relative z-10 w-[calc(100vw-1.5rem)] sm:w-full max-w-md md:max-w-3xl p-0 max-h-[90dvh] overflow-y-auto overscroll-contain md:overflow-hidden md:max-h-[600px] flex flex-col md:flex-row rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] shadow-2xl focus:outline-none"
    >
      <ScheduleDetailPoster :cover-url="coverUrl" :title="selectedMetadata?.anime?.title_cn || selectedItem.title" :source="selectedItem.source" :is-subscribed="isSubscribed" />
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
              <h3 id="schedule-detail-modal-title" class="text-sm sm:text-lg font-bold text-[var(--v2-ink)] leading-snug line-clamp-2 break-words min-w-0 flex-1">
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
            <div v-if="selectedMetadata?.anime?.year" class="text-xs font-mono tabular-nums text-[var(--v2-accent)] font-semibold">
              {{ selectedMetadata.anime.year }} • {{ selectedMetadata.anime.total_eps || '?' }} EP
            </div>
            <div class="flex flex-wrap gap-1.5 text-[11px] text-[var(--v2-ink-muted)]">
              <span class="v2-pill max-w-full break-words"><Clock :size="11" class="shrink-0" /> {{ selectedItem.aired_time || 'TBA' }}</span>
              <span class="v2-pill max-w-full break-words"><Calendar :size="11" class="shrink-0" /> {{ selectedItem.aired_date || 'TBA' }}</span>
              <span class="v2-pill md:hidden max-w-full truncate">{{ selectedItem.source || 'Mikan' }}</span>
            </div>
          </div>
        </div>
        <div class="flex-1 min-h-0 overflow-y-auto overscroll-contain px-3.5 sm:px-5 py-3.5 space-y-3.5">
          <div v-if="metaLoading" data-testid="schedule-detail-skeleton" class="space-y-2 animate-pulse py-1">
            <div class="h-3 w-full rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-11/12 rounded bg-[var(--v2-surface-2)]"></div>
            <div class="h-3 w-2/3 rounded bg-[var(--v2-surface-2)]"></div>
          </div>
          <p v-else-if="metaError" role="alert" data-testid="schedule-detail-meta-error" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 rounded-lg px-2.5 py-1.5 break-words">
            {{ metaError }}
          </p>
          <p v-else-if="selectedMetadata?.anime?.description" class="text-xs text-[var(--v2-ink-muted)] leading-relaxed line-clamp-3 md:line-clamp-4 break-words">
            {{ selectedMetadata.anime.description }}
          </p>
          <p v-if="!metaLoading && !metaError && selectedMetadata?.episodes_error?.trim()" role="alert" data-testid="schedule-detail-episodes-error" class="text-xs text-amber-300 bg-amber-500/10 border border-amber-500/35 rounded-lg px-2.5 py-1.5 break-words">{{ $t('schedule.modal.episodesLoadFailed', { error: selectedMetadata.episodes_error }) }}</p>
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
  </div>
</template>
