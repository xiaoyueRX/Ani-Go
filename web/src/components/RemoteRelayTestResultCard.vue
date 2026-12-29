<script setup lang="ts">
import type { RelayScanReport, RelayTestResult } from '../composables/useRemoteRelay'
import { formatSpeed } from '../utils/remoteRelayFormat'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Server,
  Wifi,
  WifiOff,
  X,
} from 'lucide-vue-next'

defineProps<{
  testResult: RelayTestResult | null
  scanReport: RelayScanReport | null
}>()

const emit = defineEmits<{
  (e: 'clear-test'): void
  (e: 'clear-scan'): void
}>()
</script>

<template>
  <div v-if="testResult" class="v2-panel-muted p-4 space-y-2.5">
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-2 text-xs font-semibold min-w-0" :class="testResult.success ? 'text-emerald-400' : 'text-amber-400'">
        <CheckCircle2 v-if="testResult.success" :size="15" class="shrink-0" />
        <AlertTriangle v-else :size="15" class="shrink-0" />
        <span class="truncate">{{ testResult.message }}</span>
      </div>
      <button type="button" class="text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] shrink-0" :aria-label="$t('common.close')" @click="emit('clear-test')">
        <X :size="13" />
      </button>
    </div>
    <div class="grid sm:grid-cols-2 gap-2.5 text-xs">
      <div class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3 space-y-1 min-w-0">
        <div class="flex items-center justify-between gap-2">
          <span class="font-semibold text-[var(--v2-ink)] flex items-center gap-1.5 min-w-0 truncate">
            <Server :size="13" class="shrink-0" />
            <span class="truncate">{{ $t('settings.relay.remoteQbCheck') }}</span>
          </span>
          <span class="font-mono text-[11px] shrink-0" :class="testResult.remote_qb.ok ? 'text-emerald-400' : 'text-red-400'">
            {{ testResult.remote_qb.ok ? `${testResult.remote_qb.version || 'OK'} (${testResult.remote_qb.latency_ms}ms)` : $t('settings.relay.failedTag') }}
          </span>
        </div>
        <p v-if="testResult.remote_qb.error" class="text-[11px] text-red-400 break-all">{{ testResult.remote_qb.error }}</p>
      </div>
      <div class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3 space-y-1 min-w-0">
        <div class="flex items-center justify-between gap-2">
          <span class="font-semibold text-[var(--v2-ink)] flex items-center gap-1.5 min-w-0 truncate">
            <Wifi v-if="testResult.transfer.ok" :size="13" class="text-emerald-400 shrink-0" />
            <WifiOff v-else :size="13" class="text-red-400 shrink-0" />
            <span class="truncate">{{ $t('settings.relay.transferCheck') }} ({{ testResult.transfer.mode }})</span>
          </span>
          <span class="font-mono text-[11px] shrink-0" :class="testResult.transfer.ok ? 'text-emerald-400' : 'text-red-400'">
            {{ testResult.transfer.ok ? `OK (${testResult.transfer.latency_ms}ms)` : $t('settings.relay.failedTag') }}
          </span>
        </div>
        <p v-if="testResult.transfer.error" class="text-[11px] text-red-400 break-all">{{ testResult.transfer.error }}</p>
      </div>
    </div>
  </div>

  <div v-if="scanReport" class="v2-panel-muted p-4 space-y-2.5 text-xs">
    <div class="flex items-center justify-between gap-2">
      <div class="font-semibold text-[var(--v2-ink)] flex items-center gap-2 min-w-0">
        <Activity :size="14" class="text-[var(--v2-accent)] shrink-0" />
        <span class="truncate">{{ scanReport.message }}</span>
        <span v-if="scanReport.dry_run" class="v2-pill text-[10px] text-amber-400 border-amber-500/35 shrink-0">Dry-Run</span>
      </div>
      <button type="button" class="text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] shrink-0" :aria-label="$t('common.close')" @click="emit('clear-scan')">
        <X :size="13" />
      </button>
    </div>
    <div v-if="scanReport.eligible.length > 0" class="space-y-1.5">
      <div
        v-for="cand in scanReport.eligible"
        :key="cand.hash"
        class="rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] px-3 py-2 flex flex-col sm:flex-row sm:items-center justify-between gap-1.5"
      >
        <div class="min-w-0">
          <div class="font-medium text-[var(--v2-ink)] truncate">{{ cand.name }}</div>
          <div class="text-[11px] text-[var(--v2-ink-muted)] truncate">{{ cand.reason }}</div>
        </div>
        <div class="font-mono text-[11px] text-[var(--v2-ink-muted)] shrink-0">
          {{ formatSpeed(cand.speed_down_bps) }} · {{ Math.round(cand.progress * 100) }}%
        </div>
      </div>
    </div>
    <div v-if="scanReport.errors && scanReport.errors.length > 0" class="text-red-400 space-y-0.5 break-all">
      <div v-for="(errMsg, idx) in scanReport.errors" :key="idx">• {{ errMsg }}</div>
    </div>
  </div>
</template>
