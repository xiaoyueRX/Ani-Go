<script setup lang="ts">
import { Check, Download, Database, Upload, Trash2, Sparkles, X, RotateCcw, Loader2 } from 'lucide-vue-next'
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
                  <input type="checkbox" v-model="ctx.showBackupEpisodes" class="checkbox" />
                  <span>{{ $t('settings.backup.includeEpisodes') }}</span>
                </label>
                <button type="button" @click="ctx.createBackup" :disabled="ctx.creatingBackup" class="v2-btn v2-btn-primary v2-btn-sm">
                  <Database :size="13" />
                  <span>{{ ctx.creatingBackup ? $t('settings.backup.creating') : $t('settings.backup.createNow') }}</span>
                </button>
              </div>
            </div>

            <div class="overflow-x-auto border border-[var(--v2-border)] rounded-xl">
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
                        <button type="button" @click="ctx.downloadBackup(b.name)" class="v2-btn v2-btn-ghost v2-btn-sm px-2" :title="$t('settings.backup.download')" :aria-label="$t('settings.backup.download')">
                          <Download :size="13" />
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
    <div v-if="ctx.showMigrateModal" class="fixed inset-0 z-[100] flex items-center justify-center p-4 bg-black/60 backdrop-blur-sm">
      <div class="v2-panel w-full max-w-xl max-h-[90vh] overflow-y-auto p-5 sm:p-6 shadow-2xl space-y-5 border border-[var(--v2-border-strong)]">
        <div class="flex items-center justify-between gap-3">
          <div>
            <h3 class="text-base font-bold flex items-center gap-2 text-[var(--v2-ink)]">
              <Database class="text-[var(--v2-accent)]" :size="18" />
              <span>{{ $t('settings.migrate.title') }}</span>
            </h3>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.migrate.desc') }}</p>
          </div>
          <button type="button" @click="ctx.showMigrateModal = false" class="v2-btn v2-btn-ghost v2-btn-sm px-2" :aria-label="$t('common.close')">
            <X :size="16" />
          </button>
        </div>

        <div class="app-segmented w-full grid grid-cols-2">
          <button type="button" class="app-segmented-btn justify-center" :data-active="ctx.migrateMode === 'upload'" @click="ctx.migrateMode = 'upload'">
            {{ $t('settings.migrate.tabUpload') }}
          </button>
          <button type="button" class="app-segmented-btn justify-center" :data-active="ctx.migrateMode === 'path'" @click="ctx.migrateMode = 'path'">
            {{ $t('settings.migrate.tabPath') }}
          </button>
        </div>

        <div v-if="ctx.migrateMode === 'upload'" class="border border-dashed border-[var(--v2-border-strong)] rounded-xl p-6 text-center bg-[var(--v2-surface-2)] cursor-pointer relative hover:border-[var(--v2-accent)]/60 transition-colors">
          <input type="file" accept=".db,.sqlite,.sqlite3,.json,.zip" class="absolute inset-0 w-full h-full opacity-0 cursor-pointer" @change="ctx.onMigrateFileSelect" />
          <div class="flex flex-col items-center gap-2 pointer-events-none">
            <div class="w-11 h-11 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center">
              <Upload :size="20" />
            </div>
            <p class="text-xs font-semibold">{{ ctx.migrateFile ? ctx.migrateFile.name : $t('settings.migrate.selectFile') }}</p>
            <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.migrate.fileHint') }}</p>
          </div>
        </div>

        <div v-else class="space-y-1.5">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.migrate.pathLabel') }}</label>
          <input v-model="ctx.migratePath" type="text" :placeholder="$t('settings.migrate.pathPlaceholder')" class="v2-input font-mono text-xs" />
        </div>

        <div class="v2-panel-muted p-3 text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.migrate.notice') }}</div>

        <div v-if="ctx.migrateResult" class="v2-panel border-emerald-500/30 bg-emerald-500/10 p-4 space-y-2.5">
          <div class="flex items-center gap-2 text-emerald-400 font-bold text-xs">
            <Check :size="15" />
            <span>{{ $t('settings.migrate.resultTitle') }}</span>
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-2 text-center font-mono">
            <div class="p-2 rounded-lg bg-[var(--v2-surface)]">
              <div class="text-base font-bold text-[var(--v2-accent)]">+{{ ctx.migrateResult.Subscriptions || 0 }}</div>
              <div class="text-[10px] text-[var(--v2-ink-subtle)]">{{ $t('settings.migrate.subsCount') }}</div>
            </div>
            <div class="p-2 rounded-lg bg-[var(--v2-surface)]">
              <div class="text-base font-bold text-emerald-400">+{{ ctx.migrateResult.Episodes || 0 }}</div>
              <div class="text-[10px] text-[var(--v2-ink-subtle)]">{{ $t('settings.migrate.epsCount') }}</div>
            </div>
            <div class="p-2 rounded-lg bg-[var(--v2-surface)]">
              <div class="text-base font-bold">+{{ ctx.migrateResult.Downloads || 0 }}</div>
              <div class="text-[10px] text-[var(--v2-ink-subtle)]">{{ $t('settings.migrate.dlsCount') }}</div>
            </div>
          </div>
          <p v-if="ctx.migrateResult.Skipped" class="text-xs text-[var(--v2-ink-muted)]">{{ ctx.migrateResult.Skipped }} {{ $t('settings.migrate.skippedCount') }}</p>
          <div v-if="ctx.migrateResult.Errors && ctx.migrateResult.Errors.length" class="text-[11px] text-red-400">
            <div class="font-semibold mb-1">{{ $t('settings.migrate.errorsTitle') }}:</div>
            <ul class="list-disc list-inside space-y-0.5 font-mono">
              <li v-for="err in ctx.migrateResult.Errors" :key="err">{{ err }}</li>
            </ul>
          </div>
        </div>

        <p v-if="ctx.migrateError" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 p-3 rounded-lg">{{ ctx.migrateError }}</p>

        <div class="flex items-center justify-end gap-2 pt-2 border-t border-[var(--v2-border)]">
          <button type="button" @click="ctx.showMigrateModal = false" class="v2-btn v2-btn-ghost">{{ ctx.migrateResult ? $t('settings.migrate.closeBtn') : $t('common.cancel') }}</button>
          <button
            v-if="!ctx.migrateResult"
            type="button"
            @click="ctx.executeMigration"
            :disabled="ctx.migrating || (ctx.migrateMode === 'upload' && !ctx.migrateFile)"
            class="v2-btn v2-btn-primary"
          >
            <Loader2 v-if="ctx.migrating" :size="13" class="animate-spin" />
            <Upload v-else :size="13" />
            <span>{{ ctx.migrating ? $t('settings.migrate.importing') : $t('settings.migrate.startBtn') }}</span>
          </button>
        </div>
      </div>
    </div>
</template>
