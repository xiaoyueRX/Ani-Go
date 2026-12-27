<script setup lang="ts">
import { Database, Play, RefreshCw, Save, Tv, Wifi } from 'lucide-vue-next'
import type { ConnectionTestResult, MediaSyncReport, SyncFormState } from '../composables/useMediaSyncCleanup'

defineProps<{
  syncForm: SyncFormState
  mediaUrlPlaceholder: string
  syncError: string
  savingSync: boolean
  testingMedia: boolean
  runningSync: boolean
  connectionTestResult: ConnectionTestResult | null
  lastSyncReport: MediaSyncReport | null
}>()

defineEmits<{
  save: []
  test: []
  run: []
  retry: []
}>()
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <Tv :size="16" class="text-[var(--v2-accent)]" />
        <h4 class="text-xs font-bold uppercase tracking-wider text-[var(--v2-ink)]">
          {{ $t('settings.syncCleanup.mediaSectionTitle') }}
        </h4>
      </div>
      <label class="inline-flex items-center gap-2 text-xs text-[var(--v2-ink-muted)] cursor-pointer select-none">
        <input v-model="syncForm.sync_enabled" type="checkbox" class="toggle toggle-xs toggle-primary" />
        <span>{{ $t('settings.syncCleanup.syncEnabled') }}</span>
      </label>
    </div>

    <div
      v-if="syncError"
      class="rounded-xl border border-red-500/30 bg-red-500/8 px-3 py-2 text-xs text-red-400 flex flex-wrap items-center justify-between gap-2"
    >
      <span class="min-w-0 break-words">{{ syncError }}</span>
      <button type="button" class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300" @click="$emit('retry')">
        <RefreshCw :size="12" />
        <span>{{ $t('settings.syncCleanup.retry') }}</span>
      </button>
    </div>

    <div class="grid sm:grid-cols-2 gap-3.5">
      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.adapterLabel') }}</label>
        <select v-model="syncForm.adapter" class="v2-input cursor-pointer text-xs">
          <option value="disabled">{{ $t('settings.syncCleanup.adapterDisabled') }}</option>
          <option value="fnmedia">{{ $t('settings.syncCleanup.adapterFnmedia') }}</option>
          <option value="emby">{{ $t('settings.syncCleanup.adapterEmby') }}</option>
          <option value="jellyfin">{{ $t('settings.syncCleanup.adapterJellyfin') }}</option>
        </select>
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.syncDirection') }}</label>
        <select v-model="syncForm.sync_direction" class="v2-input cursor-pointer text-xs">
          <option value="bidirectional">{{ $t('settings.syncCleanup.directionBidirectional') }}</option>
          <option value="push">{{ $t('settings.syncCleanup.directionPush') }}</option>
        </select>
      </div>

      <template v-if="syncForm.adapter !== 'disabled'">
        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.serverUrl') }}</label>
          <input
            v-model="syncForm.url"
            type="text"
            :placeholder="mediaUrlPlaceholder"
            class="v2-input font-mono text-xs"
          />
        </div>

        <div class="space-y-1">
          <div class="flex items-center justify-between">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.apiToken') }}</label>
            <span v-if="syncForm.token_configured" class="text-[10px] text-emerald-400 font-semibold">
              {{ $t('settings.syncCleanup.secretConfigured') }}
            </span>
          </div>
          <input
            v-model="syncForm.token"
            type="password"
            autocomplete="off"
            :placeholder="syncForm.token_configured ? '••••••••' : $t('settings.syncCleanup.apiTokenPlaceholder')"
            class="v2-input font-mono text-xs"
          />
        </div>

        <div class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.username') }}</label>
          <input
            v-model="syncForm.username"
            type="text"
            :placeholder="$t('settings.syncCleanup.usernamePlaceholder')"
            class="v2-input text-xs"
          />
        </div>

        <div v-if="syncForm.adapter === 'fnmedia'" class="space-y-1">
          <div class="flex items-center justify-between">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.password') }}</label>
            <span v-if="syncForm.password_configured" class="text-[10px] text-emerald-400 font-semibold">
              {{ $t('settings.syncCleanup.secretConfigured') }}
            </span>
          </div>
          <input
            v-model="syncForm.password"
            type="password"
            autocomplete="off"
            placeholder="••••••••"
            class="v2-input font-mono text-xs"
          />
        </div>

        <div v-else class="space-y-1">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.userId') }}</label>
          <input
            v-model="syncForm.user_id"
            type="text"
            :placeholder="$t('settings.syncCleanup.userIdPlaceholder')"
            class="v2-input font-mono text-xs"
          />
        </div>

        <div v-if="syncForm.adapter === 'fnmedia'" class="space-y-1 sm:col-span-2">
          <label class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1.5">
            <Database :size="12" />
            <span>{{ $t('settings.syncCleanup.sqlitePath') }}</span>
          </label>
          <input
            v-model="syncForm.sqlite_path"
            type="text"
            placeholder="./data/fnmedia.db"
            class="v2-input font-mono text-xs"
          />
          <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.syncCleanup.sqlitePathHint') }}</p>
        </div>
      </template>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.syncInterval') }}</label>
        <input v-model="syncForm.sync_interval" type="text" placeholder="30m" class="v2-input font-mono text-xs" />
      </div>

      <div class="space-y-1">
        <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.watchedThreshold') }}</label>
        <input
          v-model.number="syncForm.watched_threshold"
          type="number"
          min="1"
          max="100"
          class="v2-input font-mono text-xs"
        />
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="savingSync" @click="$emit('save')">
        <Save :size="13" />
        <span>{{ savingSync ? $t('settings.syncCleanup.saving') : $t('settings.syncCleanup.saveSyncConfig') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="testingMedia" @click="$emit('test')">
        <Wifi :size="13" />
        <span>{{ testingMedia ? $t('settings.testing') : $t('settings.syncCleanup.testConnection') }}</span>
      </button>
      <button
        type="button"
        class="v2-btn v2-btn-sm"
        :disabled="runningSync || syncForm.adapter === 'disabled'"
        @click="$emit('run')"
      >
        <Play :size="13" />
        <span>{{ runningSync ? $t('settings.syncCleanup.syncing') : $t('settings.syncCleanup.runSyncNow') }}</span>
      </button>
    </div>

    <div
      v-if="connectionTestResult"
      class="v2-panel-muted p-3 text-xs flex flex-wrap items-center justify-between gap-2"
      :class="connectionTestResult.ok ? 'border-emerald-500/35' : 'border-red-500/35'"
    >
      <span class="min-w-0 break-words" :class="connectionTestResult.ok ? 'text-emerald-400' : 'text-red-400'">
        {{ connectionTestResult.message }}
        <template v-if="connectionTestResult.server_name">
          ({{ connectionTestResult.server_name }}<template v-if="connectionTestResult.version"> {{ connectionTestResult.version }}</template>)
        </template>
        <template v-if="connectionTestResult.error"> — {{ connectionTestResult.error }}</template>
      </span>
      <span class="font-mono text-[11px] text-[var(--v2-ink-subtle)] shrink-0">{{ connectionTestResult.latency_ms }}ms</span>
    </div>

    <div v-if="lastSyncReport" class="v2-panel-muted p-3 text-xs space-y-1.5">
      <div class="flex items-center justify-between gap-2 flex-wrap">
        <span class="font-semibold text-[var(--v2-ink)]">{{ $t('settings.syncCleanup.lastSyncTitle') }}</span>
        <span class="font-mono text-[11px] text-[var(--v2-ink-subtle)]">{{ lastSyncReport.finished_at }}</span>
      </div>
      <p class="text-[var(--v2-ink-muted)] break-words">{{ lastSyncReport.message }}</p>
    </div>
  </div>
</template>
