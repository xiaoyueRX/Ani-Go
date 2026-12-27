<script setup lang="ts">
import { Bell, RefreshCw, Trash2, Sparkles, AlertCircle, Activity, Filter, Clock } from 'lucide-vue-next'
defineProps<{ ctx: any }>()
</script>

<template>
        <!-- 通知投递监控面板与未启用提示 -->
        <div v-if="ctx.activeTab === 'notify' && ctx.isPluginActive('extended-notifiers')" class="v2-panel p-5 sm:p-6 space-y-5">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="flex items-center gap-3">
              <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
                <Activity :size="19" />
              </div>
              <div>
                <h3 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2 flex-wrap">
                  <span>{{ $t('settings.p4.notifyMonitorTitle') }}</span>
                  <span class="v2-pill font-mono text-[10px]">{{ ctx.notifyLogsTotal }} 条记录</span>
                </h3>
                <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">内建扩展通知器统一纳管 · 跟踪推送流水、失败重试与死信队列</p>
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
                <Filter :size="13" /> 筛选:
              </span>
              <select v-model="ctx.notifyFilterStatus" @change="ctx.notifyLogsPage = 1; ctx.fetchNotifyLogs()" class="v2-input h-8 w-36 text-xs cursor-pointer">
                <option value="all">{{ $t('settings.p4.allStatus') }}</option>
                <option value="success">仅成功 (Success)</option>
                <option value="failed">仅失败 (Failed)</option>
                <option value="dlq">仅死信 (DLQ)</option>
              </select>
              <select v-model="ctx.notifyFilterChannel" @change="ctx.notifyLogsPage = 1; ctx.fetchNotifyLogs()" class="v2-input h-8 w-36 text-xs cursor-pointer">
                <option value="all">{{ $t('settings.p4.allChannels') }}</option>
                <option value="Telegram">Telegram</option>
                <option value="WeChat">企业微信</option>
                <option value="DingTalk">钉钉</option>
                <option value="Feishu">飞书</option>
                <option value="Bark">Bark</option>
                <option value="ServerChan">Server酱</option>
                <option value="Discord">Discord</option>
                <option value="Slack">Slack</option>
                <option value="Gotify">Gotify</option>
                <option value="Ntfy">Ntfy</option>
                <option value="Email">邮件 (Email)</option>
                <option value="Pushover">Pushover</option>
                <option value="Matrix">Matrix</option>
              </select>
            </div>
            <div class="flex items-center gap-2 text-xs">
              <button type="button" class="v2-btn v2-btn-sm" @click="if (ctx.notifyLogsPage > 1) { ctx.notifyLogsPage--; ctx.fetchNotifyLogs() }" :disabled="ctx.notifyLogsPage <= 1 || ctx.notifyLogsLoading">上一页</button>
              <span class="font-mono text-[var(--v2-ink-muted)]">{{ ctx.notifyLogsPage }} / {{ Math.ceil(ctx.notifyLogsTotal / ctx.notifyLogsPageSize) || 1 }}</span>
              <button type="button" class="v2-btn v2-btn-sm" @click="if (ctx.notifyLogsPage * ctx.notifyLogsPageSize < ctx.notifyLogsTotal) { ctx.notifyLogsPage++; ctx.fetchNotifyLogs() }" :disabled="ctx.notifyLogsPage * ctx.notifyLogsPageSize >= ctx.notifyLogsTotal || ctx.notifyLogsLoading">下一页</button>
            </div>
          </div>

          <div v-if="ctx.notifyLogsLoading" class="py-10 flex justify-center">
            <span class="loading loading-spinner loading-sm text-[var(--v2-accent)]"></span>
          </div>
          <div v-else-if="ctx.notifyLogs.length === 0" class="text-center py-8 border border-dashed border-[var(--v2-border-strong)] rounded-xl text-xs text-[var(--v2-ink-muted)] space-y-1">
            <p class="font-semibold">暂无投递流水记录</p>
            <p class="text-[11px] text-[var(--v2-ink-subtle)]">当触发下载、入库或点击测试通知时将在此记录流水</p>
          </div>
          <div v-else class="space-y-2.5">
            <div v-for="log in ctx.notifyLogs" :key="log.ID" class="v2-panel-muted p-3.5 space-y-2 text-xs">
              <div class="flex items-center justify-between gap-2 flex-wrap">
                <div class="flex items-center gap-2 flex-wrap">
                  <span class="badge badge-xs" :class="log.status === 'success' ? 'badge-success' : log.status === 'failed' ? 'badge-error' : 'badge-warning'">
                    {{ log.status === 'success' ? '送达成功' : log.status === 'failed' ? '投递失败' : '死信丢弃' }}
                  </span>
                  <span class="v2-pill font-mono text-[10px]">{{ log.channel }}</span>
                  <span class="font-semibold text-[var(--v2-ink)]">{{ log.title }}</span>
                </div>
                <span class="flex items-center gap-1 text-[11px] font-mono text-[var(--v2-ink-subtle)]">
                  <Clock :size="12" />{{ new Date(log.CreatedAt).toLocaleString() }}
                </span>
              </div>
              <div class="font-mono text-[11px] text-[var(--v2-ink-muted)] break-all bg-[var(--v2-surface)] p-2 rounded-lg border border-[var(--v2-border)]">{{ log.content }}</div>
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
            <h4 class="text-sm font-bold text-[var(--v2-ink)]">消息通知推送插件已停用</h4>
            <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">消息通知推送功能由内建扩展通知插件提供。启用后可配置多渠道消息推送并查看投递监控流水。</p>
          </div>
          <div class="flex items-center justify-center gap-2">
            <button type="button" @click="ctx.enableNotifyPlugin" class="v2-btn v2-btn-primary v2-btn-sm">
              <Sparkles :size="13" />立即启用插件
            </button>
            <button type="button" @click="ctx.activeTab = 'plugins'" class="v2-btn v2-btn-sm">{{ $t('settings.p4.goToPlugins') }}</button>
          </div>
        </div>

</template>
