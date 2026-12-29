<script setup lang="ts">
import { RefreshCw, AlertTriangle, X, Download, Settings } from 'lucide-vue-next'

defineProps<{
  mode: 'unconfigured' | 'error' | 'loading' | 'empty'
  error?: string
  hasActiveFilter?: boolean
}>()

const emit = defineEmits<{
  'configure': []
  'retry': []
  'dismiss-error': []
}>()
</script>

<template>
  <div v-if="mode === 'unconfigured'" class="v2-panel p-8 sm:p-10 text-center space-y-4 border border-amber-500/25">
    <div class="w-12 h-12 rounded-2xl bg-amber-500/15 text-amber-400 flex items-center justify-center mx-auto">
      <Download :size="22" />
    </div>
    <div class="space-y-1 max-w-md mx-auto">
      <h3 class="text-base font-bold text-[var(--v2-ink)]">{{ $t('downloadsP6.disconnectedTitle') }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('downloadsP6.disconnectedDesc') }}</p>
    </div>
    <div class="flex flex-wrap items-center justify-center gap-2.5 pt-1">
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="emit('configure')">
        <Settings :size="14" /><span>{{ $t('downloadsP6.configureBtn') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-sm" @click="emit('retry')">
        <RefreshCw :size="13" /><span>{{ $t('downloadsP6.retryBtn') }}</span>
      </button>
    </div>
    <details class="text-[11px] text-[var(--v2-ink-subtle)] font-mono max-w-xl mx-auto">
      <summary class="cursor-pointer hover:text-[var(--v2-ink-muted)]">{{ $t('downloadsP6.rawDetails') }}</summary>
      <p class="mt-2 p-2.5 rounded-lg bg-[var(--v2-surface-2)] text-left break-all">{{ error }}</p>
    </details>
  </div>

  <div v-else-if="mode === 'error'" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex items-start justify-between gap-3">
    <div class="flex items-start gap-3 min-w-0">
      <AlertTriangle :size="18" class="shrink-0 mt-0.5" />
      <div class="min-w-0">
        <h4 class="font-semibold text-xs">{{ $t('downloads.error.title') }}</h4>
        <p class="text-xs opacity-85 mt-0.5 break-all">{{ error }}</p>
      </div>
    </div>
    <button type="button" class="p-1 rounded hover:bg-red-500/20 shrink-0" :aria-label="$t('common.close')" @click="emit('dismiss-error')">
      <X :size="14" />
    </button>
  </div>

  <div v-else-if="mode === 'loading'" class="space-y-3">
    <div v-for="i in 4" :key="i" class="h-20 v2-panel animate-pulse"></div>
  </div>

  <div v-else class="v2-panel py-14 px-6 text-center space-y-2.5">
    <div class="w-11 h-11 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
      <Download :size="20" />
    </div>
    <h3 class="text-sm font-bold text-[var(--v2-ink)]">
      {{ hasActiveFilter ? $t('downloads.action.noMatches') : $t('downloads.empty.title') }}
    </h3>
    <p class="text-xs text-[var(--v2-ink-muted)]">
      {{ hasActiveFilter ? $t('downloads.action.filterHint') : $t('downloads.empty.desc') }}
    </p>
  </div>
</template>
