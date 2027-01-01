<script setup lang="ts">
import { Play, RefreshCw, Save, Tv, Wifi } from 'lucide-vue-next'
import type { ConnectionTestResult, MediaSyncReport, SyncFormState } from '../composables/useMediaSyncCleanup'
import MediaSyncAdapterFields from './MediaSyncAdapterFields.vue'
import MediaSyncResultBanners from './MediaSyncResultBanners.vue'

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
        <input v-model="syncForm.sync_enabled" type="checkbox" class="w-3.5 h-3.5 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer" />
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

    <div v-if="syncForm.env_overridden?.length" data-testid="media-sync-env-overridden-banner" class="rounded-xl border border-amber-500/30 bg-amber-500/8 px-3 py-2 text-xs text-amber-300">
      {{ $t('settings.syncCleanup.envOverriddenNotice', { fields: syncForm.env_overridden.join(', ') }) }}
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

      <MediaSyncAdapterFields
        :sync-form="syncForm"
        :media-url-placeholder="mediaUrlPlaceholder"
      />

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

    <MediaSyncResultBanners
      :connection-test-result="connectionTestResult"
      :last-sync-report="lastSyncReport"
    />
  </div>
</template>
