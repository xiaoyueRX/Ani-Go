<script setup lang="ts">
import { Eye, EyeOff } from 'lucide-vue-next'
import type { RelayConfigView } from './RemoteRelayPanel.vue'

defineProps<{
  form: RelayConfigView
  showRemoteQBPass: boolean
}>()

const emit = defineEmits<{
  (e: 'toggle-remote-qb-pass'): void
}>()
</script>

<template>
  <!-- 远程 qBittorrent 节点配置 -->
  <div class="v2-panel p-4 sm:p-6 space-y-4">
    <div>
      <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.remoteQbTitle') }}</h4>
      <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.remoteQbDesc') }}</p>
    </div>

    <div class="grid sm:grid-cols-2 gap-3.5">
      <div>
        <label for="relay-remote-qb-url" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbUrl') }}</label>
        <input
          id="relay-remote-qb-url"
          v-model="form.remote_qb_url"
          type="text"
          autocomplete="off"
          :aria-label="$t('settings.relay.remoteQbUrl')"
          placeholder="https://remote-qb.example.com:8080"
          class="v2-input font-mono text-xs"
        />
      </div>
      <div>
        <label for="relay-remote-qb-category" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbCategory') }}</label>
        <input
          id="relay-remote-qb-category"
          v-model="form.remote_qb_category"
          type="text"
          autocomplete="off"
          :aria-label="$t('settings.relay.remoteQbCategory')"
          placeholder="ani-go-relay"
          class="v2-input font-mono text-xs"
        />
      </div>
      <div>
        <label for="relay-remote-qb-user" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbUser') }}</label>
        <input
          id="relay-remote-qb-user"
          v-model="form.remote_qb_user"
          type="text"
          autocomplete="off"
          :aria-label="$t('settings.relay.remoteQbUser')"
          placeholder="admin"
          class="v2-input font-mono text-xs"
        />
      </div>
      <div>
        <div class="flex items-center justify-between mb-1">
          <label for="relay-remote-qb-pass" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.remoteQbPass') }}</label>
          <span v-if="form.remote_qb_pass_configured" class="text-[10px] text-emerald-400 font-medium">
            {{ $t('settings.relay.secretSavedHint') }}
          </span>
        </div>
        <div class="relative">
          <input
            id="relay-remote-qb-pass"
            v-model="form.remote_qb_pass"
            :type="showRemoteQBPass ? 'text' : 'password'"
            autocomplete="new-password"
            :aria-label="$t('settings.relay.remoteQbPass')"
            :placeholder="form.remote_qb_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
            class="v2-input font-mono text-xs pr-10"
          />
          <button
            type="button"
            :aria-label="$t('common.togglePasswordVisibility')"
            @click="emit('toggle-remote-qb-pass')"
            class="absolute right-1 top-1/2 -translate-y-1/2 min-w-8 min-h-8 flex items-center justify-center rounded text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
          >
            <EyeOff v-if="showRemoteQBPass" :size="14" />
            <Eye v-else :size="14" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
