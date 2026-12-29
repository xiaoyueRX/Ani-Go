<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { CheckCheck, Settings } from 'lucide-vue-next'

defineProps<{
  unreadOnly: boolean
  markingAll: boolean
  unreadCount: number
}>()

const emit = defineEmits<{
  (e: 'filter', unreadOnly: boolean): void
  (e: 'mark-all-read'): void
  (e: 'manage-channels'): void
}>()

const { t } = useI18n()
</script>

<template>
  <div class="px-4 sm:px-5 py-2.5 border-b border-[var(--v2-border)] flex flex-wrap items-center justify-between gap-2 shrink-0 bg-[var(--v2-surface-2)]/40">
    <div class="flex items-center gap-1 min-w-0">
      <button
        type="button"
        class="px-2 py-1 text-[11px] min-w-0 whitespace-nowrap rounded-lg font-semibold transition-colors cursor-pointer"
        :class="!unreadOnly ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
        @click="emit('filter', false)"
      >
        {{ t('notifyCenter.drawer.all') }}
      </button>
      <button
        type="button"
        class="px-2 py-1 text-[11px] min-w-0 whitespace-nowrap rounded-lg font-semibold transition-colors cursor-pointer"
        :class="unreadOnly ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
        @click="emit('filter', true)"
      >
        {{ t('notifyCenter.drawer.unreadOnly') }}
      </button>
    </div>

    <div class="flex items-center gap-1.5 min-w-0">
      <button
        type="button"
        class="v2-btn v2-btn-ghost px-2 py-1 text-[11px] min-w-0 whitespace-nowrap"
        :disabled="markingAll || unreadCount === 0"
        @click="emit('mark-all-read')"
      >
        <CheckCheck :size="13" />
        <span>{{ t('notifyCenter.drawer.markAllRead') }}</span>
      </button>
      <button
        type="button"
        class="v2-btn v2-btn-ghost px-2 py-1 text-[11px] min-w-0 whitespace-nowrap"
        @click="emit('manage-channels')"
      >
        <Settings :size="13" />
        <span>{{ t('notifyCenter.drawer.manageChannels') }}</span>
      </button>
    </div>
  </div>
</template>
