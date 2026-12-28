<script setup lang="ts">
import { RefreshCw } from 'lucide-vue-next'
import MediaSyncBgmHeader from './MediaSyncBgmHeader.vue'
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

const props = defineProps<{ bgmRefreshTick?: number }>()

const {
  loading, hasLoaded, panelError, bgmError, syncError, cleanupError,
  bgmStatus, checkingBgm, bgmBadgeTone, bgmBadgeLabel,
  syncForm, savingSync, testingMedia, runningSync, connectionTestResult, lastSyncReport, mediaUrlPlaceholder,
  cleanupForm, savingCleanup, previewingCleanup, executingCleanup, showExecuteConfirm, showCandidateList, lastCleanupReport,
  formatBytes, loadAll, fetchBgmStatus, fetchSyncConfig, fetchCleanupConfig, checkBgmToken,
  saveSyncConfig, testMediaConnection, runMediaSync, saveCleanupConfig, previewSeedCleanup, executeSeedCleanup, handleExecuteConfirmKeydown,
} = useMediaSyncCleanup(() => props.bgmRefreshTick)

defineExpose({
  loading, panelError, bgmError, syncError, cleanupError, bgmStatus, bgmBadgeLabel,
  syncForm, cleanupForm, connectionTestResult, lastSyncReport, lastCleanupReport,
  showExecuteConfirm, showCandidateList, loadAll, fetchBgmStatus, fetchSyncConfig, fetchCleanupConfig,
  checkBgmToken, saveSyncConfig, testMediaConnection, runMediaSync, saveCleanupConfig,
  previewSeedCleanup, executeSeedCleanup, handleExecuteConfirmKeydown,
})
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-6">
    <MediaSyncBgmHeader
      :bgm-status="bgmStatus"
      :checking-bgm="checkingBgm"
      :bgm-badge-tone="bgmBadgeTone"
      :bgm-badge-label="bgmBadgeLabel"
      @check-bgm="checkBgmToken"
    />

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
