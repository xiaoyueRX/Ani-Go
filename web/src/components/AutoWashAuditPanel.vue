<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Ban, RefreshCw, ShieldCheck, Trash2 } from 'lucide-vue-next'
import type { WashAuditItem } from '../composables/useAutoWash'

const { t } = useI18n()

defineProps<{
  audits: WashAuditItem[]
  pendingCleanupCount: number
  auditStats: Record<string, number>
  auditStatusFilter: string
  auditsLoading: boolean
  hasLoadedAudits: boolean
  auditsError: string
  actionBusyId: number | null
  confirmingCleanupId: number | null
  statusBadgeClass: (status: string) => string
  formatDateTime: (raw?: string | null) => string
}>()

defineEmits<{
  refresh: [status: string]
  requestCleanup: [id: number]
  cancelConfirm: []
  cancelCleanup: [id: number]
}>()
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div class="min-w-0">
        <div class="flex items-center gap-2 flex-wrap">
          <ShieldCheck :size="16" class="text-emerald-400 shrink-0" />
          <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.auditTitle') }}</h3>
          <span v-if="pendingCleanupCount > 0" class="v2-pill text-[10px] font-semibold text-amber-400">
            {{ t('settings.washTab.pendingBadge', { count: pendingCleanupCount }) }}
          </span>
        </div>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.auditDesc') }}</p>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <button type="button" class="v2-btn v2-btn-sm shrink-0" :disabled="auditsLoading" @click="$emit('refresh', auditStatusFilter)">
          <RefreshCw :size="13" :class="auditsLoading ? 'animate-spin' : ''" />
          <span>{{ t('settings.washTab.refreshAudits') }}</span>
        </button>
      </div>
    </div>

    <div class="flex flex-wrap gap-1.5">
      <button
        v-for="st in ['', 'pending_cleanup', 'cleaned', 'upgraded', 'dry_run', 'failed']"
        :key="st || 'all'"
        type="button"
        class="v2-btn v2-btn-sm text-xs"
        :class="auditStatusFilter === st ? 'v2-btn-primary' : 'v2-btn-ghost'"
        @click="$emit('refresh', st)"
      >
        <span>{{ st ? t(`settings.washTab.statuses.${st}`) : t('settings.washTab.statuses.all') }}</span>
        <span v-if="st" class="font-mono text-[10px] opacity-80">({{ auditStats[st] || 0 }})</span>
      </button>
    </div>

    <slot v-if="auditsError" name="error" />

    <div
      v-if="auditsLoading && !hasLoadedAudits"
      data-testid="auto-wash-audits-skeleton"
      class="space-y-2.5"
    >
      <div v-for="i in 2" :key="i" class="v2-panel-muted p-3.5 space-y-2 animate-pulse">
        <div class="h-4 w-44 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="grid grid-cols-1 lg:grid-cols-2 gap-2">
          <div class="h-8 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-8 rounded bg-[var(--v2-surface-2)]"></div>
        </div>
      </div>
    </div>

    <slot v-else-if="audits.length === 0 && !auditsLoading" name="empty" />

    <div v-else class="space-y-2.5">
      <div
        v-for="item in audits"
        :key="item.id"
        class="v2-panel-muted p-3.5 space-y-2"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 flex-wrap min-w-0">
            <span class="text-xs font-bold text-[var(--v2-ink)]">
              {{ item.subscription_title || `#${item.subscription_id}` }}
            </span>
            <span class="v2-pill font-mono text-[10px]">S{{ String(item.season).padStart(2, '0') }}E{{ item.episode_number }}</span>
            <span class="px-2 py-0.5 rounded-full text-[10px] font-bold border" :class="statusBadgeClass(item.status)">
              {{ t(`settings.washTab.statuses.${item.status}`) }}
            </span>
            <span class="font-mono text-xs font-bold text-emerald-400">
              {{ item.old_score }} → {{ item.new_score }} (+{{ item.score_delta }})
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <template v-if="item.status === 'pending_cleanup'">
              <button
                type="button"
                class="v2-btn v2-btn-sm border"
                :class="confirmingCleanupId === item.id
                  ? 'bg-red-600/20 text-red-300 border-red-500/40 hover:bg-red-600/30'
                  : 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30 hover:bg-emerald-500/25'"
                :disabled="actionBusyId === item.id"
                @click="$emit('requestCleanup', item.id)"
              >
                <Trash2 :size="12" />
                <span>{{ confirmingCleanupId === item.id ? t('settings.washTab.cleanupNowConfirm') : t('settings.washTab.cleanupNow') }}</span>
              </button>
              <button
                v-if="confirmingCleanupId === item.id"
                type="button"
                class="v2-btn v2-btn-ghost v2-btn-sm"
                :disabled="actionBusyId === item.id"
                @click="$emit('cancelConfirm')"
              >
                <span>{{ t('common.cancel') }}</span>
              </button>
              <button
                type="button"
                class="v2-btn v2-btn-ghost v2-btn-sm"
                :disabled="actionBusyId === item.id"
                @click="$emit('cancelCleanup', item.id)"
              >
                <Ban :size="12" />
                <span>{{ t('settings.washTab.cancelCleanup') }}</span>
              </button>
            </template>
            <span class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">{{ formatDateTime(item.created_at) }}</span>
          </div>
        </div>

        <div class="grid grid-cols-1 lg:grid-cols-2 gap-2 text-[11px] font-mono">
          <div class="p-2 rounded bg-[var(--v2-surface)] border border-[var(--v2-border)] truncate" :title="item.old_title">
            <span class="text-[var(--v2-ink-subtle)] mr-1.5">OLD:</span>
            <span class="text-[var(--v2-ink-muted)]">{{ item.old_title }}</span>
          </div>
          <div class="p-2 rounded bg-[var(--v2-surface)] border border-[var(--v2-border)] truncate" :title="item.new_title">
            <span class="text-emerald-400 mr-1.5">NEW:</span>
            <span class="text-[var(--v2-ink)]">{{ item.new_title }}</span>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[var(--v2-ink-muted)]">
          <span v-if="item.cleanup_after && item.status === 'pending_cleanup'">
            {{ t('settings.washTab.scheduledAt', { time: formatDateTime(item.cleanup_after) }) }}
          </span>
          <span v-if="item.reason">{{ item.reason }}</span>
          <span v-if="item.error_msg" class="text-red-400">{{ item.error_msg }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
