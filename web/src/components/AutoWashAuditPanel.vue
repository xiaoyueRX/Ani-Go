<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RefreshCw, ShieldCheck } from 'lucide-vue-next'
import type { WashAuditItem } from '../composables/useAutoWash'
import AutoWashAuditItemCard from './AutoWashAuditItemCard.vue'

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

const statusFilters = ['', 'pending_cleanup', 'cleaned', 'upgraded', 'dry_run', 'failed']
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
        v-for="st in statusFilters"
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
      <AutoWashAuditItemCard
        v-for="item in audits"
        :key="item.id"
        :item="item"
        :action-busy-id="actionBusyId"
        :confirming-cleanup-id="confirmingCleanupId"
        :status-badge-class="statusBadgeClass"
        :format-date-time="formatDateTime"
        @request-cleanup="$emit('requestCleanup', $event)"
        @cancel-confirm="$emit('cancelConfirm')"
        @cancel-cleanup="$emit('cancelCleanup', $event)"
      />
    </div>
  </div>
</template>
