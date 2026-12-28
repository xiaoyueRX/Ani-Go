<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { FileReportRow, RecheckResult } from '../../composables/useSubscriptionDetailActions'

interface FileReportData {
  rows: FileReportRow[]
  checkedAt: number
  volumeGuarded: boolean | null
}

withDefaults(defineProps<{
  fileReport?: FileReportData | null
  recheckResults?: RecheckResult[]
  recheckCounts?: { queued: number; failed: number; skipped: number }
  verifyingFiles?: boolean
  bulkActionLoading?: boolean
  updatingEps?: Set<number>
  restoreFile?: (row: FileReportRow) => void | Promise<void>
  locale?: string
}>(), {
  fileReport: null,
  recheckResults: () => [],
  recheckCounts: () => ({ queued: 0, failed: 0, skipped: 0 }),
  verifyingFiles: false,
  bulkActionLoading: false,
  updatingEps: () => new Set<number>(),
  restoreFile: () => {},
  locale: 'zh',
})

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <details v-if="fileReport" open class="v2-panel p-4 text-xs sm:text-sm space-y-2">
    <summary class="cursor-pointer font-semibold text-[var(--v2-ink)]" aria-live="polite">
      {{ t('detail.files.result', { count: fileReport.rows.length, time: new Date(fileReport.checkedAt).toLocaleTimeString(locale) }) }}
    </summary>
    <p v-if="fileReport.volumeGuarded === false" class="mt-2 text-xs text-[var(--v2-ink-muted)]">{{ t('detail.files.currentPath') }}</p>
    <p v-if="fileReport.rows.some(row => row.status === 'missing')" class="mt-2 text-xs text-[var(--v2-ink-muted)]">{{ t('detail.files.restoreHelp') }}</p>
    <ul class="mt-2 max-h-60 space-y-1.5 overflow-y-auto break-all">
      <li v-for="row in fileReport.rows" :key="row.id">
        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5">
          <div class="min-w-0">
            <span class="font-medium">{{ row.name }}</span> · {{ t(`detail.files.${row.status}`) }}
            <template v-if="row.status === 'size_mismatch'"> · {{ t('detail.files.sizes', { expected: row.expected_size?.toLocaleString(locale), actual: row.actual_size?.toLocaleString(locale) }) }}</template>
            <template v-if="row.reason"> · {{ t(`detail.files.reason.${row.reason}`) }}</template>
            <span v-if="row.restoreError" role="alert" class="block text-error">{{ row.restoreError }}</span>
          </div>
          <button
            v-if="row.status === 'missing'"
            type="button"
            class="btn btn-outline btn-xs self-start sm:self-center shrink-0"
            :disabled="verifyingFiles || bulkActionLoading || updatingEps.has(row.id)"
            @click="restoreFile(row)"
          >
            {{ t(row.restoring ? 'detail.files.restoring' : 'detail.files.restore') }}
          </button>
        </div>
      </li>
    </ul>
  </details>

  <details v-if="recheckResults.length" open class="v2-panel p-4 text-xs sm:text-sm space-y-2">
    <summary class="cursor-pointer font-semibold text-[var(--v2-ink)]">
      <span aria-live="polite">{{ t('detail.bulk.recheckResults', recheckCounts) }}</span>
    </summary>
    <ul class="mt-2 max-h-60 space-y-1 overflow-y-auto break-all">
      <li v-for="result in recheckResults" :key="result.id">
        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1.5">
          <span class="font-medium min-w-0">{{ result.name }}</span>
          <span class="text-[var(--v2-ink-muted)] sm:shrink-0">
            {{ t(`detail.bulk.${result.status}`) }}<template v-if="result.reason"> · {{ result.reason }}</template>
          </span>
        </div>
      </li>
    </ul>
  </details>
</template>
