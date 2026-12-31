<script setup lang="ts">
import { AlertOctagon, AlertTriangle, Check, Info } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import type { NotificationAlertItem } from '../AlertCenterDrawer.vue'

defineProps<{
  alert: NotificationAlertItem
}>()

const emit = defineEmits<{
  (e: 'mark-read', alert: NotificationAlertItem): void
}>()

const { t, te } = useI18n()

function eventLabel(evType: string): string {
  const key = `notifyCenter.events.${evType}`
  return te && te(key) ? t(key) : evType
}

function severityLabel(sev: string): string {
  const normalized = sev === 'error' || sev === 'warning' ? sev : 'info'
  const key = `notifyCenter.drawer.severity.${normalized}`
  return te && te(key) ? t(key) : normalized
}

function formatTime(iso: string): string {
  if (!iso) return ''
  try {
    return new Date(iso).toLocaleString()
  } catch {
    return iso
  }
}
</script>

<template>
  <div
    class="rounded-xl border p-3.5 space-y-1.5 transition-colors"
    :class="alert.is_read
      ? 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/30 opacity-80'
      : 'border-[var(--v2-accent)]/40 bg-[var(--v2-surface-2)]/80'"
  >
    <div class="flex items-start justify-between gap-2">
      <div class="flex items-center gap-2 min-w-0">
        <AlertOctagon v-if="alert.severity === 'error'" :size="15" class="text-red-400 shrink-0" />
        <AlertTriangle v-else-if="alert.severity === 'warning'" :size="15" class="text-amber-400 shrink-0" />
        <Info v-else :size="15" class="text-sky-400 shrink-0" />
        <span class="text-xs font-bold text-[var(--v2-ink)] truncate">{{ alert.title }}</span>
        <span v-if="!alert.is_read" class="w-2 h-2 rounded-full bg-red-500 shrink-0"></span>
      </div>

      <button
        v-if="!alert.is_read"
        type="button"
        class="shrink-0 text-[11px] font-medium text-[var(--v2-accent)] hover:underline flex items-center gap-0.5 cursor-pointer"
        @click="emit('mark-read', alert)"
      >
        <Check :size="12" />
        <span>{{ t('notifyCenter.drawer.markRead') }}</span>
      </button>
    </div>

    <p v-if="alert.message" class="text-xs text-[var(--v2-ink-muted)] leading-relaxed break-words">
      {{ alert.message }}
    </p>

    <div class="flex items-center justify-between gap-2 pt-1 text-[10px] text-[var(--v2-ink-subtle)]">
      <div class="flex items-center gap-1.5 flex-wrap">
        <span
          class="px-1.5 py-0.5 rounded font-semibold"
          :class="{
            'bg-red-500/15 text-red-400': alert.severity === 'error',
            'bg-amber-500/15 text-amber-400': alert.severity === 'warning',
            'bg-sky-500/15 text-sky-400': alert.severity !== 'error' && alert.severity !== 'warning',
          }"
        >
          {{ severityLabel(alert.severity) }}
        </span>
        <span class="v2-pill text-[10px]">{{ eventLabel(alert.event_type) }}</span>
      </div>
      <span class="font-mono tabular-nums shrink-0">{{ formatTime(alert.created_at) }}</span>
    </div>
  </div>
</template>
