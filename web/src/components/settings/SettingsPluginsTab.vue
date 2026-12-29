<script setup lang="ts">
import { Download, Bell, RefreshCw, Upload, Trash2, AlertCircle, Plus, Calendar, Link2, FolderCheck, Film } from 'lucide-vue-next'
import PluginPanel from '../PluginPanel.vue'
import PluginImportModal from './PluginImportModal.vue'
defineProps<{ ctx: any }>()
</script>

<template>
  <!-- 插件生态面板 -->
  <div v-if="ctx.activeTab === 'plugins'" class="v2-panel p-5 sm:p-6 space-y-5">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
      <div>
        <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.plugins.title') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.plugins.desc') }}</p>
      </div>
      <div class="flex items-center gap-2 flex-wrap">
        <select v-model="ctx.pluginSourceFilter" class="v2-input h-8 w-32 text-xs cursor-pointer">
          <option value="all">{{ $t('settings.plugins.allSources') }}</option>
          <option value="official">{{ $t('settings.plugins.official') }}</option>
          <option value="community">{{ $t('settings.plugins.community') }}</option>
        </select>
        <button type="button" class="v2-btn v2-btn-sm" @click="ctx.exportPluginsJSON" :disabled="!ctx.customPlugins.length || ctx.pluginLoading || !!ctx.pluginListError">
          <Download :size="13" />
          <span>{{ $t('settings.plugins.exportConfig') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" @click="ctx.reloadPlugins" :disabled="ctx.pluginLoading || ctx.pendingPlugins.size > 0">
          <RefreshCw :size="13" :class="{ 'animate-spin': ctx.pluginLoading }" />
          <span>{{ $t('settings.plugins.reload') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="ctx.openAddPluginModal">
          <Plus :size="13" />
          <span>{{ $t('settings.plugins.add') }}</span>
        </button>
      </div>
    </div>

    <div v-if="ctx.pluginListError" role="alert" class="text-xs text-red-400 flex items-center gap-2">
      <span>{{ $t(ctx.pluginListError) }}</span>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="ctx.pluginLoading" @click="ctx.fetchPlugins()">{{ $t('common.refresh') }}</button>
    </div>
    <div v-else-if="!ctx.visiblePlugins.length" class="py-8 text-center text-xs text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.noPluginsFromSource') }}</div>
    <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div
        v-for="plugin in ctx.visiblePlugins"
        :key="plugin.id"
        class="v2-panel-muted p-4 flex flex-col justify-between gap-3 min-w-0 [overflow-wrap:anywhere]"
        :class="{ 'border-[var(--v2-accent)]/35': plugin.enabled }"
      >
        <div class="space-y-2">
          <div class="flex items-start justify-between gap-2">
            <div class="flex items-start gap-2.5 min-w-0">
              <div class="w-8 h-8 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)] text-[var(--v2-accent)] flex items-center justify-center shrink-0 mt-0.5">
                <component :is="ctx.pluginIconComponent(plugin.icon)" :size="16" />
              </div>
              <div class="min-w-0">
                <div class="flex items-center gap-2 flex-wrap">
                  <h4 class="font-bold text-sm text-[var(--v2-ink)]">{{ plugin.name }}</h4>
                  <span class="v2-pill font-mono text-[10px]">v{{ plugin.version || '1.0' }}</span>
                </div>
                <div class="flex items-center gap-1.5 mt-1 text-[10px] flex-wrap">
                  <span class="v2-pill h-5">{{ plugin.origin === 'official' ? $t('settings.plugins.official') : $t('settings.plugins.community') }}</span>
                  <span v-if="plugin.status === 'suspended'" class="inline-flex items-center px-1.5 py-0.5 rounded-full border border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)] text-[10px] font-semibold">{{ $t('settings.plugins.statusSuspended') }}</span>
                  <span v-else-if="plugin.status === 'loading'" class="inline-flex items-center px-1.5 py-0.5 rounded-full border border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)] text-[10px] font-semibold">{{ $t('settings.plugins.statusLoading') }}</span>
                  <span v-else-if="plugin.status === 'disposing'" class="inline-flex items-center px-1.5 py-0.5 rounded-full border border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)] text-[10px] font-semibold">{{ $t('settings.plugins.statusDisposing') }}</span>
                  <span v-else-if="plugin.status === 'error'" class="inline-flex items-center px-1.5 py-0.5 rounded-full border border-[var(--v2-error)]/35 bg-[var(--v2-error)]/12 text-[var(--v2-error)] text-[10px] font-semibold">{{ $t('settings.plugins.statusError') }}</span>
                  <span v-else-if="ctx.pluginRunning(plugin)" class="text-emerald-400 font-semibold">{{ $t('settings.plugins.statusRunning') }}</span>
                  <span v-else class="text-[var(--v2-ink-subtle)]">{{ $t('settings.plugins.statusStopped') }}</span>
                </div>
              </div>
            </div>
            <div class="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                role="switch"
                :aria-checked="!!plugin.enabled"
                :aria-label="plugin.name"
                :disabled="ctx.pluginLoading || ctx.pendingPlugins.has(plugin.id)"
                class="relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border border-[var(--v2-border)] transition-colors cursor-pointer disabled:opacity-50"
                :class="plugin.enabled ? 'bg-[var(--v2-accent)] border-[var(--v2-accent)]' : 'bg-[var(--v2-surface-3)]'"
                @click="ctx.togglePlugin(plugin)"
              >
                <span
                  class="inline-block h-3.5 w-3.5 rounded-full bg-white shadow transition-transform"
                  :class="plugin.enabled ? 'translate-x-4' : 'translate-x-0.5'"
                ></span>
              </button>
              <button
                v-if="!plugin.is_builtin"
                type="button"
                :disabled="ctx.pluginLoading || ctx.pendingPlugins.has(plugin.id)"
                :aria-label="$t('settings.plugins.deleteNamed', { name: plugin.name })"
                @click="ctx.deletePlugin(plugin.id)"
                class="p-1 text-red-400 hover:bg-red-500/10 rounded"
              >
                <Trash2 :size="13" />
              </button>
            </div>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ plugin.description || $t('settings.plugins.noDesc') }}</p>

          <p v-if="plugin.status === 'suspended' && plugin.missing_dependencies?.length" class="rounded-lg bg-amber-500/10 border border-amber-500/25 p-2.5 text-xs text-amber-400">
            {{ $t('settings.plugins.missingDependencies', { names: plugin.missing_dependencies.join(', ') }) }}
          </p>
          <div v-else-if="plugin.status === 'error' || plugin.error" class="p-2 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-[11px] font-mono">
            <AlertCircle :size="12" class="inline mr-1" />{{ plugin.error || $t('settings.plugins.statusError') }}
          </div>
        </div>

        <fieldset v-if="ctx.pluginRunning(plugin)" class="min-w-0 pt-2 border-t border-[var(--v2-border)]" :disabled="ctx.pluginLoading || ctx.pluginSaving || ctx.pendingPlugins.has(plugin.id)">
          <PluginPanel v-if="plugin.panel" :key="JSON.stringify([plugin.url, plugin.panel])" :plugin="plugin" />
          <div v-else-if="plugin.id === 'data-migrate'" class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.dataMigrateDesc') }}</span>
            <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="ctx.openMigrateModal">
              <Upload :size="12" />
              <span>{{ $t('settings.plugins.migrateBtn') }}</span>
            </button>
          </div>
          <div v-else-if="plugin.id === 'extended-notifiers'" class="space-y-2">
            <div class="flex items-center justify-between gap-2 flex-wrap text-[11px]">
              <span class="text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.extendedNotifiersDesc') }}</span>
              <span class="font-mono text-[10px] text-[var(--v2-ink-subtle)]">{{ $t('settings.plugins.totalNotified') }}: {{ ctx.notifyStats.total }}</span>
            </div>
            <div class="flex items-center justify-end gap-2">
              <button type="button" class="v2-btn v2-btn-sm" @click="ctx.activeTab = 'notify'">
                <Bell :size="12" />
                <span>{{ $t('settings.plugins.notifyChannelSettings') }}</span>
              </button>
            </div>
          </div>
          <div v-else-if="plugin.id === 'yuc_schedule'" class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.yucScheduleDesc') }}</span>
            <router-link to="/schedule" class="v2-btn v2-btn-sm shrink-0">
              <Calendar :size="12" />
              <span>{{ $t('settings.plugins.viewSchedule') }}</span>
            </router-link>
          </div>
          <div v-else-if="plugin.id === 'metadata-mapping'" class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.metaMappingDesc') }}</span>
            <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.activeTab = 'bangumi'">
              <Link2 :size="12" />
              <span>{{ $t('settings.plugins.goMetadataSettings') }}</span>
            </button>
          </div>
          <div v-else-if="plugin.id === 'standard-naming'" class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.geekNamingDesc') }}</span>
            <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.activeTab = 'paths'">
              <FolderCheck :size="12" />
              <span>{{ $t('settings.plugins.goPathSettings') }}</span>
            </button>
          </div>
          <div v-else-if="plugin.id === 'nfo_scraper'" class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.nfoScraperDesc') }}</span>
            <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="ctx.activeTab = 'paths'">
              <Film :size="12" />
              <span>{{ $t('settings.plugins.goPathSettings') }}</span>
            </button>
          </div>
          <div v-else class="flex items-center justify-between gap-2 text-[11px] text-[var(--v2-ink-subtle)]">
            <span>{{ $t('settings.plugins.serviceRunning') }}</span>
            <span class="text-emerald-400 font-semibold">{{ $t('settings.plugins.statusRunning') }}</span>
          </div>
        </fieldset>
      </div>
    </div>
  </div>

  <!-- 新增 / 导入插件弹窗 -->
  <PluginImportModal :ctx="ctx" />
</template>
