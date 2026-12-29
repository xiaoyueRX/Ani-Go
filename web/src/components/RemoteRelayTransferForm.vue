<script setup lang="ts">
import type { RelayConfigView } from './RemoteRelayPanel.vue'
import RemoteRelayNodeFields from './RemoteRelayNodeFields.vue'
import RemoteRelayTransferModeFields from './RemoteRelayTransferModeFields.vue'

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
    <div class="v2-panel p-4 sm:p-6 space-y-4">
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
          <input v-model="form.enabled" type="checkbox" :aria-label="$t('settings.relay.enabled')" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0" />
        </label>

        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div class="min-w-0">
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.dryRun') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.dryRunHint') }}</div>
          </div>
          <input v-model="form.dry_run" type="checkbox" :aria-label="$t('settings.relay.dryRun')" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-amber-500 cursor-pointer shrink-0" />
        </label>

        <label class="v2-panel-muted p-3.5 flex items-center justify-between gap-3 cursor-pointer">
          <div class="min-w-0">
            <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ $t('settings.relay.cleanupRemote') }}</div>
            <div class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.cleanupRemoteHint') }}</div>
          </div>
          <input v-model="form.cleanup_remote_after_verify" type="checkbox" :aria-label="$t('settings.relay.cleanupRemote')" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0" />
        </label>
      </div>

      <div class="grid sm:grid-cols-2 lg:grid-cols-4 gap-3.5">
        <div>
          <label for="relay-min-speed" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.minSpeedKbps') }}</label>
          <input id="relay-min-speed" v-model.number="form.min_speed_kbps" type="number" min="0" :aria-label="$t('settings.relay.minSpeedKbps')" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label for="relay-stall-minutes" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.stallMinutes') }}</label>
          <input id="relay-stall-minutes" v-model.number="form.stall_minutes" type="number" min="1" :aria-label="$t('settings.relay.stallMinutes')" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label for="relay-max-concurrent" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.maxConcurrent') }}</label>
          <input id="relay-max-concurrent" v-model.number="form.max_concurrent" type="number" min="1" max="20" :aria-label="$t('settings.relay.maxConcurrent')" class="v2-input font-mono text-xs" />
        </div>
        <div>
          <label for="relay-bandwidth-limit" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">{{ $t('settings.relay.bandwidthLimitKbps') }}</label>
          <input id="relay-bandwidth-limit" v-model.number="form.bandwidth_limit_kbps" type="number" min="0" :aria-label="$t('settings.relay.bandwidthLimitKbps')" class="v2-input font-mono text-xs" />
        </div>
      </div>
    </div>

    <RemoteRelayNodeFields
      :form="form"
      :show-remote-q-b-pass="showRemoteQBPass"
      @toggle-remote-qb-pass="emit('toggle-remote-qb-pass')"
    />

    <!-- 可插拔回传方式配置 -->
    <div class="v2-panel p-4 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.transferTitle') }}</h4>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.relay.transferDesc') }}</p>
        </div>
        <div class="w-full sm:w-56">
          <select id="relay-transfer-mode" v-model="form.transfer_mode" :aria-label="$t('settings.relay.transferTitle')" class="v2-input text-xs font-semibold">
            <option value="http_pull">{{ $t('settings.relay.modes.http_pull') }}</option>
            <option value="webdav">{{ $t('settings.relay.modes.webdav') }}</option>
            <option value="sftp_rsync">{{ $t('settings.relay.modes.sftp_rsync') }}</option>
          </select>
        </div>
      </div>

      <RemoteRelayTransferModeFields
        :form="form"
        :is-s-s-h-mode="isSSHMode"
        :show-transfer-pass="showTransferPass"
        @toggle-transfer-pass="emit('toggle-transfer-pass')"
      />
    </div>
  </div>
</template>
