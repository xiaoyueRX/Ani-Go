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
  <div class="grid grid-cols-2 lg:grid-cols-4 gap-2 sm:gap-2.5">
    <div class="v2-panel px-3 py-2 sm:px-3.5 sm:py-2.5 flex items-center justify-between gap-2 min-w-0">
      <div class="min-w-0">
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.stats.speedDown') }}</div>
        <div class="text-base sm:text-lg font-bold font-mono tabular-nums leading-tight text-[var(--v2-accent)] mt-0.5 truncate">{{ formatSpeed(totalSpeedDown) }}</div>
      </div>
      <div class="w-8 h-8 sm:w-9 sm:h-9 rounded-lg sm:rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
        <Zap :size="15" />
      </div>
    </div>

    <div class="v2-panel px-3 py-2 sm:px-3.5 sm:py-2.5 flex items-center justify-between gap-2 min-w-0">
      <div class="min-w-0">
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.stats.speedUp') }}</div>
        <div class="text-base sm:text-lg font-bold font-mono tabular-nums leading-tight text-emerald-400 mt-0.5 truncate">{{ formatSpeed(totalSpeedUp) }}</div>
      </div>
      <div class="w-8 h-8 sm:w-9 sm:h-9 rounded-lg sm:rounded-xl bg-emerald-500/12 text-emerald-400 flex items-center justify-center shrink-0">
        <ArrowUp :size="15" />
      </div>
    </div>

    <div class="v2-panel px-3 py-2 sm:px-3.5 sm:py-2.5 flex items-center justify-between gap-2 min-w-0">
      <div class="min-w-0">
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.stats.downloading') }} / {{ $t('downloads.stats.seeding') }}</div>
        <div class="text-base sm:text-lg font-bold font-mono tabular-nums leading-tight text-[var(--v2-ink)] mt-0.5 truncate">
          {{ downloadingCount }} <span class="text-xs font-normal text-[var(--v2-ink-subtle)]">/ {{ seedingCount }}</span>
        </div>
      </div>
      <div class="w-8 h-8 sm:w-9 sm:h-9 rounded-lg sm:rounded-xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center shrink-0">
        <Download :size="15" />
      </div>
    </div>

    <div class="v2-panel px-3 py-2 sm:px-3.5 sm:py-2.5 flex items-center justify-between gap-2 min-w-0">
      <div class="min-w-0">
        <div class="text-[11px] font-medium text-[var(--v2-ink-muted)] truncate">{{ $t('downloads.stats.completed') }}</div>
        <div class="text-base sm:text-lg font-bold font-mono tabular-nums leading-tight text-[var(--v2-ink)] mt-0.5 truncate">{{ completedCount }}</div>
      </div>
      <div class="w-8 h-8 sm:w-9 sm:h-9 rounded-lg sm:rounded-xl bg-[var(--v2-surface-2)] text-emerald-400 flex items-center justify-center shrink-0">
        <Check :size="15" />
      </div>
    </div>
  </div>
</template>
