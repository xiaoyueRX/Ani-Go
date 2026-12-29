<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertTriangle } from 'lucide-vue-next'
import type { Episode } from '../../composables/useSubscriptionDetailActions'
import type { AssignmentDraft } from './episodeStatusMeta'

defineProps<{
  ep: Episode
  updatingEps: Set<number>
  bulkActionLoading: boolean
  reviewErrors: Record<number, string>
  assignment: AssignmentDraft | null
  validAssignment: boolean
  checkingTasks: boolean
  reviewConfirmation: (ep: Episode) => 'assign' | 'movie' | undefined
  episodeTaskState: (ep: Episode) => string | undefined
  boundTaskKey: (ep: Episode) => string
  retryOrganize: (ep: Episode, correction?: { confirm_movie: true } | { season: number; number: number }) => void | Promise<void>
  retryWithAssignment: (ep: Episode) => void
  editAssignment: (ep: Episode) => void
  clearAssignment: () => void
}>()

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <div v-if="ep.status === 'needs_review'" class="min-w-48 max-w-sm space-y-1.5">
    <p class="text-xs whitespace-normal break-words text-[var(--v2-ink)]">
      {{ ep.review_reason || t('detail.review.noReason') }}
    </p>
    <p v-if="ep.source_file" class="text-[11px] break-all text-[var(--v2-ink-muted)]">
      <span class="font-semibold">{{ t('detail.review.source') }}</span> {{ ep.source_file }}
    </p>
    <p v-if="reviewErrors[ep.id]" role="alert" class="text-xs text-red-400 break-words">
      {{ reviewErrors[ep.id] }}
    </p>
    <button
      v-if="ep.can_retry_organize"
      type="button"
      class="v2-btn v2-btn-sm border-amber-500/40 text-amber-400 hover:bg-amber-500/10"
      :disabled="updatingEps.has(ep.id) || bulkActionLoading"
      @click="retryOrganize(ep)"
    >
      {{ t(ep.review_kind ? 'detail.review.recheck' : 'detail.review.retry') }}
    </button>
    <form
      v-if="reviewConfirmation(ep) === 'assign' && assignment && assignment.id === ep.id && assignment.sourceFile === ep.source_file"
      @submit.prevent="retryWithAssignment(ep)"
    >
      <fieldset class="space-y-2" :disabled="updatingEps.has(ep.id) || bulkActionLoading">
        <div class="flex gap-2">
          <label class="text-xs">
            {{ t('detail.review.season') }}
            <input v-model.number="assignment.season" type="number" min="0" max="99" step="1" required class="v2-input v2-input-sm block w-20">
          </label>
          <label class="text-xs">
            {{ t('detail.review.episode') }}
            <input v-model.number="assignment.number" type="number" min="0" max="2000" step="any" required class="v2-input v2-input-sm block w-20">
          </label>
        </div>
        <div class="flex flex-wrap gap-2">
          <button type="submit" class="v2-btn v2-btn-sm border-amber-500/40 text-amber-400 hover:bg-amber-500/10" :disabled="!validAssignment">
            {{ t('detail.review.assignAndRetry') }}
          </button>
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="clearAssignment">
            {{ t('detail.bulk.cancel') }}
          </button>
        </div>
      </fieldset>
    </form>
    <div v-else class="flex flex-wrap gap-2">
      <button
        v-if="reviewConfirmation(ep) === 'assign'"
        type="button"
        class="v2-btn v2-btn-sm border-amber-500/40 text-amber-400 hover:bg-amber-500/10"
        :disabled="updatingEps.has(ep.id) || bulkActionLoading"
        @click="editAssignment(ep)"
      >
        {{ t('detail.review.assign') }}
      </button>
      <button
        v-else-if="reviewConfirmation(ep) === 'movie'"
        type="button"
        class="v2-btn v2-btn-sm border-amber-500/40 text-amber-400 hover:bg-amber-500/10 h-auto min-h-6 whitespace-normal"
        :disabled="updatingEps.has(ep.id) || bulkActionLoading"
        @click="retryOrganize(ep, { confirm_movie: true })"
      >
        {{ t('detail.review.confirmMovie') }}
      </button>
      <p v-else-if="ep.review_kind === 'episode_identity' || ep.review_kind === 'movie_selection'" class="text-xs text-[var(--v2-ink-muted)]">
        {{ t('detail.review.missingSource') }}
      </p>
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
  <span v-else-if="episodeTaskState(ep) === 'present'" class="text-xs text-[var(--v2-ink-muted)]">
    {{ t('detail.tasks.present') }}
  </span>
  <span v-else class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">
    {{ t('detail.logs.integrity.verified') }}
  </span>
</template>
