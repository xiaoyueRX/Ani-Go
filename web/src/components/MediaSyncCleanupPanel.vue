<script setup lang="ts">
import {
  AlertTriangle,
  CheckCircle2,
  RefreshCw,
  ShieldAlert,
  Sparkles,
} from 'lucide-vue-next'
import MediaSyncSection from './MediaSyncSection.vue'
import SeedCleanupSection from './SeedCleanupSection.vue'
import { useMediaSyncCleanup } from '../composables/useMediaSyncCleanup'

export type {
  MediaServerAdapterType,
  SeedCleanupMode,
  BGMTokenStatus,
  MediaSyncReport,
  MediaSyncConfigView,
  ConnectionTestResult,
  CleanupCandidate,
  SeedCleanupReport,
  SeedCleanupConfig,
} from '../composables/useMediaSyncCleanup'

const props = defineProps<{
  bgmRefreshTick?: number
}>()

const {
  loading,
  hasLoaded,
  panelError,
  bgmError,
  syncError,
  cleanupError,
  bgmStatus,
  checkingBgm,
  bgmBadgeTone,
  bgmBadgeLabel,
  syncForm,
  savingSync,
  testingMedia,
  runningSync,
  connectionTestResult,
  lastSyncReport,
  mediaUrlPlaceholder,
  cleanupForm,
  savingCleanup,
  previewingCleanup,
  executingCleanup,
  showExecuteConfirm,
  showCandidateList,
  lastCleanupReport,
  formatBytes,
  loadAll,
  fetchBgmStatus,
  fetchSyncConfig,
  fetchCleanupConfig,
  checkBgmToken,
  saveSyncConfig,
  testMediaConnection,
  runMediaSync,
  saveCleanupConfig,
  previewSeedCleanup,
  executeSeedCleanup,
  handleExecuteConfirmKeydown,
} = useMediaSyncCleanup(() => props.bgmRefreshTick)

defineExpose({
  loading,
  panelError,
  bgmError,
  syncError,
  cleanupError,
  bgmStatus,
  bgmBadgeLabel,
  syncForm,
  cleanupForm,
  connectionTestResult,
  lastSyncReport,
  lastCleanupReport,
  showExecuteConfirm,
  showCandidateList,
  loadAll,
  fetchBgmStatus,
  fetchSyncConfig,
  fetchCleanupConfig,
  checkBgmToken,
  saveSyncConfig,
  testMediaConnection,
  runMediaSync,
  saveCleanupConfig,
  previewSeedCleanup,
  executeSeedCleanup,
  handleExecuteConfirmKeydown,
})
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-6">
    <!-- 顶部标题 + BGM Token 守护徽章 -->
    <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-4 border-b border-[var(--v2-border)] pb-4">
      <div class="flex items-start gap-3 min-w-0">
        <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
          <Sparkles :size="20" />
        </div>
        <div class="min-w-0 space-y-1">
          <div class="flex items-center gap-2 flex-wrap">
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.syncCleanup.title') }}</h3>
            <span
              class="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-semibold border"
              :class="bgmBadgeTone"
            >
              <CheckCircle2 v-if="bgmStatus.status === 'valid'" :size="12" />
              <AlertTriangle v-else-if="bgmStatus.status === 'expired'" :size="12" />
              <ShieldAlert v-else :size="12" />
              <span>{{ bgmBadgeLabel }}</span>
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.syncCleanup.desc') }}</p>
          <p v-if="bgmStatus.message" class="text-[11px] text-[var(--v2-ink-subtle)] break-words">
            {{ bgmStatus.message }}
            <span v-if="bgmStatus.last_checked_at" class="font-mono ml-1.5">({{ bgmStatus.last_checked_at }})</span>
          </p>
        </div>
      </div>

      <button
        type="button"
        class="v2-btn v2-btn-sm w-full sm:w-auto justify-center shrink-0"
        :disabled="checkingBgm"
        @click="checkBgmToken"
      >
        <RefreshCw :size="13" :class="{ 'animate-spin': checkingBgm }" />
        <span class="truncate">{{ checkingBgm ? $t('settings.syncCleanup.checkingBgm') : $t('settings.syncCleanup.checkBgmNow') }}</span>
      </button>
    </div>

    <div v-if="bgmStatus.status === 'expired'" class="rounded-xl border border-amber-500/35 bg-amber-500/10 px-4 py-3 space-y-1.5 text-xs text-amber-300">
      <div class="font-bold flex items-center gap-2">
        <AlertTriangle :size="14" class="shrink-0" />
        <span>{{ $t('settings.syncCleanup.bgmGuideTitle') }}</span>
      </div>
      <ol class="list-decimal list-inside space-y-1 text-[11px] opacity-90 pl-1">
        <li>{{ $t('settings.syncCleanup.bgmGuideStep1') }}</li>
        <li>{{ $t('settings.syncCleanup.bgmGuideStep2') }}</li>
        <li>{{ $t('settings.syncCleanup.bgmGuideStep3') }}</li>
      </ol>
    </div>

    <div v-if="panelError" class="rounded-xl border border-red-500/35 bg-red-500/10 px-3.5 py-2.5 text-xs text-red-400 flex flex-wrap items-center justify-between gap-2">
      <span class="min-w-0 break-words">{{ panelError }}</span>
      <button
        type="button"
        data-testid="media-sync-retry"
        class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
        :disabled="loading"
        @click="loadAll"
      >
        <RefreshCw :size="12" :class="{ 'animate-spin': loading }" />
        <span>{{ $t('settings.syncCleanup.retry') }}</span>
      </button>
    </div>

    <div
      v-if="loading && !hasLoaded"
      data-testid="media-sync-skeleton"
      class="grid grid-cols-1 md:grid-cols-2 gap-3"
    >
      <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-2.5 animate-pulse">
        <div class="h-4 w-32 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-3 w-full rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-8 w-full rounded bg-[var(--v2-surface-2)]"></div>
      </div>
    </div>

    <!-- 区块一：媒体服务器双向同步适配器（热切换） -->
    <MediaSyncSection
      :sync-form="syncForm"
      :media-url-placeholder="mediaUrlPlaceholder"
      :sync-error="syncError"
      :saving-sync="savingSync"
      :testing-media="testingMedia"
      :running-sync="runningSync"
      :connection-test-result="connectionTestResult"
      :last-sync-report="lastSyncReport"
      @save="saveSyncConfig"
      @test="testMediaConnection"
      @run="runMediaSync"
      @retry="fetchSyncConfig"
    />

    <div class="border-t border-[var(--v2-border)]"></div>

    <!-- 区块二：看完/入库超期自动清旧种（含安全路径防线与 Dry-Run 预演） -->
    <SeedCleanupSection
      :cleanup-form="cleanupForm"
      :cleanup-error="cleanupError"
      :saving-cleanup="savingCleanup"
      :previewing-cleanup="previewingCleanup"
      :executing-cleanup="executingCleanup"
      :show-execute-confirm="showExecuteConfirm"
      :show-candidate-list="showCandidateList"
      :last-cleanup-report="lastCleanupReport"
      :format-bytes="formatBytes"
      @save="saveCleanupConfig"
      @preview="previewSeedCleanup"
      @execute="executeSeedCleanup"
      @retry="fetchCleanupConfig"
      @update:show-execute-confirm="showExecuteConfirm = $event"
      @update:show-candidate-list="showCandidateList = $event"
    >
      <template #empty>
        <div class="rounded-lg border border-dashed border-[var(--v2-border)] px-3 py-2.5 text-center text-[11px] text-[var(--v2-ink-muted)]">
          {{ $t('settings.syncCleanup.cleanupEmpty') }}
        </div>
      </template>
    </SeedCleanupSection>
  </div>
</template>
