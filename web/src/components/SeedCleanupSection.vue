<script setup lang="ts">
import { Play, RefreshCw, Save, Shield, ShieldCheck, Trash2 } from 'lucide-vue-next'
import type { CleanupFormState, SeedCleanupReport } from '../composables/useMediaSyncCleanup'
import SeedCleanupReportCard from './SeedCleanupReportCard.vue'

defineProps<{
  cleanupForm: CleanupFormState
  cleanupError: string
  savingCleanup: boolean
  previewingCleanup: boolean
  executingCleanup: boolean
  showExecuteConfirm: boolean
  showCandidateList: boolean
  lastCleanupReport: SeedCleanupReport | null
  formatBytes: (bytes: number) => string
}>()

defineEmits<{
  save: []
  preview: []
  execute: []
  retry: []
  'update:showExecuteConfirm': [value: boolean]
  'update:showCandidateList': [value: boolean]
}>()
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <ShieldCheck :size="16" class="text-[var(--v2-accent)]" />
        <h4 class="text-xs font-bold uppercase tracking-wider text-[var(--v2-ink)]">
          {{ $t('settings.syncCleanup.cleanupSectionTitle') }}
        </h4>
      </div>
      <div class="flex items-center gap-4 flex-wrap">
        <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input v-model="cleanupForm.enabled" type="checkbox" :aria-label="$t('settings.syncCleanup.cleanupEnabled')" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0" />
          <span>{{ $t('settings.syncCleanup.cleanupEnabled') }}</span>
        </label>
        <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input v-model="cleanupForm.dry_run" type="checkbox" :aria-label="$t('settings.syncCleanup.dryRunMode')" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-amber-500 cursor-pointer shrink-0" />
          <span>{{ $t('settings.syncCleanup.dryRunMode') }}</span>
        </label>
      </div>
    </div>

    <div
      v-if="cleanupError"
      class="rounded-xl border border-red-500/30 bg-red-500/8 px-3 py-2 text-xs text-red-400 flex flex-wrap items-center justify-between gap-2"
    >
      <span class="min-w-0 break-words">{{ cleanupError }}</span>
      <button type="button" class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300" @click="$emit('retry')">
        <RefreshCw :size="12" />
        <span>{{ $t('settings.syncCleanup.retry') }}</span>
      </button>
    </div>

    <div class="rounded-xl border border-amber-500/30 bg-amber-500/8 p-3 text-xs text-amber-300/95 flex items-start gap-2.5">
      <Shield :size="15" class="shrink-0 mt-0.5 text-amber-400" />
      <span class="min-w-0 break-words">{{ $t('settings.syncCleanup.pathGuardNotice') }}</span>
    </div>

    <div class="grid sm:grid-cols-2 gap-3.5">
      <div class="space-y-1 sm:col-span-2">
        <label for="seed-cleanup-mode" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.cleanupMode') }}</label>
        <select id="seed-cleanup-mode" v-model="cleanupForm.mode" :aria-label="$t('settings.syncCleanup.cleanupMode')" class="v2-input cursor-pointer text-xs">
          <option value="watched_and_seeded">{{ $t('settings.syncCleanup.modeWatchedAndSeeded') }}</option>
          <option value="imported_age">{{ $t('settings.syncCleanup.modeImportedAge') }}</option>
          <option value="either">{{ $t('settings.syncCleanup.modeEither') }}</option>
        </select>
      </div>
      <div class="space-y-1">
        <label for="seed-cleanup-min-days" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.minSeedDays') }}</label>
        <input id="seed-cleanup-min-days" v-model.number="cleanupForm.min_seed_days" type="number" min="0" step="0.5" :aria-label="$t('settings.syncCleanup.minSeedDays')" class="v2-input font-mono text-xs" />
      </div>
      <div class="space-y-1">
        <label for="seed-cleanup-imported-age" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.importedAgeDays') }}</label>
        <input id="seed-cleanup-imported-age" v-model.number="cleanupForm.imported_age_days" type="number" min="0" step="0.5" :aria-label="$t('settings.syncCleanup.importedAgeDays')" class="v2-input font-mono text-xs" />
      </div>
      <div class="space-y-1">
        <label for="seed-cleanup-min-ratio" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.minRatio') }}</label>
        <input id="seed-cleanup-min-ratio" v-model.number="cleanupForm.min_ratio" type="number" min="0" step="0.1" :aria-label="$t('settings.syncCleanup.minRatio')" class="v2-input font-mono text-xs" />
      </div>
      <div class="space-y-1">
        <label for="seed-cleanup-interval" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.cleanupInterval') }}</label>
        <input id="seed-cleanup-interval" v-model="cleanupForm.interval" type="text" placeholder="6h" :aria-label="$t('settings.syncCleanup.cleanupInterval')" class="v2-input font-mono text-xs" />
      </div>
      <div class="space-y-1">
        <label for="seed-cleanup-max-batch" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.maxBatch') }}</label>
        <input id="seed-cleanup-max-batch" v-model.number="cleanupForm.max_batch" type="number" min="1" max="500" data-testid="cleanup-max-batch" :aria-label="$t('settings.syncCleanup.maxBatch')" class="v2-input font-mono text-xs" />
      </div>
      <div class="space-y-1">
        <label for="seed-cleanup-download-roots" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.downloadRoots') }}</label>
        <input id="seed-cleanup-download-roots" v-model="cleanupForm.download_roots_text" type="text" placeholder="/downloads" :aria-label="$t('settings.syncCleanup.downloadRoots')" class="v2-input font-mono text-xs" />
      </div>
      <div class="space-y-1 sm:col-span-2">
        <label for="seed-cleanup-media-roots" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.mediaRoots') }}</label>
        <input id="seed-cleanup-media-roots" v-model="cleanupForm.media_roots_text" type="text" placeholder="/TV" :aria-label="$t('settings.syncCleanup.mediaRoots')" class="v2-input font-mono text-xs" />
      </div>
      <div class="sm:col-span-2">
        <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input v-model="cleanupForm.delete_files" type="checkbox" :aria-label="$t('settings.syncCleanup.deleteFilesLabel')" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0" />
          <span>{{ $t('settings.syncCleanup.deleteFilesLabel') }}</span>
        </label>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="savingCleanup" @click="$emit('save')">
        <Save :size="13" />
        <span>{{ savingCleanup ? $t('settings.syncCleanup.saving') : $t('settings.syncCleanup.saveCleanupConfig') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="previewingCleanup" @click="$emit('preview')">
        <Play :size="13" />
        <span>{{ previewingCleanup ? $t('settings.syncCleanup.previewing') : $t('settings.syncCleanup.previewDryRun') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-sm border-red-500/40 text-red-400 hover:bg-red-500/10" :disabled="executingCleanup" @click="$emit('update:showExecuteConfirm', !showExecuteConfirm)">
        <Trash2 :size="13" />
        <span>{{ $t('settings.syncCleanup.executeCleanup') }}</span>
      </button>
    </div>

    <div
      v-if="showExecuteConfirm"
      class="rounded-xl border border-red-500/40 bg-red-500/10 p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
    >
      <p class="text-xs text-red-300">{{ $t('settings.syncCleanup.executeConfirmHint') }}</p>
      <div class="flex items-center gap-2 shrink-0 flex-wrap">
        <button type="button" class="v2-btn v2-btn-sm" @click="$emit('update:showExecuteConfirm', false)">
          {{ $t('common.cancel') }}
        </button>
        <button type="button" class="v2-btn v2-btn-sm bg-red-600 text-white border-red-600 hover:bg-red-500" :disabled="executingCleanup" @click="$emit('execute')">
          {{ executingCleanup ? $t('settings.syncCleanup.executing') : $t('settings.syncCleanup.confirmExecute') }}
        </button>
      </div>
    </div>

    <SeedCleanupReportCard
      v-if="lastCleanupReport"
      :report="lastCleanupReport"
      :show-candidate-list="showCandidateList"
      :format-bytes="formatBytes"
      @update:show-candidate-list="$emit('update:showCandidateList', $event)"
    >
      <template v-if="$slots.empty" #empty>
        <slot name="empty" />
      </template>
    </SeedCleanupReportCard>
  </div>
</template>
