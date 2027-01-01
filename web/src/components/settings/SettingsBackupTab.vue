<script setup lang="ts">
import { Download, Database, Upload, Trash2, Sparkles, RotateCcw, Loader2, ShieldAlert } from 'lucide-vue-next'
import SettingsMigrateModal from './SettingsMigrateModal.vue'
defineProps<{ ctx: any }>()
</script>

<template>
  <!-- 数据归档、备份列表与迁移 -->
  <div v-if="ctx.activeTab === 'backup'" class="space-y-5">
    <div v-if="ctx.isPluginActive('data-migrate')" class="v2-panel p-5 sm:p-6 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div>
        <h3 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2">
          <Sparkles class="text-[var(--v2-accent)]" :size="16" />
          <span>{{ $t('settings.migrate.title') }}</span>
        </h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.migrate.desc') }}</p>
      </div>
      <button type="button" @click="ctx.openMigrateModal" class="v2-btn v2-btn-primary v2-btn-sm shrink-0">
        <Upload :size="13" />
        <span>{{ $t('settings.plugins.migrateBtn') }}</span>
      </button>
    </div>

    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.backup.title') }}</h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.backup.desc') }}</p>
        </div>
        <div class="flex items-center gap-3 flex-wrap">
          <label class="flex items-center gap-2 cursor-pointer text-xs">
            <input
              type="checkbox"
              v-model="ctx.showBackupEpisodes"
              class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer"
            />
            <span>{{ $t('settings.backup.includeEpisodes') }}</span>
          </label>
          <button type="button" @click="ctx.createBackup" :disabled="ctx.creatingBackup" class="v2-btn v2-btn-primary v2-btn-sm">
            <Database :size="13" />
            <span>{{ ctx.creatingBackup ? $t('settings.backup.creating') : $t('settings.backup.createNow') }}</span>
          </button>
        </div>
      </div>

      <div
        role="note"
        data-testid="backup-sensitive-hint"
        class="flex items-start gap-2.5 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-300/95 leading-relaxed"
      >
        <ShieldAlert :size="15" class="shrink-0 mt-0.5 text-amber-400" />
        <span>{{ $t('settings.backup.sensitiveHint') }}</span>
      </div>

      <div class="overflow-x-auto overscroll-x-contain touch-pan-x border border-[var(--v2-border)] rounded-xl">
        <table class="w-full text-left text-xs">
          <thead>
            <tr class="bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-b border-[var(--v2-border)]">
              <th class="px-4 py-2.5 font-semibold">{{ $t('settings.backup.tableFile') }}</th>
              <th class="px-4 py-2.5 font-semibold">{{ $t('settings.backup.tableSize') }}</th>
              <th class="px-4 py-2.5 font-semibold">{{ $t('settings.backup.tableTime') }}</th>
              <th class="px-4 py-2.5 font-semibold text-right">{{ $t('settings.backup.tableAction') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-[var(--v2-border)]">
            <tr v-if="ctx.backupList.length === 0">
              <td colspan="4" class="text-center py-8 text-[var(--v2-ink-subtle)]">{{ $t('settings.backup.empty') }}</td>
            </tr>
            <tr v-for="b in ctx.backupList" :key="b.name" class="hover:bg-[var(--v2-surface-2)]/60">
              <td class="px-4 py-2.5 font-mono font-semibold">{{ b.name }}</td>
              <td class="px-4 py-2.5 font-mono tabular-nums">{{ ctx.formatBackupSize(b.size) }}</td>
              <td class="px-4 py-2.5 text-[var(--v2-ink-muted)]">{{ ctx.formatBackupTime(b.mod_time) }}</td>
              <td class="px-4 py-2.5 text-right">
                <div class="inline-flex items-center gap-1">
                  <button
                    type="button"
                    @click="ctx.downloadBackup(b.name)"
                    :disabled="ctx.downloadingBackup === b.name"
                    class="v2-btn v2-btn-ghost v2-btn-sm px-2"
                    :title="ctx.downloadingBackup === b.name ? $t('settings.backup.downloading') : $t('settings.backup.download')"
                    :aria-label="ctx.downloadingBackup === b.name ? $t('settings.backup.downloading') : $t('settings.backup.download')"
                  >
                    <Loader2 v-if="ctx.downloadingBackup === b.name" :size="13" class="animate-spin" />
                    <Download v-else :size="13" />
                  </button>
                  <button type="button" @click="ctx.restoreBackup(b.name)" :disabled="ctx.restoringBackup" class="v2-btn v2-btn-ghost v2-btn-sm px-2 text-amber-400" :title="$t('settings.backup.restore')" :aria-label="$t('settings.backup.restore')">
                    <RotateCcw :size="13" />
                  </button>
                  <button type="button" @click="ctx.deleteBackup(b.name)" :disabled="ctx.deletingBackup === b.name" class="v2-btn v2-btn-ghost v2-btn-sm px-2 text-red-400" :title="$t('settings.backup.delete')" :aria-label="$t('settings.backup.delete')">
                    <Trash2 :size="13" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>

  <!-- 数据导入与迁移弹窗 -->
  <SettingsMigrateModal :ctx="ctx" />
</template>
