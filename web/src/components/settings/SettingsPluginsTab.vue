<script setup lang="ts">
import { Download, RefreshCw, Plus } from 'lucide-vue-next'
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

    <div v-if="ctx.pluginListError" role="alert" class="text-xs text-red-400 flex items-center gap-2">
      <span>{{ $t(ctx.pluginListError) }}</span>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="ctx.pluginLoading" @click="ctx.fetchPlugins()">{{ $t('common.refresh') }}</button>
    </div>
    <div v-else-if="!ctx.visiblePlugins.length" class="py-8 text-center text-xs text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.noPluginsFromSource') }}</div>
    <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <SettingsPluginCard v-for="plugin in ctx.visiblePlugins" :key="plugin.id" :ctx="ctx" :plugin="plugin" />
    </div>
  </div>

  <!-- 新增 / 导入插件弹窗 -->
  <PluginImportModal :ctx="ctx" />
</template>
