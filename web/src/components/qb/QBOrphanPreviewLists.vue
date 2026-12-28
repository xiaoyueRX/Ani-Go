<script setup lang="ts">
import type { OrphanCleanupResult, OrphanTorrent } from '../QBHealthPanel.vue'

defineProps<{
  previewResult: OrphanCleanupResult
  executableBatchCandidates: OrphanTorrent[]
  executableBytes: number
  executableBatchOverflow: number
  maxBatch: number
  formatSize: (bytes?: number) => string
  translateReason: (reason: string) => string
  formatBlockReason: (reason: string) => string
}>()
</script>

<template>
  <!-- 影响摘要 3 卡（375px 单列，sm+ 三列） -->
  <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
    <div class="v2-panel-muted p-3">
      <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.willDelete') }}</div>
      <div
        class="text-lg font-bold font-mono tabular-nums mt-0.5"
        :class="executableBatchCandidates.length > 0 ? 'text-red-400' : 'text-[var(--v2-ink)]'"
      >
        {{ executableBatchCandidates.length }}
      </div>
    </div>
    <div class="v2-panel-muted p-3">
      <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.impactSpace') }}</div>
      <div class="text-lg font-bold font-mono tabular-nums text-[var(--v2-ink)] mt-0.5">
        {{ formatSize(executableBytes) }}
      </div>
    </div>
    <div class="v2-panel-muted p-3">
      <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('downloads.orphans.modal.willSkip') }}</div>
      <div class="text-lg font-bold font-mono tabular-nums text-sky-400 mt-0.5">
        {{ previewResult.skipped.length }}
      </div>
    </div>
  </div>

  <p v-if="executableBatchOverflow > 0" class="text-[11px] text-amber-400">
    {{ $t('downloads.orphans.modal.batchLimitHint', {
      max: maxBatch,
      overflow: executableBatchOverflow,
    }) }}
  </p>

  <!-- 待清理影响清单 -->
  <div class="space-y-1.5">
    <div class="text-xs font-semibold text-[var(--v2-ink)]">
      {{ $t('downloads.orphans.modal.impactListTitle', { count: executableBatchCandidates.length }) }}
    </div>
    <div v-if="executableBatchCandidates.length === 0" class="v2-panel-muted p-3 text-xs text-[var(--v2-ink-muted)]">
      {{ $t('downloads.orphans.modal.noExecutable') }}
    </div>
    <div v-else class="max-h-52 overflow-y-auto space-y-1.5 pr-0.5">
      <div
        v-for="item in executableBatchCandidates"
        :key="item.hash"
        class="v2-panel-muted px-3 py-2 flex items-center justify-between gap-2 text-xs"
      >
        <div class="min-w-0 flex-1">
          <div class="font-semibold text-[var(--v2-ink)] truncate" :title="item.name">{{ item.name }}</div>
          <div class="text-[11px] font-mono text-[var(--v2-ink-subtle)] flex flex-wrap items-center gap-1.5">
            <span>#{{ item.hash.slice(0, 8) }}</span>
            <span>•</span>
            <span>{{ item.status }}</span>
            <span>•</span>
            <span>{{ item.reasons.map(translateReason).join(' / ') }}</span>
          </div>
        </div>
        <span class="font-mono text-[11px] text-[var(--v2-ink-muted)] shrink-0">
          {{ formatSize(item.size) }}
        </span>
      </div>
    </div>
  </div>

  <!-- 后端拦截跳过清单 -->
  <div v-if="previewResult.skipped.length > 0" class="space-y-1.5">
    <div class="text-xs font-semibold text-[var(--v2-ink-muted)]">
      {{ $t('downloads.orphans.modal.skippedListTitle', { count: previewResult.skipped.length }) }}
    </div>
    <div class="max-h-32 overflow-y-auto space-y-1 pr-0.5">
      <div
        v-for="item in previewResult.skipped"
        :key="`${item.hash}-${item.reason}`"
        class="px-2.5 py-1.5 rounded-lg bg-[var(--v2-surface-2)]/70 border border-[var(--v2-border)] text-[11px] flex items-center justify-between gap-2"
      >
        <span class="truncate text-[var(--v2-ink-muted)]">
          #{{ item.hash.slice(0, 8) }} {{ item.name || '' }}
        </span>
        <span class="text-sky-400 shrink-0">{{ formatBlockReason(item.reason || '') }}</span>
      </div>
    </div>
  </div>
</template>
