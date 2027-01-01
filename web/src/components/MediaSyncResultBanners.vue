<script setup lang="ts">
import type { ConnectionTestResult, MediaSyncReport } from '../composables/useMediaSyncCleanup'

defineProps<{
  connectionTestResult: ConnectionTestResult | null
  lastSyncReport: MediaSyncReport | null
}>()
</script>

<template>
  <div
    v-if="connectionTestResult"
    class="v2-panel-muted p-3 text-xs flex flex-wrap items-center justify-between gap-2"
    :class="connectionTestResult.ok ? 'border-emerald-500/35' : 'border-red-500/35'"
  >
    <span class="min-w-0 break-words" :class="connectionTestResult.ok ? 'text-emerald-400' : 'text-red-400'">
      {{ connectionTestResult.message }}
      <template v-if="connectionTestResult.server_name">
        ({{ connectionTestResult.server_name }}<template v-if="connectionTestResult.version"> {{ connectionTestResult.version }}</template>)
      </template>
      <template v-if="connectionTestResult.error"> — {{ connectionTestResult.error }}</template>
    </span>
    <span class="font-mono text-[11px] text-[var(--v2-ink-subtle)] shrink-0">{{ connectionTestResult.latency_ms }}ms</span>
  </div>

  <div v-if="lastSyncReport" class="v2-panel-muted p-3 text-xs space-y-1.5 min-w-0">
    <div class="flex items-center justify-between gap-2 flex-wrap">
      <span class="font-semibold text-[var(--v2-ink)]">{{ $t('settings.syncCleanup.lastSyncTitle') }}</span>
      <span class="font-mono text-[11px] text-[var(--v2-ink-subtle)]">{{ lastSyncReport.finished_at }}</span>
    </div>
    <p class="text-[var(--v2-ink-muted)] break-words">{{ lastSyncReport.message }}</p>
    <details v-if="lastSyncReport.warnings?.length" class="pt-1 border-t border-amber-500/20">
      <summary class="cursor-pointer select-none font-medium text-amber-500 break-words">
        {{ $t('settings.syncCleanup.lastSyncWarnings', { count: lastSyncReport.warnings.length }) }}
      </summary>
      <ul class="mt-1 space-y-1 pl-4 list-disc text-amber-400/90 break-words min-w-0">
        <li v-for="(item, idx) in lastSyncReport.warnings" :key="`w-${idx}`" class="break-words">{{ item }}</li>
      </ul>
    </details>
    <details v-if="lastSyncReport.errors?.length" class="pt-1 border-t border-red-500/20" open>
      <summary class="cursor-pointer select-none font-medium text-red-400 break-words">
        {{ $t('settings.syncCleanup.lastSyncErrors', { count: lastSyncReport.errors.length }) }}
      </summary>
      <ul class="mt-1 space-y-1 pl-4 list-disc text-red-400/90 break-words min-w-0">
        <li v-for="(item, idx) in lastSyncReport.errors" :key="`e-${idx}`" class="break-words">{{ item }}</li>
      </ul>
    </details>
  </div>
</template>
