<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle, Check, Download, FileText,
  History, MoreVertical, RefreshCw,
} from 'lucide-vue-next'
import type { Episode } from '../../composables/useSubscriptionDetailActions'

interface AssignmentDraft {
  id: number
  sourceFile: string
  season: number | ''
  number: number | ''
}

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

const statusCfg = computed<Record<string, { label: string; icon: any; cls: string }>>(() => ({
  pending: { label: t('detail.logs.status.pending'), icon: History, cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]' },
  submitting: { label: t('detail.logs.status.submitting'), icon: Download, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
  retrying: { label: t('detail.logs.status.retrying'), icon: RefreshCw, cls: 'bg-amber-500/12 text-amber-400 border-amber-500/25' },
  downloaded: { label: t('detail.logs.status.downloaded'), icon: Check, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
  renaming: { label: t('detail.logs.status.organizing'), icon: FileText, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
  needs_review: { label: t('detail.logs.status.needsReview'), icon: AlertTriangle, cls: 'bg-amber-500/12 text-amber-400 border-amber-500/25' },
  downloading: { label: t('detail.logs.status.active'), icon: Download, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
  completed: { label: t('detail.logs.status.finished'), icon: Check, cls: 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25' },
  organized: { label: t('detail.logs.status.organized'), icon: Check, cls: 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25' },
  failed: { label: t('detail.logs.status.failed'), icon: AlertTriangle, cls: 'bg-red-500/12 text-red-400 border-red-500/25' },
}))

function formatSize(bytes: number): string {
  if (!bytes) return '-'
  if (bytes > 1e9) return (bytes / 1e9).toFixed(2) + ' GB'
  if (bytes > 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  return (bytes / 1e3).toFixed(0) + ' KB'
}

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
    <div
      v-for="([groupName, groupEps], gIdx) in groupedEpisodes"
      :key="groupName"
      class="v2-panel overflow-hidden"
    >
      <div
        class="px-4 sm:px-5 py-3.5 flex items-center justify-between gap-3 cursor-pointer select-none hover:bg-[var(--v2-surface-2)]/60 transition-colors"
        :class="{ 'border-b border-[var(--v2-border)]': isGroupExpanded(groupName, gIdx) }"
        @click="toggleGroup(groupName, gIdx)"
      >
        <div class="flex items-center gap-3 flex-wrap min-w-0">
          <label class="cursor-pointer flex items-center gap-2.5" @click.stop>
            <input
              type="checkbox"
              class="checkbox"
              :disabled="bulkActionLoading"
              :checked="groupEps.every(ep => selectedEpisodes.has(ep.id))"
              @change="toggleSelectAll(groupEps)"
            />
            <span class="text-sm sm:text-base font-bold text-[var(--v2-ink)] truncate">{{ groupName }}</span>
          </label>
          <span class="v2-pill font-mono text-[10px]">{{ groupEps.length }} {{ t('detail.logs.episodes') }}</span>
          <span v-if="groupEps.some(ep => ep.status === 'needs_review')" class="badge badge-warning badge-xs">
            {{ t('detail.logs.status.needsReview') }}
          </span>
        </div>
        <svg
          xmlns="http://www.w3.org/2000/svg"
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          class="shrink-0 text-[var(--v2-ink-muted)] transition-transform duration-200"
          :class="{ 'rotate-180': isGroupExpanded(groupName, gIdx) }"
        >
          <polyline points="6 9 12 15 18 9" />
        </svg>
      </div>

      <div v-show="isGroupExpanded(groupName, gIdx)" class="relative">
        <div
          aria-hidden="true"
          class="pointer-events-none absolute inset-y-0 right-0 z-10 w-6 bg-gradient-to-l from-[var(--v2-surface)] to-transparent sm:hidden"
        />
        <div class="overflow-x-auto">
        <table class="w-full text-left border-collapse">
          <thead>
            <tr class="border-b border-[var(--v2-border)] bg-[var(--v2-surface-2)]/70 text-[11px] font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)]">
              <th class="py-3 pl-4 sm:pl-5 w-10">
                <input
                  type="checkbox"
                  class="checkbox"
                  :disabled="bulkActionLoading"
                  :checked="groupEps.every(ep => selectedEpisodes.has(ep.id))"
                  @change="toggleSelectAll(groupEps)"
                />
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
            <tr
              v-for="ep in groupEps"
              :key="ep.id"
              class="hover:bg-[var(--v2-surface-2)]/45 transition-colors"
              :class="{ 'bg-[var(--v2-accent)]/6': selectedEpisodes.has(ep.id) }"
            >
              <td class="py-3 pl-4 sm:pl-5">
                <label class="cursor-pointer">
                  <input
                    type="checkbox"
                    class="checkbox"
                    :disabled="bulkActionLoading"
                    :checked="selectedEpisodes.has(ep.id)"
                    @change="toggleEpisodeSelect(ep.id)"
                  />
                </label>
              </td>
              <td class="py-3 px-3 whitespace-nowrap">
                <span class="font-mono font-semibold text-xs px-2 py-0.5 rounded bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink)]">
                  {{ episodeLabel(ep) }}
                </span>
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
                  <select
                    class="select select-bordered select-xs w-auto min-w-20"
                    :value="ep.manual_status || ''"
                    :disabled="updatingEps.has(ep.id) || bulkActionLoading"
                    @change="setEpisodeMark(ep, $event)"
                  >
                    <option value="">{{ t('detail.noMark') }}</option>
                    <option v-for="mark in ['pending', 'downloading', 'completed', 'failed']" :key="mark" :value="mark">
                      {{ statusCfg[mark]?.label }}
                    </option>
                  </select>
                </label>
              </td>
              <td class="py-3 px-3">
                <div v-if="ep.status === 'needs_review'" class="min-w-48 max-w-sm space-y-1.5">
                  <p class="text-xs whitespace-normal break-words text-[var(--v2-ink)]">{{ ep.review_reason || t('detail.review.noReason') }}</p>
                  <p v-if="ep.source_file" class="text-[11px] break-all text-[var(--v2-ink-muted)]"><span class="font-semibold">{{ t('detail.review.source') }}</span> {{ ep.source_file }}</p>
                  <p v-if="reviewErrors[ep.id]" role="alert" class="text-xs text-red-400 break-words">{{ reviewErrors[ep.id] }}</p>
                  <button v-if="ep.can_retry_organize" type="button" class="btn btn-outline btn-warning btn-xs" :disabled="updatingEps.has(ep.id) || bulkActionLoading" @click="retryOrganize(ep)">{{ t(ep.review_kind ? 'detail.review.recheck' : 'detail.review.retry') }}</button>
                  <form
                    v-if="reviewConfirmation(ep) === 'assign' && assignment && assignment.id === ep.id && assignment.sourceFile === ep.source_file"
                    @submit.prevent="retryWithAssignment(ep)"
                  >
                    <fieldset class="space-y-2" :disabled="updatingEps.has(ep.id) || bulkActionLoading">
                      <div class="flex gap-2">
                        <label class="text-xs">{{ t('detail.review.season') }}
                          <input v-model.number="assignment.season" type="number" min="0" max="99" step="1" required class="input input-bordered input-xs block w-20">
                        </label>
                        <label class="text-xs">{{ t('detail.review.episode') }}
                          <input v-model.number="assignment.number" type="number" min="0" max="2000" step="any" required class="input input-bordered input-xs block w-20">
                        </label>
                      </div>
                      <div class="flex flex-wrap gap-2">
                        <button type="submit" class="btn btn-outline btn-warning btn-xs" :disabled="!validAssignment">{{ t('detail.review.assignAndRetry') }}</button>
                        <button type="button" class="btn btn-ghost btn-xs" @click="clearAssignment">{{ t('detail.bulk.cancel') }}</button>
                      </div>
                    </fieldset>
                  </form>
                  <div v-else class="flex flex-wrap gap-2">
                    <button v-if="reviewConfirmation(ep) === 'assign'" type="button" class="btn btn-outline btn-warning btn-xs" :disabled="updatingEps.has(ep.id) || bulkActionLoading" @click="editAssignment(ep)">{{ t('detail.review.assign') }}</button>
                    <button v-else-if="reviewConfirmation(ep) === 'movie'" type="button" class="btn btn-outline btn-warning btn-xs h-auto min-h-6 whitespace-normal" :disabled="updatingEps.has(ep.id) || bulkActionLoading" @click="retryOrganize(ep, { confirm_movie: true })">{{ t('detail.review.confirmMovie') }}</button>
                    <p v-else-if="ep.review_kind === 'episode_identity' || ep.review_kind === 'movie_selection'" class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.review.missingSource') }}</p>
                  </div>
                </div>
                <div v-else-if="episodeTaskState(ep) === 'missing'" class="min-w-32 text-xs text-amber-400">
                  <span>{{ t('detail.tasks.missing') }}</span>
                  <code class="block select-all break-all text-[var(--v2-ink-muted)]">{{ ep.torrent_hash }}</code>
                </div>
                <span v-else-if="boundTaskKey(ep) && episodeTaskState(ep) !== 'present'" class="text-xs text-[var(--v2-ink-muted)]">
                  {{ t(checkingTasks ? 'detail.tasks.checking' : 'detail.tasks.unknown') }}
                </span>
                <span v-else-if="ep.is_stalled" class="inline-flex items-center gap-1 text-amber-400 text-xs font-medium">
                  <AlertTriangle :size="12" /> {{ t('detail.logs.integrity.stalled') }}
                </span>
                <span v-else-if="episodeTaskState(ep) === 'present'" class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.tasks.present') }}</span>
                <span v-else class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">{{ t('detail.logs.integrity.verified') }}</span>
              </td>
              <td class="py-3 px-3 whitespace-nowrap font-mono text-[var(--v2-ink-muted)] tabular-nums">
                {{ formatSize(ep.file_size) }}
              </td>
              <td class="py-3 pl-3 pr-4 sm:pr-5 whitespace-nowrap font-mono text-[11px] text-[var(--v2-ink-subtle)]">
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
