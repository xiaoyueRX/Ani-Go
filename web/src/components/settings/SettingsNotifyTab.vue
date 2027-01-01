<script setup lang="ts">
import { Bell, RefreshCw, Trash2, Sparkles, AlertCircle, Activity, Filter, Clock } from 'lucide-vue-next'
defineProps<{ ctx: any }>()
</script>

<template>
        <!-- 通知投递监控面板与未启用提示 -->
        <div v-if="ctx.activeTab === 'notify'" class="v2-panel p-5 sm:p-6 space-y-5">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="flex items-center gap-3">
              <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Activity :size="19" />
              </div>
              <div>
                <h3 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2 flex-wrap">
                  <span>{{ $t('settings.p4.notifyMonitorTitle') }}</span>
                  <span class="v2-pill tabular-nums text-[10px]">{{ $t('settings.p10.notifyRecordsCount', { count: ctx.notifyLogsTotal }) }}</span>
                </h3>
                <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.p10.notifyMonitorDesc') }}</p>
              </div>
            </div>
            <div class="flex items-center gap-2">
              <button type="button" class="v2-btn v2-btn-sm" @click="ctx.fetchNotifyLogs(); ctx.fetchNotifyStats()" :disabled="ctx.notifyLogsLoading">
                <RefreshCw :size="13" :class="{ 'animate-spin': ctx.notifyLogsLoading }" />
                <span>{{ $t('settings.p4.refreshLogs') }}</span>
              </button>
              <button type="button" class="v2-btn v2-btn-sm text-red-400" @click="ctx.clearNotifyLogs" :disabled="ctx.clearingLogs || ctx.notifyLogsTotal === 0">
                <Trash2 :size="13" />
                <span>{{ $t('settings.p4.clearLogs') }}</span>
              </button>
            </div>
          </div>

          <div v-if="ctx.notifyStatsError" role="alert" data-testid="notify-stats-error" class="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-400 flex items-center justify-between gap-2">
            <span class="flex items-center gap-1.5 min-w-0">
              <AlertCircle :size="14" class="shrink-0" />
              <span class="truncate">{{ ctx.notifyStatsError }}</span>
            </span>
            <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.fetchNotifyStats()">{{ $t('common.retry') }}</button>
          </div>

          <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
            <div class="v2-panel-muted p-3.5">
              <span class="text-[11px] font-semibold text-[var(--v2-ink-subtle)]">{{ $t('settings.p4.totalSent') }}</span>
              <div class="text-xl font-bold font-mono mt-1 tabular-nums">{{ ctx.notifyStats.total }}</div>
            </div>
            <div class="v2-panel-muted p-3.5 border-emerald-500/25">
              <span class="text-[11px] font-semibold text-emerald-400">{{ $t('settings.p4.successRate') }}</span>
              <div class="text-xl font-bold font-mono text-emerald-400 mt-1 tabular-nums">
                {{ ctx.notifyStats.total > 0 ? ((ctx.notifyStats.success / ctx.notifyStats.total) * 100).toFixed(1) : '100' }}%
              </div>
            </div>
            <div class="v2-panel-muted p-3.5 border-red-500/25">
              <span class="text-[11px] font-semibold text-red-400">{{ $t('settings.p4.failCount') }}</span>
              <div class="text-xl font-bold font-mono text-red-400 mt-1 tabular-nums">{{ ctx.notifyStats.failed }}</div>
            </div>
            <div class="v2-panel-muted p-3.5 border-amber-500/25">
              <span class="text-[11px] font-semibold text-amber-400">{{ $t('settings.p4.dlqCount') }}</span>
              <div class="text-xl font-bold font-mono text-amber-400 mt-1 tabular-nums">{{ ctx.notifyStats.dlq }}</div>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-2 flex-wrap">
              <span class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1">
                <Filter :size="13" /> {{ $t('settings.p10.filterLabel') }}
              </span>
              <select v-model="ctx.notifyFilterStatus" @change="ctx.notifyLogsPage = 1; ctx.fetchNotifyLogs()" class="v2-input h-8 w-36 text-xs cursor-pointer">
                <option value="all">{{ $t('settings.p4.allStatus') }}</option>
                <option value="success">{{ $t('settings.p10.statusOnlySuccess') }}</option>
                <option value="failed">{{ $t('settings.p10.statusOnlyFailed') }}</option>
                <option value="dlq">{{ $t('settings.p10.statusOnlyDlq') }}</option>
              </select>
              <select v-model="ctx.notifyFilterChannel" @change="ctx.notifyLogsPage = 1; ctx.fetchNotifyLogs()" class="v2-input h-8 w-36 text-xs cursor-pointer">
                <option value="all">{{ $t('settings.p4.allChannels') }}</option>
                <option value="Telegram">Telegram</option>
                <option value="WeChat">{{ $t('settings.p10.channelWeChat') }}</option>
                <option value="DingTalk">{{ $t('settings.p10.channelDingTalk') }}</option>
                <option value="Feishu">{{ $t('settings.p10.channelFeishu') }}</option>
                <option value="Bark">Bark</option>
                <option value="ServerChan">{{ $t('settings.p10.channelServerChan') }}</option>
                <option value="Discord">Discord</option>
                <option value="Slack">Slack</option>
                <option value="Gotify">Gotify</option>
                <option value="Ntfy">Ntfy</option>
                <option value="Email">{{ $t('settings.p10.channelEmail') }}</option>
                <option value="Pushover">Pushover</option>
                <option value="Matrix">Matrix</option>
                <option value="OneBot">{{ $t('settings.p10.channelOneBot') }}</option>
                <option value="LINE">LINE</option>
                <option value="WhatsApp">WhatsApp</option>
                <option value="Signal">Signal</option>
                <option value="qqbot">{{ $t('settings.p10.channelQQBot') }}</option>
                <option value="webhook">{{ $t('settings.p10.channelWebhook') }}</option>
                <option value="WeCom">{{ $t('settings.p10.channelWeCom') }}</option>
              </select>
            </div>
            <div class="flex items-center gap-2 text-xs">
              <button type="button" class="v2-btn v2-btn-sm" @click="if (ctx.notifyLogsPage > 1) { ctx.notifyLogsPage--; ctx.fetchNotifyLogs() }" :disabled="ctx.notifyLogsPage <= 1 || ctx.notifyLogsLoading">{{ $t('settings.p10.prevPage') }}</button>
              <span class="font-mono text-[var(--v2-ink-muted)]">{{ ctx.notifyLogsPage }} / {{ Math.ceil(ctx.notifyLogsTotal / ctx.notifyLogsPageSize) || 1 }}</span>
              <button type="button" class="v2-btn v2-btn-sm" @click="if (ctx.notifyLogsPage * ctx.notifyLogsPageSize < ctx.notifyLogsTotal) { ctx.notifyLogsPage++; ctx.fetchNotifyLogs() }" :disabled="ctx.notifyLogsPage * ctx.notifyLogsPageSize >= ctx.notifyLogsTotal || ctx.notifyLogsLoading">{{ $t('settings.p10.nextPage') }}</button>
            </div>
          </div>

          <div v-if="ctx.notifyLogsLoading" class="py-10 flex justify-center">
            <RefreshCw :size="16" class="animate-spin text-[var(--v2-accent)]" />
          </div>
          <div v-else-if="ctx.notifyLogsError && ctx.notifyLogs.length === 0" role="alert" data-testid="notify-logs-error" class="text-center py-8 border border-dashed border-red-500/35 bg-red-500/10 rounded-xl text-xs text-red-400 space-y-2">
            <p class="font-semibold">{{ ctx.notifyLogsError }}</p>
            <button type="button" class="v2-btn v2-btn-sm" @click="ctx.fetchNotifyLogs()">{{ $t('common.retry') }}</button>
          </div>
          <div v-else-if="ctx.notifyLogs.length === 0" class="text-center py-8 border border-dashed border-[var(--v2-border-strong)] rounded-xl text-xs text-[var(--v2-ink-muted)] space-y-1">
            <p class="font-semibold">{{ $t('settings.p10.notifyEmptyTitle') }}</p>
            <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.p10.notifyEmptyDesc') }}</p>
          </div>
          <div v-else class="space-y-2.5">
            <div v-if="ctx.notifyLogsError" role="alert" data-testid="notify-logs-error" class="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-400 flex items-center justify-between gap-2">
              <span class="truncate">{{ ctx.notifyLogsError }}</span>
              <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.fetchNotifyLogs()">{{ $t('common.retry') }}</button>
            </div>
            <div v-for="log in ctx.notifyLogs" :key="log.ID" class="v2-panel-muted p-3.5 space-y-2 text-xs">
              <div class="flex items-center justify-between gap-2 flex-wrap">
                <div class="flex items-center gap-2 flex-wrap">
                  <span
                    class="v2-pill text-[10px]"
                    :class="log.status === 'success' ? 'border-emerald-500/35 bg-emerald-500/12 text-emerald-400' : log.status === 'failed' ? 'border-[var(--v2-error)]/35 bg-[var(--v2-error)]/12 text-[var(--v2-error)]' : 'border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)]'"
                  >
                    {{ log.status === 'success' ? $t('settings.p10.deliverySuccess') : log.status === 'failed' ? $t('settings.p10.deliveryFailed') : $t('settings.p10.deliveryDlq') }}
                  </span>
                  <span class="v2-pill font-mono text-[10px]">{{ log.channel }}</span>
                  <span class="font-semibold text-[var(--v2-ink)]">{{ log.title }}</span>
                </div>
                <span class="flex items-center gap-1 text-[11px] font-mono tabular-nums text-[var(--v2-ink-subtle)]">
                  <Clock :size="12" />{{ new Date(log.CreatedAt).toLocaleString() }}
                </span>
              </div>
              <div class="text-[11px] text-[var(--v2-ink-muted)] break-words bg-[var(--v2-surface)] p-2 rounded-lg border border-[var(--v2-border)]">{{ log.content }}</div>
              <div v-if="log.error_msg" class="text-red-400 font-mono text-[11px] bg-red-500/10 p-2 rounded-lg border border-red-500/20 flex items-start gap-1.5">
                <AlertCircle :size="13" class="shrink-0 mt-0.5" /><span>{{ log.error_msg }}</span>
              </div>
            </div>
          </div>
        </div>

        <div v-if="ctx.activeTab === 'notify' && !ctx.isPluginActive('extended-notifiers')" class="v2-panel p-8 text-center space-y-4">
          <div class="w-12 h-12 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-subtle)] flex items-center justify-center mx-auto">
            <Bell :size="24" />
          </div>
          <div class="space-y-1 max-w-md mx-auto">
            <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.p10.notifyPluginDisabledTitle') }}</h4>
            <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.p10.notifyPluginDisabledDesc') }}</p>
          </div>
          <div class="flex items-center justify-center gap-2">
            <button type="button" @click="ctx.enableNotifyPlugin" class="v2-btn v2-btn-primary v2-btn-sm">
              <Sparkles :size="13" />{{ $t('settings.p10.enablePluginNow') }}
            </button>
            <button type="button" @click="ctx.activeTab = 'plugins'" class="v2-btn v2-btn-sm">{{ $t('settings.p4.goToPlugins') }}</button>
          </div>
        </div>

</template>
