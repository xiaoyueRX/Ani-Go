<script setup lang="ts">
import { Calendar, Check, Clock, Image, Loader2, Search, SlidersHorizontal, X } from 'lucide-vue-next'
import ScheduleDetailSubgroups from './ScheduleDetailSubgroups.vue'

defineProps<{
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
</script>

<template>
  <!-- 番剧快速详情弹窗（桌面左右双栏 / 手机紧凑自适应） -->
  <dialog :class="['modal', { 'modal-open': !!selectedItem }]" @cancel.prevent="emit('close')">
    <div
      v-if="selectedItem"
      class="modal-box w-[calc(100vw-1.5rem)] sm:w-full max-w-md md:max-w-3xl p-0 max-h-[90vh] overflow-y-auto md:overflow-hidden md:max-h-[600px] flex flex-col md:flex-row"
    >
      <!-- 桌面端左侧竖版海报栏 -->
      <div class="hidden md:block md:w-[220px] lg:w-[290px] shrink-0 relative bg-[var(--v2-surface-2)] border-r border-[var(--v2-border)] min-h-[420px]">
        <img
          v-if="coverUrl"
          :src="coverUrl"
          :alt="selectedMetadata?.anime?.title_cn || selectedItem.title"
          class="w-full h-full object-cover"
          decoding="async"
          referrerpolicy="no-referrer"
        />
        <div v-else class="w-full h-full flex items-center justify-center text-[var(--v2-ink-subtle)]/40">
          <Image :size="36" />
        </div>
        <div class="absolute inset-x-0 bottom-0 h-20 bg-gradient-to-t from-black/75 via-black/25 to-transparent pointer-events-none"></div>
        <div class="absolute top-3 left-3 flex items-center gap-1.5">
          <span class="px-2 py-0.5 rounded-md bg-black/65 backdrop-blur-sm text-[11px] font-semibold text-white border border-white/15">
            {{ selectedItem.source || 'Mikan' }}
          </span>
        </div>
        <div v-if="isSubscribed" class="absolute bottom-3 left-3 flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-emerald-500/90 text-white text-[11px] font-semibold shadow">
          <Check :size="12" />
          <span>{{ $t('schedule.modal.alreadySubscribed') }}</span>
        </div>
      </div>

      <!-- 右侧主操作栏 -->
      <div class="flex-1 min-w-0 flex flex-col min-h-0">
        <!-- 固定头部 -->
        <div class="shrink-0 px-3.5 sm:px-5 pt-3.5 sm:pt-5 pb-3 border-b border-[var(--v2-border)] flex items-start gap-2.5 sm:gap-3">
          <div class="md:hidden w-16 sm:w-20 aspect-[2/3] rounded-xl overflow-hidden shrink-0 border border-[var(--v2-border)] bg-[var(--v2-surface-2)]">
            <img
              v-if="coverUrl"
              :src="coverUrl"
              :alt="selectedMetadata?.anime?.title_cn || selectedItem.title"
              class="w-full h-full object-cover"
              decoding="async"
              referrerpolicy="no-referrer"
            />
            <div v-else class="w-full h-full flex items-center justify-center text-[var(--v2-ink-subtle)]/40">
              <Image :size="20" />
            </div>
          </div>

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

        <!-- 中间滚动区 -->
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
            <p v-if="modalSubError" role="alert" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 rounded-lg px-2.5 py-1.5 break-words">
              {{ modalSubError }}
            </p>
            <ScheduleDetailSubgroups
              :source="selectedItem.source || ''"
              :default-subgroups="defaultSubgroups"
              :modal-groups="modalGroups"
              :modal-groups-loading="modalGroupsLoading"
              :modal-groups-error="modalGroupsError"
              :modal-selected-subgroups="modalSelectedSubgroups"
              :modal-subscribing="modalSubscribing"
              :highlight-subgroup-list="highlightSubgroupList"
              :common-subgroups="commonSubgroups"
              :is-default-subgroup="isDefaultSubgroup"
              @open-default-editor="emit('openDefaultEditor')"
              @toggle-subgroup="emit('toggleSubgroup', $event)"
            />
          </div>
        </div>

        <!-- 固定底部操作栏 -->
        <div class="shrink-0 px-3.5 sm:px-5 py-3 border-t border-[var(--v2-border)] bg-[var(--v2-surface)]">
          <div v-if="isSubscribed" class="flex items-center gap-2">
            <button v-if="subscribedId" type="button" class="v2-btn v2-btn-primary flex-1 min-w-0" @click="emit('viewDetail', subscribedId)">
              <span class="truncate">{{ $t('schedule.modal.viewDetail') }}</span>
            </button>
            <button type="button" class="v2-btn shrink-0" :class="{ 'flex-1': !subscribedId }" @click="emit('searchAnime', selectedItem?.title || '')">
              <Search :size="15" />
              <span>{{ $t('schedule.modal.searchAndSub') }}</span>
            </button>
          </div>

          <div v-else-if="isAuthenticated" class="flex items-center gap-1.5 sm:gap-2">
            <button type="button" class="v2-btn v2-btn-primary flex-1 min-w-0 px-2.5 sm:px-4" :disabled="modalSubscribing" @click="emit('subscribe')">
              <Loader2 v-if="modalSubscribing" :size="14" class="animate-spin shrink-0" />
              <Check v-else :size="14" class="shrink-0" />
              <span class="truncate">{{ modalSubscribing ? $t('schedule.modal.subscribing') : $t('schedule.modal.directSub') }}</span>
              <span v-if="!modalSubscribing && modalSelectedSubgroups.size > 0" class="font-mono text-[11px] opacity-85 shrink-0">({{ modalSelectedSubgroups.size }})</span>
            </button>
            <button type="button" class="v2-btn shrink-0 px-2.5 sm:px-3" :title="$t('schedule.modal.customRules')" :aria-label="$t('schedule.modal.customRules')" @click="emit('openCustomForm')">
              <SlidersHorizontal :size="14" />
              <span class="hidden sm:inline">{{ $t('schedule.modal.customRules') }}</span>
            </button>
            <button type="button" class="v2-btn shrink-0 px-2.5 sm:px-3" :title="$t('schedule.modal.searchAndSub')" :aria-label="$t('schedule.modal.searchAndSub')" @click="emit('searchAnime', selectedItem?.title || '')">
              <Search :size="14" />
            </button>
          </div>

          <button v-else type="button" class="v2-btn v2-btn-primary w-full" @click="emit('searchAnime', selectedItem?.title || '')">
            <Search :size="15" />
            <span>{{ $t('schedule.modal.searchAndSub') }}</span>
          </button>
        </div>
      </div>
    </div>
    <div class="modal-backdrop" @click="emit('close')"></div>
  </dialog>
</template>
