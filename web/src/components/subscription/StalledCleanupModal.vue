<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RefreshCw, Trash2 } from 'lucide-vue-next'

export interface StalledCleanupItem {
  id: number
  season: number
  number: number
  title: string
  status: string
  reason: 'superseded' | 'stalled' | string
}

defineProps<{
  open: boolean
  mode: 'all_stalled' | 'mark_failed'
  loading: boolean
  submitting: boolean
  items: StalledCleanupItem[]
  error: string
}>()

const emit = defineEmits<{
  (e: 'update:mode', value: 'all_stalled' | 'mark_failed'): void
  (e: 'preview'): void
  (e: 'close'): void
  (e: 'confirm'): void
}>()

const { t } = useI18n()

function onModeChange(value: 'all_stalled' | 'mark_failed') {
  emit('update:mode', value)
  emit('preview')
}
</script>

<template>
  <dialog
    v-if="open"
    open
    role="dialog"
    aria-modal="true"
    aria-labelledby="stalled-cleanup-title"
    class="fixed inset-0 z-50 m-0 h-dvh w-screen max-h-none max-w-none bg-transparent p-4 flex items-center justify-center"
    @cancel.prevent="!submitting && emit('close')"
    @click.self="!submitting && emit('close')"
  >
    <div class="fixed inset-0 bg-black/60 backdrop-blur-xs" @click="!submitting && emit('close')"></div>
    <div class="relative z-10 w-full max-w-lg max-h-[90dvh] overflow-y-auto overscroll-contain rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] p-5 text-[var(--v2-ink)] shadow-2xl space-y-4">
      <div class="space-y-1">
        <h3 id="stalled-cleanup-title" class="text-base font-bold text-[var(--v2-ink)]">{{ t('detail.stalledCleanup.title') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ t('detail.stalledCleanup.desc') }}</p>
      </div>

      <div class="rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-400">
        {{ t('detail.stalledCleanup.safetyNote') }}
      </div>

      <div class="space-y-2">
        <div class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ t('detail.stalledCleanup.modeLabel') }}</div>
        <label class="flex items-center gap-2.5 p-2.5 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] cursor-pointer text-xs">
          <input
            type="radio"
            value="all_stalled"
            :checked="mode === 'all_stalled'"
            class="h-3.5 w-3.5 accent-[var(--v2-accent)] cursor-pointer"
            @change="onModeChange('all_stalled')"
          />
          <span class="font-medium text-[var(--v2-ink)]">{{ t('detail.stalledCleanup.modeDelete') }}</span>
        </label>
        <label class="flex items-center gap-2.5 p-2.5 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] cursor-pointer text-xs">
          <input
            type="radio"
            value="mark_failed"
            :checked="mode === 'mark_failed'"
            class="h-3.5 w-3.5 accent-[var(--v2-accent)] cursor-pointer"
            @change="onModeChange('mark_failed')"
          />
          <span class="font-medium text-[var(--v2-ink)]">{{ t('detail.stalledCleanup.modeMarkFailed') }}</span>
        </label>
      </div>

      <div v-if="error" class="rounded-xl border border-red-500/35 bg-red-500/10 px-3 py-2 text-xs text-red-400">
        {{ error }}
      </div>

      <div v-if="loading" class="flex items-center gap-2 py-4 justify-center text-xs text-[var(--v2-ink-muted)]">
        <RefreshCw :size="14" class="animate-spin text-[var(--v2-accent)]" />
        <span>{{ t('detail.stalledCleanup.loading') }}</span>
      </div>
      <div v-else-if="items.length === 0" class="py-4 text-center text-xs text-[var(--v2-ink-muted)]">
        {{ t('detail.stalledCleanup.empty') }}
      </div>
      <div v-else class="max-h-52 overflow-y-auto overscroll-contain rounded-xl border border-[var(--v2-border)] divide-y divide-[var(--v2-border)]">
        <div v-for="item in items" :key="item.id" class="px-3 py-2 flex items-center justify-between gap-2 text-xs">
          <div class="min-w-0 truncate">
            <span class="font-mono text-[var(--v2-accent)] mr-1.5">S{{ item.season || 1 }}E{{ item.number }}</span>
            <span class="text-[var(--v2-ink)]">{{ item.title || `#${item.id}` }}</span>
          </div>
          <span class="shrink-0 px-2 py-0.5 rounded-full text-[10px] font-semibold" :class="item.reason === 'superseded' ? 'bg-sky-500/15 text-sky-400' : 'bg-amber-500/15 text-amber-400'">
            {{ item.reason === 'superseded' ? t('detail.stalledCleanup.reasonSuperseded') : t('detail.stalledCleanup.reasonStalled') }}
          </span>
        </div>
      </div>

      <div class="flex gap-2 justify-end pt-1">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" :disabled="submitting" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :class="mode === 'mark_failed' ? 'bg-amber-500 border-amber-500 text-zinc-950' : 'bg-red-500 border-red-500 text-white'"
          :disabled="submitting || loading || items.length === 0"
          @click="emit('confirm')"
        >
          <RefreshCw v-if="submitting" :size="13" class="animate-spin" />
          <Trash2 v-else :size="13" />
          <span>{{ mode === 'mark_failed' ? t('detail.stalledCleanup.confirmMarkFailed', { count: items.length }) : t('detail.stalledCleanup.confirmDelete', { count: items.length }) }}</span>
        </button>
      </div>
    </div>
  </dialog>
</template>
