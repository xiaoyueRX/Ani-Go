<script setup lang="ts">
import { AlertTriangle, Check, ImagePlus, RefreshCw, X } from 'lucide-vue-next'
import type { CoverHealResult } from '../../composables/useSubscriptionsActions'

defineProps<{
  healingCovers: boolean
  coverHealResult: CoverHealResult | null
  error: string
  undoBarVisible: boolean
  remainingSeconds: number
  undoCount: number
  undoDeleteFiles: boolean
}>()

const emit = defineEmits<{
  (e: 'dismiss-cover-heal'): void
  (e: 'dismiss-error'): void
  (e: 'retry-load'): void
  (e: 'undo-delete'): void
}>()
</script>

<template>
  <Transition name="fade">
    <div
      v-if="healingCovers || coverHealResult"
      data-testid="cover-heal-banner"
      class="v2-panel px-4 py-3 flex items-center justify-between gap-3 border"
      :class="healingCovers ? 'border-[var(--v2-accent)]/35 bg-[var(--v2-accent)]/10 text-[var(--v2-ink)]' : (coverHealResult && coverHealResult.healed > 0 ? 'border-emerald-500/35 bg-emerald-500/10 text-emerald-400' : (coverHealResult && coverHealResult.healed === 0 && coverHealResult.failed > 0 ? 'border-amber-500/35 bg-amber-500/10 text-amber-400' : 'border-[var(--v2-border-strong)] bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'))"
    >
      <div class="flex items-center gap-2.5 text-xs font-medium min-w-0">
        <RefreshCw v-if="healingCovers" :size="15" class="animate-spin text-[var(--v2-accent)] shrink-0" />
        <Check v-else-if="coverHealResult && coverHealResult.healed > 0" :size="15" class="shrink-0" />
        <AlertTriangle v-else-if="coverHealResult && coverHealResult.healed === 0 && coverHealResult.failed > 0" :size="15" class="shrink-0" />
        <ImagePlus v-else :size="15" class="shrink-0" />
        <span v-if="healingCovers">{{ $t('subs.healCovers.running') }}</span>
        <span v-else-if="coverHealResult && coverHealResult.healed > 0 && coverHealResult.failed > 0">
          {{ $t('subs.healCovers.partial', { ...coverHealResult }) }}
        </span>
        <span v-else-if="coverHealResult && coverHealResult.healed > 0">
          {{ $t('subs.healCovers.done', { ...coverHealResult }) }}
        </span>
        <span v-else-if="coverHealResult && coverHealResult.healed === 0 && coverHealResult.failed > 0">
          {{ $t('subs.healCovers.allFailed', { ...coverHealResult }) }}
        </span>
        <span v-else-if="coverHealResult">
          {{ $t('subs.healCovers.noChanges', { ...coverHealResult }) }}
        </span>
        <span v-if="!healingCovers && coverHealResult && coverHealResult.timed_out" class="text-amber-400">
          {{ $t('subs.healCovers.timedOutWarning') }}
        </span>
      </div>
      <button v-if="!healingCovers" type="button" class="p-1 rounded hover:bg-black/10 shrink-0" :aria-label="$t('common.close')" @click="emit('dismiss-cover-heal')">
        <X :size="14" />
      </button>
    </div>
  </Transition>

  <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex flex-wrap items-center justify-between gap-3">
    <div class="flex items-center gap-2.5 text-xs font-medium min-w-0 flex-1">
      <AlertTriangle :size="18" class="shrink-0" />
      <span class="break-words">{{ error }}</span>
    </div>
    <div class="flex items-center gap-2 shrink-0">
      <button type="button" class="v2-btn v2-btn-sm min-h-[32px]" data-testid="subs-retry-load-btn" @click="emit('retry-load')">
        <RefreshCw :size="13" />
        <span>{{ $t('subs.retry') }}</span>
      </button>
      <button type="button" class="p-1 rounded hover:bg-red-500/20" :aria-label="$t('common.close')" @click="emit('dismiss-error')">
        <X :size="14" />
      </button>
    </div>
  </div>

  <Transition name="fade">
    <div v-if="undoBarVisible" class="fixed bottom-16 lg:bottom-5 left-0 right-0 z-50 px-4 pointer-events-none">
      <div class="max-w-lg mx-auto v2-panel border border-[var(--v2-border-strong)] shadow-2xl px-4 sm:px-5 py-3.5 flex flex-col sm:flex-row sm:items-center gap-2.5 sm:gap-4 pointer-events-auto">
        <span class="text-xs sm:text-sm font-semibold flex-1 text-[var(--v2-ink)]">
          {{ $t('subs.undo.msg', { seconds: remainingSeconds, count: undoCount, files: undoDeleteFiles ? $t('subs.undo.withFiles') : '' }) }}
        </span>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm self-end sm:self-auto shrink-0" @click="emit('undo-delete')">
          {{ $t('subs.undo.btn') }}
        </button>
      </div>
    </div>
  </Transition>
</template>
