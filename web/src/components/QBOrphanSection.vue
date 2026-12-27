<script setup lang="ts">
import { CheckCircle2, Shield, X } from 'lucide-vue-next'
import type { OrphanScanReport, OrphanTorrent } from './QBHealthPanel.vue'

defineProps<{
  show: boolean
  report: OrphanScanReport | null
  loading: boolean
  error: string
  checkLocalFiles: boolean
  removableOrphans: OrphanTorrent[]
  selectedHashes: string[]
  selectedSet: Set<string>
  selectedBytes: number
  maxBatch: number
  formatSize: (bytes?: number) => string
  formatProgress: (p?: number) => string
  formatTime: (iso?: string) => string
  translateReason: (reason: string) => string
}>()

const emit = defineEmits<{
  'update:checkLocalFiles': [value: boolean]
  clearError: []
  selectAllRemovable: []
  clearSelection: []
  toggleSelection: [hash: string]
}>()
</script>

<template>
  <!-- 孤儿种子扫描与清单区域 -->
  <div v-if="show || report || error" class="p-4 sm:px-5 space-y-3">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
      <div class="flex flex-wrap items-center gap-2">
        <h3 class="text-xs font-bold text-[var(--v2-ink)]">
          {{ $t('downloads.orphans.title') }}
        </h3>
        <template v-if="report">
          <span class="v2-pill font-mono text-[11px]">
            {{ $t('downloads.orphans.summary.detected', { count: report.orphan_count }) }}
          </span>
          <span
            class="inline-flex items-center px-2 py-0.5 rounded-full border font-mono text-[11px] font-semibold"
            :class="report.removable_count > 0
              ? 'bg-red-500/12 text-red-400 border-red-500/35'
              : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]'"
          >
            {{ $t('downloads.orphans.summary.removable', { count: report.removable_count }) }}
          </span>
          <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border border-[var(--v2-border)] bg-[var(--v2-surface-2)] font-mono text-[11px] text-[var(--v2-ink-muted)]">
            <Shield :size="10" />
            <span>{{ $t('downloads.orphans.summary.protected', { count: report.protected_count }) }}</span>
          </span>
          <span class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">
            {{ formatSize(report.total_bytes) }}
          </span>
        </template>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <label class="inline-flex items-center gap-1.5 text-[11px] text-[var(--v2-ink-muted)] cursor-pointer select-none">
          <input
            :checked="checkLocalFiles"
            type="checkbox"
            class="checkbox checkbox-xs checkbox-primary"
            :disabled="loading"
            @change="emit('update:checkLocalFiles', ($event.target as HTMLInputElement).checked)"
          />
          <span>{{ $t('downloads.orphans.checkLocalFiles') }}</span>
        </label>

        <button
          v-if="removableOrphans.length > 0"
          type="button"
          class="v2-btn v2-btn-ghost v2-btn-sm"
          @click="emit('selectAllRemovable')"
        >
          {{ $t('downloads.orphans.selectRemovable') }}
        </button>

        <button
          v-if="selectedHashes.length > 0"
          type="button"
          class="v2-btn v2-btn-ghost v2-btn-sm"
          @click="emit('clearSelection')"
        >
          {{ $t('downloads.orphans.clearSelection') }}
        </button>
      </div>
    </div>

    <div v-if="error" role="alert" class="p-3 rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 text-xs flex items-center justify-between gap-2">
      <span>{{ error }}</span>
      <button type="button" class="p-1 rounded hover:bg-red-500/20" @click="emit('clearError')">
        <X :size="13" />
      </button>
    </div>

    <div v-else-if="loading && !report" class="h-16 v2-panel-muted animate-pulse"></div>

    <div v-else-if="report && report.orphans.length === 0" class="flex items-center gap-2 text-xs text-emerald-400/90 py-1">
      <CheckCircle2 :size="14" class="shrink-0" />
      <span>{{ $t('downloads.orphans.empty') }}</span>
    </div>

    <template v-else-if="report">
      <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-[var(--v2-ink-muted)]">
        <span class="font-mono">
          {{ $t('downloads.orphans.selectedInfo', {
            count: selectedHashes.length,
            max: maxBatch,
            size: formatSize(selectedBytes),
          }) }}
        </span>
        <span v-if="report.scanned_at" class="font-mono text-[var(--v2-ink-subtle)]">
          {{ $t('downloads.orphans.scannedAt', { time: formatTime(report.scanned_at) }) }}
        </span>
      </div>

      <div class="space-y-2 max-h-72 overflow-y-auto pr-0.5">
        <label
          v-for="orphan in report.orphans"
          :key="orphan.hash"
          class="v2-panel-muted px-3 py-2.5 flex items-start gap-3 transition-colors"
          :class="orphan.protected
            ? 'opacity-75 cursor-not-allowed'
            : 'cursor-pointer hover:border-[var(--v2-border-strong)]'"
        >
          <input
            type="checkbox"
            class="checkbox checkbox-xs checkbox-error mt-1 shrink-0"
            :checked="selectedSet.has(orphan.hash)"
            :disabled="orphan.protected || (!selectedSet.has(orphan.hash) && selectedHashes.length >= maxBatch)"
            @change="emit('toggleSelection', orphan.hash)"
          />

          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-xs font-semibold text-[var(--v2-ink)] break-all">{{ orphan.name }}</span>
              <span class="px-1.5 py-0.5 rounded border border-[var(--v2-border)] bg-[var(--v2-surface)] font-mono text-[10px] text-[var(--v2-ink-muted)]">
                {{ orphan.status }}
              </span>
              <span
                v-for="reason in orphan.reasons"
                :key="reason"
                class="px-1.5 py-0.5 rounded border text-[10px] font-semibold"
                :class="reason === 'missing_files'
                  ? 'bg-red-500/15 text-red-400 border-red-500/35'
                  : 'bg-amber-500/15 text-amber-400 border-amber-500/35'"
              >
                {{ translateReason(reason) }}
              </span>
              <span
                v-if="orphan.protected"
                class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-sky-500/35 bg-sky-500/12 text-sky-400 text-[10px] font-semibold"
              >
                <Shield :size="10" />
                <span>{{ $t('downloads.orphans.protectedBadge') }}</span>
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--v2-ink-subtle)]">
              <span>#{{ orphan.hash.slice(0, 8) }}</span>
              <span>•</span>
              <span>{{ formatSize(orphan.size) }}</span>
              <span>•</span>
              <span>{{ formatProgress(orphan.progress) }}</span>
              <template v-if="orphan.category">
                <span>•</span>
                <span>{{ orphan.category }}</span>
              </template>
            </div>

            <div
              v-if="orphan.protected && orphan.protected_reasons?.length"
              class="text-[11px] text-sky-400/90"
            >
              {{ $t('downloads.orphans.protectedReasonPrefix') }}
              {{ orphan.protected_reasons.map(translateReason).join(' · ') }}
            </div>
          </div>
        </label>
      </div>
    </template>
  </div>
</template>
