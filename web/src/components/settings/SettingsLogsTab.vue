<script setup lang="ts">
import { RefreshCw, Copy, Search } from 'lucide-vue-next'
defineProps<{ ctx: any }>()
</script>

<template>

        <div v-if="ctx.activeTab === 'logs'" class="v2-panel p-5 sm:p-6 space-y-4">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <h3 class="text-sm font-bold flex items-center gap-2 text-[var(--v2-ink)]">
                <span>{{ $t('settings.logs.consoleTitle') }}</span>
                <span class="v2-pill font-mono text-[10px]">
                  {{ ctx.filteredLogs.length }} / {{ ctx.logs.length }}<template v-if="ctx.logsTotal > ctx.logs.length"> ({{ $t('settings.logs.totalLines', { total: ctx.logsTotal }) }})</template>
                </span>
              </h3>
              <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.logs.consoleDesc') }}</p>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <div class="relative">
                <Search :size="12" class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
                <input v-model="ctx.logFilter" type="text" :placeholder="$t('settings.logs.searchPlaceholder')" class="v2-input pl-7 h-8 w-44 max-w-full text-xs font-mono" />
              </div>
              <label class="flex items-center gap-1.5 text-xs cursor-pointer border border-[var(--v2-border)] px-2.5 h-8 rounded-lg">
                <input type="checkbox" v-model="ctx.autoRefreshLogs" class="checkbox" />
                <span>{{ $t('settings.logs.autoRefresh') }}</span>
              </label>
              <button type="button" class="v2-btn v2-btn-sm" @click="ctx.copyAllLogs"><Copy :size="12" /><span>{{ $t('settings.p10.copyBtn') }}</span></button>
              <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="ctx.fetchLogs" :disabled="ctx.logLoading">
                <RefreshCw :size="12" :class="{ 'animate-spin': ctx.logLoading }" />
                <span>{{ $t('common.refresh') }}</span>
              </button>
            </div>
          </div>

          <div class="flex items-center gap-1.5 flex-wrap">
            <button
              v-for="lvl in ctx.logLevels"
              :key="lvl.key"
              type="button"
              @click="ctx.currentLogLevel = lvl.key"
              class="h-7 px-2.5 rounded-md text-xs font-semibold cursor-pointer transition-colors"
              :class="ctx.currentLogLevel === lvl.key ? 'bg-[var(--v2-accent)] text-white' : 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)]'"
            >
              {{ lvl.label }}
            </button>
          </div>

          <div
            v-if="ctx.logsError"
            role="alert"
            data-testid="logs-fetch-error"
            class="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-400 flex items-center justify-between gap-2"
          >
            <span>{{ ctx.logsError }}</span>
            <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.fetchLogs" :disabled="ctx.logLoading">{{ $t('common.retry') }}</button>
          </div>

          <div
            v-if="ctx.logsTruncated"
            data-testid="logs-truncated-notice"
            class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-300"
          >
            {{ $t('settings.logs.truncatedNotice', { shown: ctx.logs.length, total: ctx.logsTotal }) }}
          </div>

          <div :ref="(el) => { ctx.logContainerRef = el as HTMLElement | null }" class="bg-[#09090b] text-zinc-300 rounded-xl p-4 font-mono text-[11px] leading-relaxed max-h-[540px] overflow-y-auto space-y-1 border border-[var(--v2-border)]">
            <div
              v-for="(line, i) in ctx.filteredLogs"
              :key="i"
              class="py-0.5 px-1.5 rounded break-all"
              :class="{
                'text-red-400 bg-red-500/10': line.includes('❌') || line.includes('ERROR') || line.includes('error') || line.includes('failed'),
                'text-amber-300 bg-amber-500/10': line.includes('⚠️') || line.includes('WARN') || line.includes('warn'),
                'text-emerald-400': line.includes('✅') || line.includes('SUCCESS'),
              }"
            >
              {{ line }}
            </div>
            <div v-if="ctx.filteredLogs.length === 0" class="text-center py-14" :class="ctx.logsError ? 'text-red-400' : 'text-[var(--v2-ink-subtle)]'">
              {{ ctx.logLoading ? $t('settings.p10.loadingLogs') : (ctx.logsError || $t('settings.p10.noLogsYet')) }}
            </div>
          </div>
        </div>

</template>
