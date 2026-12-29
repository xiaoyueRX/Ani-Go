<script setup lang="ts">
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Bell, CheckCheck, RefreshCw, Settings, X } from 'lucide-vue-next'
import AlertListItem from './notification/AlertListItem.vue'
import { useAlertCenter, type NotificationAlertItem } from '../composables/useAlertCenter'

export type { NotificationAlertItem }

const props = defineProps<{ open: boolean }>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'unread-change', count: number): void
}>()

const router = useRouter()
const { t } = useI18n()

const {
  loading,
  alerts,
  unreadCount,
  unreadOnly,
  markingAll,
  fetchAlerts,
  markRead,
  markAllRead,
  toggleUnreadFilter,
} = useAlertCenter({
  isOpen: () => props.open,
  onClose: () => emit('close'),
  onUnreadChange: count => emit('unread-change', count),
  t,
})

function goNotificationSettings() {
  emit('close')
  router.push('/settings?tab=notifications')
}
</script>

<template>
  <Teleport to="body">
    <Transition name="fade">
      <div v-if="open" class="fixed inset-0 z-[126] flex justify-end">
        <div class="fixed inset-0 bg-black/60 backdrop-blur-xs" @click="emit('close')"></div>

        <aside
          role="dialog"
          aria-modal="true"
          :aria-label="t('notifyCenter.drawer.title')"
          class="relative z-10 w-full max-w-md h-full bg-[var(--v2-surface)] border-l border-[var(--v2-border-strong)] shadow-2xl flex flex-col"
        >
          <div class="px-5 py-4 border-b border-[var(--v2-border)] flex items-center justify-between gap-3 shrink-0">
            <div class="flex items-center gap-2.5 min-w-0">
              <div class="w-9 h-9 rounded-xl bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Bell :size="18" />
              </div>
              <div class="min-w-0">
                <h2 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2">
                  <span class="truncate">{{ t('notifyCenter.drawer.title') }}</span>
                  <span v-if="unreadCount > 0" class="px-1.5 py-0.5 rounded-full bg-red-500 text-white text-[10px] font-bold leading-none">
                    {{ unreadCount > 99 ? '99+' : unreadCount }}
                  </span>
                </h2>
                <p class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ t('notifyCenter.drawer.subtitle') }}</p>
              </div>
            </div>

            <div class="flex items-center gap-1 shrink-0">
              <button
                type="button"
                class="w-8 h-8 rounded-lg border border-[var(--v2-border)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] cursor-pointer"
                :title="t('notifyCenter.drawer.refresh')"
                :aria-label="t('notifyCenter.drawer.refresh')"
                @click="fetchAlerts"
              >
                <RefreshCw :size="14" :class="{ 'animate-spin': loading }" />
              </button>
              <button
                type="button"
                class="w-8 h-8 rounded-lg border border-[var(--v2-border)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] cursor-pointer"
                :aria-label="t('common.close')"
                @click="emit('close')"
              >
                <X :size="15" />
              </button>
            </div>
          </div>

          <div class="px-4 sm:px-5 py-2.5 border-b border-[var(--v2-border)] flex flex-wrap items-center justify-between gap-2 shrink-0 bg-[var(--v2-surface-2)]/40">
            <div class="flex items-center gap-1 min-w-0">
              <button
                type="button"
                class="px-2 py-1 text-[11px] min-w-0 whitespace-nowrap rounded-lg font-semibold transition-colors cursor-pointer"
                :class="!unreadOnly ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
                @click="toggleUnreadFilter(false)"
              >
                {{ t('notifyCenter.drawer.all') }}
              </button>
              <button
                type="button"
                class="px-2 py-1 text-[11px] min-w-0 whitespace-nowrap rounded-lg font-semibold transition-colors cursor-pointer"
                :class="unreadOnly ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
                @click="toggleUnreadFilter(true)"
              >
                {{ t('notifyCenter.drawer.unreadOnly') }}
              </button>
            </div>

            <div class="flex items-center gap-1.5 min-w-0">
              <button
                type="button"
                class="v2-btn v2-btn-ghost px-2 py-1 text-[11px] min-w-0 whitespace-nowrap"
                :disabled="markingAll || unreadCount === 0"
                @click="markAllRead"
              >
                <CheckCheck :size="13" />
                <span>{{ t('notifyCenter.drawer.markAllRead') }}</span>
              </button>
              <button
                type="button"
                class="v2-btn v2-btn-ghost px-2 py-1 text-[11px] min-w-0 whitespace-nowrap"
                @click="goNotificationSettings"
              >
                <Settings :size="13" />
                <span>{{ t('notifyCenter.drawer.manageChannels') }}</span>
              </button>
            </div>
          </div>

          <div class="flex-1 overflow-y-auto p-4 space-y-2.5">
            <div v-if="loading && alerts.length === 0" class="space-y-2.5" aria-busy="true">
              <div
                v-for="idx in 3"
                :key="idx"
                class="v2-panel-muted animate-pulse rounded-xl border border-[var(--v2-border)] p-3.5 space-y-2.5"
              >
                <div class="flex items-center justify-between gap-2">
                  <div class="flex items-center gap-2 flex-1 min-w-0">
                    <div class="w-4 h-4 rounded-full bg-[var(--v2-surface-3)] shrink-0"></div>
                    <div class="h-3.5 w-2/3 rounded bg-[var(--v2-surface-3)]"></div>
                  </div>
                  <div class="h-3 w-12 rounded bg-[var(--v2-surface-3)] shrink-0"></div>
                </div>
                <div class="h-3 w-full rounded bg-[var(--v2-surface-3)]/80"></div>
                <div class="flex items-center justify-between gap-2 pt-0.5">
                  <div class="h-4 w-24 rounded bg-[var(--v2-surface-3)]/70"></div>
                  <div class="h-3 w-20 rounded bg-[var(--v2-surface-3)]/70"></div>
                </div>
              </div>
            </div>

            <div v-else-if="alerts.length === 0" class="py-16 text-center space-y-2">
              <Bell :size="28" class="mx-auto text-[var(--v2-ink-subtle)] opacity-60" />
              <p class="text-xs text-[var(--v2-ink-muted)]">
                {{ unreadOnly ? t('notifyCenter.drawer.emptyUnread') : t('notifyCenter.drawer.empty') }}
              </p>
            </div>

            <AlertListItem
              v-for="alert in alerts"
              :key="alert.id"
              :alert="alert"
              @mark-read="markRead"
            />
          </div>
        </aside>
      </div>
    </Transition>
  </Teleport>
</template>
