<script setup lang="ts">
import { Eye, EyeOff } from 'lucide-vue-next'
import type { RelayConfigView } from './RemoteRelayPanel.vue'

defineProps<{
  form: RelayConfigView
  isSSHMode: boolean
  showTransferPass: boolean
}>()

const emit = defineEmits<{
  (e: 'toggle-transfer-pass'): void
}>()
</script>

<template>
  <!-- HTTP Pull / WebDAV fields -->
  <div v-if="!isSSHMode" class="grid sm:grid-cols-2 gap-3.5">
    <div class="sm:col-span-2">
      <label for="relay-transfer-base-url" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferBaseUrl') }}</label>
      <input
        id="relay-transfer-base-url"
        v-model="form.transfer_base_url"
        type="text"
        autocomplete="off"
        :placeholder="form.transfer_mode === 'webdav' ? 'https://dav.example.com/downloads' : 'https://files.example.com/downloads'"
        class="v2-input font-mono text-xs"
      />
    </div>
    <div>
      <label for="relay-http-user" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferUser') }}</label>
      <input
        id="relay-http-user"
        v-model="form.transfer_user"
        type="text"
        autocomplete="off"
        placeholder="relay-user"
        class="v2-input font-mono text-xs"
      />
    </div>
    <div>
      <div class="flex items-center justify-between mb-1">
        <label for="relay-http-pass" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.transferPass') }}</label>
        <span v-if="form.transfer_pass_configured" class="text-[10px] text-emerald-400 font-medium">
          {{ $t('settings.relay.secretSavedHint') }}
        </span>
      </div>
      <div class="relative">
        <input
          id="relay-http-pass"
          v-model="form.transfer_pass"
          :type="showTransferPass ? 'text' : 'password'"
          autocomplete="new-password"
          :placeholder="form.transfer_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
          class="v2-input font-mono text-xs pr-10"
        />
        <button
          type="button"
          :aria-label="$t('settings.syncCleanup.toggleTokenVisibility')" @click="emit('toggle-transfer-pass')"
          class="absolute right-1 top-1/2 -translate-y-1/2 min-w-8 min-h-8 flex items-center justify-center rounded text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
        >
          <EyeOff v-if="showTransferPass" :size="14" />
          <Eye v-else :size="14" />
        </button>
      </div>
    </div>
    <div class="sm:col-span-2">
      <label for="relay-http-remote-dir" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteDir') }}</label>
      <input
        id="relay-http-remote-dir"
        v-model="form.remote_dir"
        type="text"
        autocomplete="off"
        placeholder="/downloads/relay"
        class="v2-input font-mono text-xs"
      />
    </div>
  </div>

  <!-- SFTP / Rsync over SSH fields -->
  <div v-else class="grid sm:grid-cols-2 gap-3.5">
    <div>
      <label for="relay-ssh-host" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshHost') }}</label>
      <input
        id="relay-ssh-host"
        v-model="form.ssh_host"
        type="text"
        autocomplete="off"
        placeholder="relay.example.com"
        class="v2-input font-mono text-xs"
      />
    </div>
    <div>
      <label for="relay-ssh-port" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshPort') }}</label>
      <input id="relay-ssh-port" v-model.number="form.ssh_port" type="number" min="1" max="65535" class="v2-input font-mono text-xs" />
    </div>
    <div>
      <label for="relay-ssh-user" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferUser') }}</label>
      <input
        id="relay-ssh-user"
        v-model="form.transfer_user"
        type="text"
        autocomplete="off"
        placeholder="relay"
        class="v2-input font-mono text-xs"
      />
    </div>
    <div>
      <label for="relay-ssh-key-path" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshKeyPath') }}</label>
      <input
        id="relay-ssh-key-path"
        v-model="form.ssh_key_path"
        type="text"
        autocomplete="off"
        placeholder="/root/.ssh/id_ed25519"
        class="v2-input font-mono text-xs"
      />
    </div>
    <div>
      <div class="flex items-center justify-between mb-1">
        <label for="relay-ssh-pass" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.transferPass') }}</label>
        <span v-if="form.transfer_pass_configured" class="text-[10px] text-emerald-400 font-medium">
          {{ $t('settings.relay.secretSavedHint') }}
        </span>
      </div>
      <div class="relative">
        <input
          id="relay-ssh-pass"
          v-model="form.transfer_pass"
          :type="showTransferPass ? 'text' : 'password'"
          autocomplete="new-password"
          :placeholder="form.transfer_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
          class="v2-input font-mono text-xs pr-10"
        />
        <button
          type="button"
          :aria-label="$t('settings.syncCleanup.toggleTokenVisibility')" @click="emit('toggle-transfer-pass')"
          class="absolute right-1 top-1/2 -translate-y-1/2 min-w-8 min-h-8 flex items-center justify-center rounded text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
        >
          <EyeOff v-if="showTransferPass" :size="14" />
          <Eye v-else :size="14" />
        </button>
      </div>
    </div>
    <div>
      <label for="relay-ssh-remote-dir" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteDir') }}</label>
      <input
        id="relay-ssh-remote-dir"
        v-model="form.remote_dir"
        type="text"
        autocomplete="off"
        placeholder="/downloads/relay"
        class="v2-input font-mono text-xs"
      />
    </div>
  </div>
</template>
