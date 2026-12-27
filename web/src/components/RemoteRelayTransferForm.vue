<script setup lang="ts">
import { Eye, EyeOff } from 'lucide-vue-next'
import type { RelayConfigView } from './RemoteRelayPanel.vue'

defineProps<{
  form: RelayConfigView
  isSSHMode: boolean
  showRemoteQBPass: boolean
  showTransferPass: boolean
}>()

const emit = defineEmits<{
  (e: 'toggle-remote-qb-pass'): void
  (e: 'toggle-transfer-pass'): void
}>()
</script>

<template>
  <div class="space-y-5">
    <!-- 运行开关与触发阈值 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.policyTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.policyDesc') }}</p>
      </div>

      <div class="grid md:grid-cols-3 gap-3">
        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div class="min-w-0">
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.enabled') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.enabledHint') }}</div>
          </div>
          <input v-model="form.enabled" type="checkbox" class="toggle toggle-primary toggle-sm shrink-0" />
        </label>

        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div class="min-w-0">
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.dryRun') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.dryRunHint') }}</div>
          </div>
          <input v-model="form.dry_run" type="checkbox" class="toggle toggle-warning toggle-sm shrink-0" />
        </label>

        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div class="min-w-0">
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.cleanupRemote') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.cleanupRemoteHint') }}</div>
          </div>
          <input v-model="form.cleanup_remote_after_verify" type="checkbox" class="toggle toggle-primary toggle-sm shrink-0" />
        </label>
      </div>

      <div class="grid sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.minSpeedKbps') }}</label>
          <input v-model.number="form.min_speed_kbps" type="number" min="0" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.stallMinutes') }}</label>
          <input v-model.number="form.stall_minutes" type="number" min="1" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.maxConcurrent') }}</label>
          <input v-model.number="form.max_concurrent" type="number" min="1" max="20" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.bandwidthLimitKbps') }}</label>
          <input v-model.number="form.bandwidth_limit_kbps" type="number" min="0" class="v2-input font-mono text-xs" />
        </div>
      </div>
    </div>

    <!-- 远程 qBittorrent 节点配置 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.remoteQbTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.remoteQbDesc') }}</p>
      </div>

      <div class="grid sm:grid-cols-2 gap-3.5">
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbUrl') }}</label>
          <input
            v-model="form.remote_qb_url"
            type="text"
            autocomplete="off"
            placeholder="https://remote-qb.example.com:8080"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbCategory') }}</label>
          <input
            v-model="form.remote_qb_category"
            type="text"
            autocomplete="off"
            placeholder="ani-go-relay"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteQbUser') }}</label>
          <input
            v-model="form.remote_qb_user"
            type="text"
            autocomplete="off"
            placeholder="admin"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.remoteQbPass') }}</label>
            <span v-if="form.remote_qb_pass_configured" class="text-[10px] text-emerald-400 font-medium">
              {{ $t('settings.relay.secretSavedHint') }}
            </span>
          </div>
          <div class="relative">
            <input
              v-model="form.remote_qb_pass"
              :type="showRemoteQBPass ? 'text' : 'password'"
              autocomplete="new-password"
              :placeholder="form.remote_qb_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
              class="v2-input font-mono text-xs pr-9"
            />
            <button
              type="button"
              @click="emit('toggle-remote-qb-pass')"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
            >
              <EyeOff v-if="showRemoteQBPass" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 可插拔回传方式配置 -->
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.transferTitle') }}</h4>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.transferDesc') }}</p>
        </div>
        <div class="w-full sm:w-56">
          <select v-model="form.transfer_mode" class="v2-input text-xs font-semibold">
            <option value="http_pull">{{ $t('settings.relay.modes.http_pull') }}</option>
            <option value="webdav">{{ $t('settings.relay.modes.webdav') }}</option>
            <option value="sftp_rsync">{{ $t('settings.relay.modes.sftp_rsync') }}</option>
          </select>
        </div>
      </div>

      <!-- HTTP Pull / WebDAV 字段 -->
      <div v-if="!isSSHMode" class="grid sm:grid-cols-2 gap-3.5">
        <div class="sm:col-span-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferBaseUrl') }}</label>
          <input
            v-model="form.transfer_base_url"
            type="text"
            autocomplete="off"
            :placeholder="form.transfer_mode === 'webdav' ? 'https://dav.example.com/downloads' : 'https://files.example.com/downloads'"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferUser') }}</label>
          <input
            v-model="form.transfer_user"
            type="text"
            autocomplete="off"
            placeholder="relay-user"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.transferPass') }}</label>
            <span v-if="form.transfer_pass_configured" class="text-[10px] text-emerald-400 font-medium">
              {{ $t('settings.relay.secretSavedHint') }}
            </span>
          </div>
          <div class="relative">
            <input
              v-model="form.transfer_pass"
              :type="showTransferPass ? 'text' : 'password'"
              autocomplete="new-password"
              :placeholder="form.transfer_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
              class="v2-input font-mono text-xs pr-9"
            />
            <button
              type="button"
              @click="emit('toggle-transfer-pass')"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
            >
              <EyeOff v-if="showTransferPass" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
        </div>
        <div class="sm:col-span-2">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteDir') }}</label>
          <input
            v-model="form.remote_dir"
            type="text"
            autocomplete="off"
            placeholder="/downloads/relay"
            class="v2-input font-mono text-xs"
          />
        </div>
      </div>

      <!-- SFTP / Rsync over SSH 字段 -->
      <div v-else class="grid sm:grid-cols-2 gap-3.5">
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshHost') }}</label>
          <input
            v-model="form.ssh_host"
            type="text"
            autocomplete="off"
            placeholder="relay.example.com"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshPort') }}</label>
          <input v-model.number="form.ssh_port" type="number" min="1" max="65535" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.transferUser') }}</label>
          <input
            v-model="form.transfer_user"
            type="text"
            autocomplete="off"
            placeholder="relay"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.sshKeyPath') }}</label>
          <input
            v-model="form.ssh_key_path"
            type="text"
            autocomplete="off"
            placeholder="/root/.ssh/id_ed25519"
            class="v2-input font-mono text-xs"
          />
        </div>
        <div>
          <div class="flex items-center justify-between mb-1">
            <label class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.relay.transferPass') }}</label>
            <span v-if="form.transfer_pass_configured" class="text-[10px] text-emerald-400 font-medium">
              {{ $t('settings.relay.secretSavedHint') }}
            </span>
          </div>
          <div class="relative">
            <input
              v-model="form.transfer_pass"
              :type="showTransferPass ? 'text' : 'password'"
              autocomplete="new-password"
              :placeholder="form.transfer_pass_configured ? $t('settings.relay.secretKeepPlaceholder') : '••••••••'"
              class="v2-input font-mono text-xs pr-9"
            />
            <button
              type="button"
              @click="emit('toggle-transfer-pass')"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
            >
              <EyeOff v-if="showTransferPass" :size="14" />
              <Eye v-else :size="14" />
            </button>
          </div>
        </div>
        <div>
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.remoteDir') }}</label>
          <input
            v-model="form.remote_dir"
            type="text"
            autocomplete="off"
            placeholder="/downloads/relay"
            class="v2-input font-mono text-xs"
          />
        </div>
      </div>
    </div>
  </div>
</template>
