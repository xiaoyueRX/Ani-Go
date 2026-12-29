<script setup lang="ts">
import { AlertTriangle, Info, X } from 'lucide-vue-next'

defineProps<{
  loading: boolean
  fallbackSourceNotice: string
  seasonNotice: string
  seasonNoticeDetail: string
  error: string
}>()

defineEmits<{
  (e: 'dismiss-fallback'): void
  (e: 'dismiss-season'): void
  (e: 'dismiss-error'): void
  (e: 'use-bangumi'): void
}>()
</script>

<template>
  <div v-if="!loading && (fallbackSourceNotice || seasonNotice || error)" class="space-y-4">
    <div v-if="fallbackSourceNotice" class="v2-panel border-[var(--v2-accent)]/30 bg-[var(--v2-accent)]/8 px-4 py-3 flex items-center justify-between gap-3">
      <div class="flex items-center gap-2.5 text-xs font-medium text-[var(--v2-ink)] min-w-0">
        <Info :size="16" class="text-[var(--v2-accent)] shrink-0" /><span class="break-words">{{ fallbackSourceNotice }}</span>
      </div>
      <button type="button" class="p-1 rounded hover:bg-black/10 shrink-0" :aria-label="$t('common.close')" @click="$emit('dismiss-fallback')"><X :size="14" /></button>
    </div>

    <div v-if="seasonNotice" class="v2-panel border-sky-500/30 bg-sky-500/10 text-sky-300 px-4 py-3 flex items-start justify-between gap-3">
      <div class="flex items-start gap-2.5 text-xs min-w-0">
        <Info :size="16" class="shrink-0 mt-0.5" />
        <div class="min-w-0"><p class="font-semibold">{{ seasonNotice }}</p><p class="opacity-85 mt-0.5 break-words">{{ seasonNoticeDetail }}</p></div>
      </div>
      <button type="button" class="p-1 rounded hover:bg-sky-500/20 shrink-0" :aria-label="$t('common.close')" @click="$emit('dismiss-season')"><X :size="14" /></button>
    </div>

    <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="flex items-start sm:items-center gap-2.5 text-xs font-medium min-w-0">
        <AlertTriangle :size="18" class="shrink-0 mt-0.5 sm:mt-0" />
        <div class="min-w-0"><h3 class="font-semibold">{{ $t('schedule.error.sync') }}</h3><p class="opacity-85 mt-0.5 break-words">{{ error }}</p></div>
      </div>
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button type="button" class="v2-btn v2-btn-sm" @click="$emit('use-bangumi')">{{ $t('schedule.useBangumiSource') }}</button>
        <button type="button" class="p-1 rounded hover:bg-red-500/20" :aria-label="$t('common.close')" @click="$emit('dismiss-error')"><X :size="14" /></button>
      </div>
    </div>
  </div>
</template>
