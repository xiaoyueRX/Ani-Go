<script setup lang="ts">
import { AlertCircle, Download, Plus, Puzzle, RefreshCw } from 'lucide-vue-next'
import SettingsPluginCard from './SettingsPluginCard.vue'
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
        <select v-model="ctx.pluginSourceFilter" :aria-label="$t('settings.plugins.allSources')" class="v2-input h-8 w-32 text-xs cursor-pointer">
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

    <div v-if="ctx.pluginLoading && !ctx.visiblePlugins.length && !ctx.pluginListError" data-testid="plugins-loading-skeleton" class="grid grid-cols-1 md:grid-cols-2 gap-4 animate-pulse">
      <div v-for="i in 4" :key="i" class="v2-panel-muted p-4 space-y-3">
        <div class="flex items-start justify-between gap-2">
          <div class="flex items-center gap-2.5 flex-1 min-w-0">
            <div class="w-8 h-8 rounded-lg bg-[var(--v2-surface-2)] shrink-0"></div>
            <div class="space-y-1.5 flex-1 min-w-0">
              <div class="h-3.5 w-28 rounded bg-[var(--v2-surface-2)]"></div>
              <div class="h-3 w-16 rounded-full bg-[var(--v2-surface-2)]"></div>
            </div>
          </div>
          <div class="h-5 w-9 rounded-full bg-[var(--v2-surface-2)] shrink-0"></div>
        </div>
        <div class="h-3 w-4/5 rounded bg-[var(--v2-surface-2)]"></div>
      </div>
    </div>
    <div v-else-if="ctx.pluginListError" role="alert" class="rounded-xl border border-red-500/35 bg-red-500/10 text-red-400 p-4 flex flex-wrap items-center justify-between gap-3 text-xs font-medium">
      <div class="flex items-start gap-2 min-w-0 flex-1">
        <AlertCircle :size="16" class="shrink-0 mt-0.5" />
        <span class="min-w-0 break-words">{{ $t(ctx.pluginListError) }}</span>
      </div>
      <button type="button" class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15" :disabled="ctx.pluginLoading" @click="ctx.fetchPlugins()">
        <RefreshCw :size="13" :class="{ 'animate-spin': ctx.pluginLoading }" />
        <span>{{ $t('common.refresh') }}</span>
      </button>
    </div>
    <div v-else-if="!ctx.visiblePlugins.length" class="py-10 px-4 border border-dashed border-[var(--v2-border-strong)] rounded-xl flex flex-col items-center justify-center gap-3 text-center">
      <div class="w-10 h-10 rounded-xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-subtle)] flex items-center justify-center">
        <Puzzle :size="20" />
      </div>
      <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.noPluginsFromSource') }}</p>
      <div class="flex items-center justify-center gap-2 flex-wrap">
        <button v-if="ctx.pluginSourceFilter !== 'all'" type="button" class="v2-btn v2-btn-sm" @click="ctx.pluginSourceFilter = 'all'">
          {{ $t('settings.plugins.allSources') }}
        </button>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="ctx.openAddPluginModal">
          <Plus :size="13" />
          <span>{{ $t('settings.plugins.add') }}</span>
        </button>
      </div>
    </div>
    <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <SettingsPluginCard v-for="plugin in ctx.visiblePlugins" :key="plugin.id" :ctx="ctx" :plugin="plugin" />
    </div>
  </div>

  <!-- 新增 / 导入插件弹窗 -->
  <PluginImportModal :ctx="ctx" />
</template>
