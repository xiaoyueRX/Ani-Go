<script setup lang="ts">
import { ChevronDown, ChevronUp, Play, RefreshCw, Save, Shield, ShieldCheck, Trash2 } from 'lucide-vue-next'
import type { CleanupFormState, SeedCleanupReport } from '../composables/useMediaSyncCleanup'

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
          <input v-model="cleanupForm.enabled" type="checkbox" class="toggle toggle-xs toggle-primary" />
          <span>{{ $t('settings.syncCleanup.cleanupEnabled') }}</span>
        </label>
        <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input v-model="cleanupForm.dry_run" type="checkbox" class="toggle toggle-xs toggle-warning" />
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
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.cleanupMode') }}</label>
        <select v-model="cleanupForm.mode" class="v2-input cursor-pointer text-xs">
          <option value="watched_and_seeded">{{ $t('settings.syncCleanup.modeWatchedAndSeeded') }}</option>
          <option value="imported_age">{{ $t('settings.syncCleanup.modeImportedAge') }}</option>
          <option value="either">{{ $t('settings.syncCleanup.modeEither') }}</option>
        </select>
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.minSeedDays') }}</label>
        <input v-model.number="cleanupForm.min_seed_days" type="number" min="0" step="0.5" class="v2-input font-mono text-xs" />
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.importedAgeDays') }}</label>
        <input v-model.number="cleanupForm.imported_age_days" type="number" min="0" step="0.5" class="v2-input font-mono text-xs" />
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.minRatio') }}</label>
        <input v-model.number="cleanupForm.min_ratio" type="number" min="0" step="0.1" class="v2-input font-mono text-xs" />
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.cleanupInterval') }}</label>
        <input v-model="cleanupForm.interval" type="text" placeholder="6h" class="v2-input font-mono text-xs" />
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.maxBatch') }}</label>
        <input
          v-model.number="cleanupForm.max_batch"
          type="number"
          min="1"
          max="500"
          data-testid="cleanup-max-batch"
          class="v2-input font-mono text-xs"
        />
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.downloadRoots') }}</label>
        <input
          v-model="cleanupForm.download_roots_text"
          type="text"
          placeholder="/downloads"
          class="v2-input font-mono text-xs"
        />
      </div>

      <div class="space-y-1 sm:col-span-2">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.mediaRoots') }}</label>
        <input
          v-model="cleanupForm.media_roots_text"
          type="text"
          placeholder="/TV"
          class="v2-input font-mono text-xs"
        />
      </div>

      <div class="sm:col-span-2">
        <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input v-model="cleanupForm.delete_files" type="checkbox" class="checkbox checkbox-xs checkbox-primary" />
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
      <button
        type="button"
        class="v2-btn v2-btn-sm border-red-500/40 text-red-400 hover:bg-red-500/10"
        :disabled="executingCleanup"
        @click="$emit('update:showExecuteConfirm', !showExecuteConfirm)"
      >
        <Trash2 :size="13" />
        <span>{{ $t('settings.syncCleanup.executeCleanup') }}</span>
      </button>
    </div>

    <!-- 二次确认条（防止误触实删，支持 Escape 关闭） -->
    <div
      v-if="showExecuteConfirm"
      class="rounded-xl border border-red-500/40 bg-red-500/10 p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
    >
      <p class="text-xs text-red-300">{{ $t('settings.syncCleanup.executeConfirmHint') }}</p>
      <div class="flex items-center gap-2 shrink-0 flex-wrap">
        <button type="button" class="v2-btn v2-btn-sm" @click="$emit('update:showExecuteConfirm', false)">
          {{ $t('common.cancel') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm bg-red-600 text-white border-red-600 hover:bg-red-500"
          :disabled="executingCleanup"
          @click="$emit('execute')"
        >
          {{ executingCleanup ? $t('settings.syncCleanup.executing') : $t('settings.syncCleanup.confirmExecute') }}
        </button>
      </div>
    </div>

    <!-- 清旧种预演 / 执行摘要 -->
    <div v-if="lastCleanupReport" class="v2-panel-muted p-3.5 text-xs space-y-2.5">
      <div class="flex items-center justify-between gap-2 flex-wrap">
        <div class="flex items-center gap-2 flex-wrap">
          <span class="font-semibold text-[var(--v2-ink)]">
            {{ lastCleanupReport.dry_run ? $t('settings.syncCleanup.dryRunResultTitle') : $t('settings.syncCleanup.execResultTitle') }}
          </span>
          <span class="v2-pill text-[10px]">
            {{ $t('settings.syncCleanup.eligibleBadge', { count: lastCleanupReport.eligible_count }) }}
          </span>
          <span v-if="lastCleanupReport.rejected_path_count > 0" class="badge badge-warning badge-xs">
            {{ $t('settings.syncCleanup.rejectedBadge', { count: lastCleanupReport.rejected_path_count }) }}
          </span>
          <span class="font-mono text-[11px] text-emerald-400">
            {{ formatBytes(lastCleanupReport.reclaimed_bytes) }}
          </span>
        </div>
        <button
          v-if="lastCleanupReport.items && lastCleanupReport.items.length > 0"
          type="button"
          class="text-[11px] text-[var(--v2-accent)] inline-flex items-center gap-1 cursor-pointer bg-transparent border-0"
          @click="$emit('update:showCandidateList', !showCandidateList)"
        >
          <span>{{ showCandidateList ? $t('settings.syncCleanup.hideDetails') : $t('settings.syncCleanup.showDetails') }}</span>
          <ChevronUp v-if="showCandidateList" :size="12" />
          <ChevronDown v-else :size="12" />
        </button>
      </div>
      <p class="text-[var(--v2-ink-muted)] break-words">{{ lastCleanupReport.message }}</p>

      <slot v-if="!lastCleanupReport.items?.length" name="empty" />
      <div v-else-if="showCandidateList && lastCleanupReport.items?.length" class="space-y-1.5 max-h-56 overflow-y-auto pt-1">
        <div
          v-for="item in lastCleanupReport.items"
          :key="item.hash + item.name"
          class="flex flex-col sm:flex-row sm:items-center justify-between gap-2 rounded-lg border border-[var(--v2-border)] px-2.5 py-1.5 text-[11px]"
        >
          <div class="min-w-0">
            <div class="font-medium text-[var(--v2-ink)] truncate">{{ item.name }}</div>
            <div class="text-[var(--v2-ink-subtle)] font-mono truncate">
              {{ item.save_path || '-' }} · {{ item.seeding_days }}d / R {{ item.ratio }}
            </div>
          </div>
          <div class="shrink-0 flex sm:flex-col items-center sm:items-end justify-between gap-1">
            <span
              class="px-2 py-0.5 rounded-full text-[10px] font-semibold"
              :class="{
                'bg-emerald-500/15 text-emerald-400': item.action === 'would_delete' || item.action === 'deleted',
                'bg-amber-500/15 text-amber-400': item.action === 'rejected',
                'bg-red-500/15 text-red-400': item.action === 'failed',
                'bg-slate-500/15 text-[var(--v2-ink-muted)]': item.action === 'skipped',
              }"
            >
              {{ item.action }}
            </span>
            <div v-if="item.skip_reason" class="text-[10px] text-[var(--v2-ink-subtle)] break-all">
              {{ item.skip_reason }}
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
