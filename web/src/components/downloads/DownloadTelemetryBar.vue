<script setup lang="ts">
import { Zap, ArrowUp, Download, Check } from 'lucide-vue-next'
import { formatSpeed } from '../../utils/downloadFormat'

defineProps<{
  totalSpeedDown: number
  totalSpeedUp: number
  downloadingCount: number
  seedingCount: number
  completedCount: number
}>()
</script>

<template>
  <div class="grid grid-cols-2 lg:grid-cols-4 gap-3.5">
    <div class="v2-panel p-4 flex items-center justify-between gap-3">
      <div>
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)]">{{ $t('downloads.stats.speedDown') }}</div>
        <div class="text-xl font-bold font-mono tabular-nums text-[var(--v2-accent)] mt-1">{{ formatSpeed(totalSpeedDown) }}</div>
      </div>
      <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
        <Zap :size="18" />
      </div>
    </div>

    <div class="v2-panel p-4 flex items-center justify-between gap-3">
      <div>
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)]">{{ $t('downloads.stats.speedUp') }}</div>
        <div class="text-xl font-bold font-mono tabular-nums text-emerald-400 mt-1">{{ formatSpeed(totalSpeedUp) }}</div>
      </div>
      <div class="w-10 h-10 rounded-xl bg-emerald-500/12 text-emerald-400 flex items-center justify-center shrink-0">
        <ArrowUp :size="18" />
      </div>
    </div>

    <div class="v2-panel p-4 flex items-center justify-between gap-3">
      <div>
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)]">{{ $t('downloads.stats.downloading') }} / {{ $t('downloads.stats.seeding') }}</div>
        <div class="text-xl font-bold font-mono tabular-nums text-[var(--v2-ink)] mt-1">
          {{ downloadingCount }} <span class="text-xs font-normal text-[var(--v2-ink-subtle)]">/ {{ seedingCount }}</span>
        </div>
      </div>
      <div class="w-10 h-10 rounded-xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center shrink-0">
        <Download :size="18" />
      </div>
    </div>

    <div class="v2-panel p-4 flex items-center justify-between gap-3">
      <div>
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)]">{{ $t('downloads.stats.completed') }}</div>
        <div class="text-xl font-bold font-mono tabular-nums text-[var(--v2-ink)] mt-1">{{ completedCount }}</div>
      </div>
      <div class="w-10 h-10 rounded-xl bg-[var(--v2-surface-2)] text-emerald-400 flex items-center justify-center shrink-0">
        <Check :size="18" />
      </div>
    </div>
  </div>
</template>
