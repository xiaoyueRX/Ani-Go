<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { MoreVertical } from 'lucide-vue-next'
import type { Episode } from '../../composables/useSubscriptionDetailActions'
import { formatEpisodeSize, getEpisodeStatusCfg, type AssignmentDraft } from './episodeStatusMeta'
import SubscriptionEpisodeReviewCell from './SubscriptionEpisodeReviewCell.vue'

defineProps<{
  groupedEpisodes: [string, Episode[]][]
  selectedEpisodes: Set<number>
  bulkActionLoading: boolean
  updatingEps: Set<number>
  reviewErrors: Record<number, string>
  assignment: AssignmentDraft | null
  validAssignment: boolean
  checkingTasks: boolean
  episodeLabel: (ep: Episode) => string
  reviewConfirmation: (ep: Episode) => 'assign' | 'movie' | undefined
  episodeTaskState: (ep: Episode) => string | undefined
  boundTaskKey: (ep: Episode) => string
  toggleSelectAll: (groupEps: Episode[]) => void
  toggleEpisodeSelect: (epId: number) => void
  setEpisodeMark: (ep: Episode, event: Event) => void
  retryOrganize: (ep: Episode, correction?: { confirm_movie: true } | { season: number; number: number }) => void | Promise<void>
  retryWithAssignment: (ep: Episode) => void
  editAssignment: (ep: Episode) => void
  clearAssignment: () => void
}>()

const { t, locale } = useI18n({ useScope: 'global' })
const statusCfg = computed(() => getEpisodeStatusCfg(t))
const formatSize = formatEpisodeSize

const expandedGroups = ref<Record<string, boolean>>({})
function isGroupExpanded(groupName: string, idx: number): boolean {
  if (groupName in expandedGroups.value) return expandedGroups.value[groupName]
  return idx === 0
}
function toggleGroup(groupName: string, idx: number) {
  expandedGroups.value[groupName] = !isGroupExpanded(groupName, idx)
}
</script>

<template>
  <div class="space-y-4">
    <div v-for="([groupName, groupEps], gIdx) in groupedEpisodes" :key="groupName" class="v2-panel overflow-hidden">
      <div
        class="px-4 sm:px-5 py-3.5 flex items-center justify-between gap-3 select-none hover:bg-[var(--v2-surface-2)]/60 transition-colors"
        :class="{ 'border-b border-[var(--v2-border)]': isGroupExpanded(groupName, gIdx) }"
      >
        <label class="cursor-pointer flex items-center gap-2.5 min-w-0">
          <input type="checkbox" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0" :disabled="bulkActionLoading" :checked="groupEps.every(ep => selectedEpisodes.has(ep.id))" @change="toggleSelectAll(groupEps)" />
          <span class="text-sm sm:text-base font-bold text-[var(--v2-ink)] truncate">{{ groupName }}</span>
        </label>
        <button
          type="button"
          class="flex items-center justify-end sm:justify-between gap-2 sm:gap-3 shrink-0 sm:flex-1 min-w-0 text-left cursor-pointer"
          :aria-expanded="isGroupExpanded(groupName, gIdx)"
          @click="toggleGroup(groupName, gIdx)"
        >
          <div class="flex items-center gap-2 flex-wrap min-w-0">
            <span class="v2-pill text-[10px]"><span class="font-mono tabular-nums">{{ groupEps.length }}</span> {{ t('detail.logs.episodes') }}</span>
            <span v-if="groupEps.some(ep => ep.status === 'needs_review')" class="v2-pill text-[10px] border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)]">
              {{ t('detail.logs.status.needsReview') }}
            </span>
          </div>
          <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-[var(--v2-ink-muted)] transition-transform duration-200" :class="{ 'rotate-180': isGroupExpanded(groupName, gIdx) }">
            <polyline points="6 9 12 15 18 9" />
          </svg>
        </button>
      </div>

      <div v-show="isGroupExpanded(groupName, gIdx)" class="relative">
        <div aria-hidden="true" class="pointer-events-none absolute inset-y-0 right-0 z-10 w-6 bg-gradient-to-l from-[var(--v2-surface)] to-transparent sm:hidden" />
        <div class="overflow-x-auto overscroll-x-contain touch-pan-x">
          <table class="w-full text-left border-collapse">
            <thead>
              <tr class="border-b border-[var(--v2-border)] bg-[var(--v2-surface-2)]/70 text-[11px] font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)]">
                <th class="py-3 pl-4 sm:pl-5 w-10">
                  <input type="checkbox" class="checkbox" :disabled="bulkActionLoading" :checked="groupEps.every(ep => selectedEpisodes.has(ep.id))" @change="toggleSelectAll(groupEps)" />
                </th>
                <th class="py-3 px-3">{{ t('detail.logs.table.id') }}</th>
                <th class="py-3 px-3">{{ t('detail.logs.table.name') }}</th>
                <th class="py-3 px-3">{{ t('detail.logs.table.status') }}</th>
                <th class="py-3 px-3">{{ t('detail.logs.table.integrity') }}</th>
                <th class="py-3 px-3">{{ t('detail.logs.table.capacity') }}</th>
                <th class="py-3 pl-3 pr-4 sm:pr-5">{{ t('detail.logs.table.timestamp') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-[var(--v2-border)] text-xs">
              <tr v-for="ep in groupEps" :key="ep.id" class="hover:bg-[var(--v2-surface-2)]/45 transition-colors" :class="{ 'bg-[var(--v2-accent)]/6': selectedEpisodes.has(ep.id) }">
                <td class="py-3 pl-4 sm:pl-5">
                  <label class="cursor-pointer">
                    <input type="checkbox" class="checkbox" :disabled="bulkActionLoading" :checked="selectedEpisodes.has(ep.id)" @change="toggleEpisodeSelect(ep.id)" />
                  </label>
                </td>
                <td class="py-3 px-3 whitespace-nowrap">
                  <span class="font-mono tabular-nums font-semibold text-xs px-2 py-0.5 rounded bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink)]">{{ episodeLabel(ep) }}</span>
                </td>
                <td class="py-3 px-3 max-w-xs sm:max-w-md">
                  <div class="font-medium text-[var(--v2-ink)] truncate" :title="ep.original_name || ep.title">
                    {{ ep.original_name || ep.title || t('detail.logs.untitled') }}
                  </div>
                </td>
                <td class="py-3 px-3 whitespace-nowrap">
                  <span class="inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium" :class="statusCfg[ep.status]?.cls">
                    <component :is="statusCfg[ep.status]?.icon || MoreVertical" :size="13" />
                    {{ statusCfg[ep.status]?.label || ep.status }}
                  </span>
                  <label class="mt-1.5 flex items-center gap-1.5 text-[11px] text-[var(--v2-ink-muted)]">
                    <span>{{ t('detail.manualMark') }}</span>
                    <select class="v2-select-sm w-auto min-w-20" :value="ep.manual_status || ''" :disabled="updatingEps.has(ep.id) || bulkActionLoading" @change="setEpisodeMark(ep, $event)">
                      <option value="">{{ t('detail.noMark') }}</option>
                      <option v-for="mark in ['pending', 'downloading', 'completed', 'failed']" :key="mark" :value="mark">{{ statusCfg[mark]?.label }}</option>
                    </select>
                  </label>
                </td>
                <td class="py-3 px-3">
                  <SubscriptionEpisodeReviewCell
                    :ep="ep"
                    :updating-eps="updatingEps"
                    :bulk-action-loading="bulkActionLoading"
                    :review-errors="reviewErrors"
                    :assignment="assignment"
                    :valid-assignment="validAssignment"
                    :checking-tasks="checkingTasks"
                    :review-confirmation="reviewConfirmation"
                    :episode-task-state="episodeTaskState"
                    :bound-task-key="boundTaskKey"
                    :retry-organize="retryOrganize"
                    :retry-with-assignment="retryWithAssignment"
                    :edit-assignment="editAssignment"
                    :clear-assignment="clearAssignment"
                  />
                </td>
                <td class="py-3 px-3 whitespace-nowrap font-mono text-[var(--v2-ink-muted)] tabular-nums">{{ formatSize(ep.file_size) }}</td>
                <td class="py-3 pl-3 pr-4 sm:pr-5 whitespace-nowrap font-mono tabular-nums text-[11px] text-[var(--v2-ink-subtle)]">
                  {{ new Date(ep.created_at).toLocaleString(locale, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </div>
</template>
