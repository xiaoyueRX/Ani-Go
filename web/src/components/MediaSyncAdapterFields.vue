<script setup lang="ts">
import { Database } from 'lucide-vue-next'
import type { SyncFormState } from '../composables/useMediaSyncCleanup'

defineProps<{
  syncForm: SyncFormState
  mediaUrlPlaceholder: string
}>()
</script>

<template>
  <template v-if="syncForm.adapter !== 'disabled'">
    <div class="space-y-1">
      <label for="media-sync-server-url" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.serverUrl') }}</label>
      <input
        id="media-sync-server-url"
        v-model="syncForm.url"
        type="text"
        :placeholder="mediaUrlPlaceholder"
        class="v2-input font-mono text-xs"
      />
    </div>

    <div class="space-y-1">
      <div class="flex items-center justify-between">
        <label for="media-sync-api-token" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.apiToken') }}</label>
        <span v-if="syncForm.token_configured" class="text-[10px] text-emerald-400 font-semibold">
          {{ $t('settings.syncCleanup.secretConfigured') }}
        </span>
      </div>
      <input
        id="media-sync-api-token"
        v-model="syncForm.token"
        type="password"
        autocomplete="off"
        :placeholder="syncForm.token_configured ? '••••••••' : $t('settings.syncCleanup.apiTokenPlaceholder')"
        class="v2-input font-mono text-xs"
      />
    </div>

    <div class="space-y-1">
      <label for="media-sync-username" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.username') }}</label>
      <input
        id="media-sync-username"
        v-model="syncForm.username"
        type="text"
        :placeholder="$t('settings.syncCleanup.usernamePlaceholder')"
        class="v2-input text-xs"
      />
    </div>

    <div v-if="syncForm.adapter === 'fnmedia'" class="space-y-1">
      <div class="flex items-center justify-between">
        <label for="media-sync-password" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.password') }}</label>
        <span v-if="syncForm.password_configured" class="text-[10px] text-emerald-400 font-semibold">
          {{ $t('settings.syncCleanup.secretConfigured') }}
        </span>
      </div>
      <input
        id="media-sync-password"
        v-model="syncForm.password"
        type="password"
        autocomplete="off"
        placeholder="••••••••"
        class="v2-input font-mono text-xs"
      />
    </div>

    <div v-else class="space-y-1">
      <label for="media-sync-user-id" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.syncCleanup.userId') }}</label>
      <input
        id="media-sync-user-id"
        v-model="syncForm.user_id"
        type="text"
        :placeholder="$t('settings.syncCleanup.userIdPlaceholder')"
        class="v2-input font-mono text-xs"
      />
    </div>

    <div v-if="syncForm.adapter === 'fnmedia'" class="space-y-1 sm:col-span-2">
      <label for="media-sync-sqlite-path" class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1.5">
        <Database :size="12" />
        <span>{{ $t('settings.syncCleanup.sqlitePath') }}</span>
      </label>
      <input
        id="media-sync-sqlite-path"
        v-model="syncForm.sqlite_path"
        type="text"
        placeholder="./data/fnmedia.db"
        class="v2-input font-mono text-xs"
      />
      <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.syncCleanup.sqlitePathHint') }}</p>
    </div>
  </template>
</template>
