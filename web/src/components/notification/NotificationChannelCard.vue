<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { CheckCircle2, Pencil, Send, Trash2, XCircle } from 'lucide-vue-next'
import type {
  NotificationChannelItem,
  NotificationTestResult,
} from '../../composables/useNotificationCenter'

defineProps<{
  channel: NotificationChannelItem
  toggling: boolean
  testingId: number | null
  feedback?: NotificationTestResult
  channelTypeLabel: (type: string) => string
  eventLabel: (ev: string) => string
}>()

defineEmits<{
  (e: 'toggle', channel: NotificationChannelItem): void
  (e: 'test', channel: NotificationChannelItem): void
  (e: 'edit', channel: NotificationChannelItem): void
  (e: 'remove', channel: NotificationChannelItem): void
}>()

const { t } = useI18n()
</script>

<template>
  <div
    class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3 transition-colors"
  >
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="flex items-center gap-3 min-w-0">
        <button
          type="button"
          role="switch"
          :aria-checked="channel.enabled"
          :aria-label="$t('common.toggleChannel')"
          :disabled="toggling"
          class="relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors"
          :class="channel.enabled ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-border-strong)]'"
          @click="$emit('toggle', channel)"
        >
          <span
            class="inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform"
            :class="channel.enabled ? 'translate-x-4.5' : 'translate-x-0.5'"
          />
        </button>
        <div class="min-w-0">
          <div class="flex items-center gap-2 flex-wrap">
            <span class="text-sm font-bold text-[var(--v2-ink)] truncate">{{ channel.name }}</span>
            <span class="v2-pill font-mono text-[10px]">{{ channelTypeLabel(channel.type) }}</span>
            <span
              class="text-[10px] font-semibold px-2 py-0.5 rounded-full"
              :class="channel.enabled ? 'bg-emerald-500/15 text-emerald-400' : 'bg-zinc-500/15 text-zinc-400'"
            >
              {{ channel.enabled ? t('notifyCenter.enabled') : t('notifyCenter.disabled') }}
            </span>
          </div>
          <div v-if="channel.endpoint_hint" class="text-[11px] font-mono text-[var(--v2-ink-subtle)] mt-0.5 truncate">
            {{ channel.endpoint_hint }}
          </div>
        </div>
      </div>

      <div class="flex items-center gap-1.5 shrink-0 flex-wrap">
        <button
          type="button"
          class="v2-btn v2-btn-sm"
          :disabled="testingId !== null"
          @click="$emit('test', channel)"
        >
          <Send :size="12" />
          <span>{{ testingId === channel.id ? t('notifyCenter.testing') : t('notifyCenter.testPush') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="$emit('edit', channel)">
          <Pencil :size="12" />
          <span>{{ t('notifyCenter.edit') }}</span>
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-ghost v2-btn-sm text-red-400 hover:bg-red-500/10"
          @click="$emit('remove', channel)"
        >
          <Trash2 :size="12" />
          <span>{{ t('notifyCenter.delete') }}</span>
        </button>
      </div>
    </div>

    <div class="flex items-center gap-1.5 flex-wrap">
      <span
        v-for="ev in channel.events"
        :key="ev"
        class="text-[11px] px-2 py-0.5 rounded-md border"
        :class="ev.startsWith('fault.')
          ? 'border-amber-500/30 bg-amber-500/10 text-amber-300'
          : 'border-[var(--v2-border)] bg-[var(--v2-surface)] text-[var(--v2-ink-muted)]'"
      >
        {{ eventLabel(ev) }}
      </span>
    </div>

    <div
      v-if="feedback"
      class="rounded-lg px-3 py-2 text-xs flex items-start gap-2 border"
      :class="feedback.success
        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
        : 'border-red-500/30 bg-red-500/10 text-red-400'"
    >
      <CheckCircle2 v-if="feedback.success" :size="14" class="shrink-0 mt-0.5" />
      <XCircle v-else :size="14" class="shrink-0 mt-0.5" />
      <span class="min-w-0 break-words line-clamp-2">
        {{ feedback.success
          ? `${t('notifyCenter.testOk')} (${feedback.latency_ms}ms)`
          : `${t('notifyCenter.testFail')}: ${feedback.error}` }}
      </span>
    </div>
  </div>
</template>
