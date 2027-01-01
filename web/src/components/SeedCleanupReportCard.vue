<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ChevronDown, ChevronUp } from 'lucide-vue-next'
import type { SeedCleanupReport } from '../composables/useMediaSyncCleanup'

defineProps<{
  report: SeedCleanupReport
  showCandidateList: boolean
  formatBytes: (bytes: number) => string
}>()

defineEmits<{
  'update:showCandidateList': [value: boolean]
}>()

const { t } = useI18n({ useScope: 'global' })

const knownActions = new Set(['would_delete', 'deleted', 'rejected', 'failed', 'skipped'])

function actionLabel(action: string): string {
  return knownActions.has(action) ? t(`settings.syncCleanup.action.${action}`) : action
}
</script>

<template>
  <div class="v2-panel-muted p-3.5 text-xs space-y-2.5">
    <div class="flex items-center justify-between gap-2 flex-wrap">
      <div class="flex items-center gap-2 flex-wrap">
        <span class="font-semibold text-[var(--v2-ink)]">
          {{ report.dry_run ? $t('settings.syncCleanup.dryRunResultTitle') : $t('settings.syncCleanup.execResultTitle') }}
        </span>
        <span class="v2-pill text-[10px]">
          {{ $t('settings.syncCleanup.eligibleBadge', { count: report.eligible_count }) }}
        </span>
        <span v-if="report.rejected_path_count > 0" class="v2-pill text-[10px] border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)]">
          {{ $t('settings.syncCleanup.rejectedBadge', { count: report.rejected_path_count }) }}
        </span>
        <span class="font-mono text-[11px] text-emerald-400">
          {{ formatBytes(report.reclaimed_bytes) }}
        </span>
      </div>
      <button
        v-if="report.items && report.items.length > 0"
        type="button"
        class="text-[11px] text-[var(--v2-accent)] inline-flex items-center gap-1 cursor-pointer bg-transparent border-0"
        @click="$emit('update:showCandidateList', !showCandidateList)"
      >
        <span>{{ showCandidateList ? $t('settings.syncCleanup.hideDetails') : $t('settings.syncCleanup.showDetails') }}</span>
        <ChevronUp v-if="showCandidateList" :size="12" />
        <ChevronDown v-else :size="12" />
      </button>
    </div>
    <p class="text-[var(--v2-ink-muted)] break-words">{{ report.message }}</p>
    <div
      v-if="report.watched_sync_warning?.trim()"
      role="status"
      data-testid="cleanup-watched-sync-warning"
      class="rounded-lg border border-amber-500/35 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-300 break-words"
    >
      {{ $t('settings.syncCleanup.watchedSyncWarning', { warning: report.watched_sync_warning }) }}
    </div>

    <slot v-if="!report.items?.length" name="empty">
      <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.syncCleanup.cleanupEmpty') }}</p>
    </slot>
    <div v-else-if="showCandidateList && report.items?.length" class="space-y-1.5 max-h-56 overflow-y-auto pt-1">
      <div
        v-for="item in report.items"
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
            {{ actionLabel(item.action) }}
          </span>
          <div v-if="item.skip_reason" class="text-[10px] text-[var(--v2-ink-subtle)] break-words">
            {{ item.skip_reason }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
