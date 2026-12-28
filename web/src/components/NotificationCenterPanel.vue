<script setup lang="ts">
import { onBeforeUnmount, onMounted, onUnmounted } from 'vue'
import NotificationEditorModal from './notification/NotificationEditorModal.vue'
import NotificationCooldownCard from './notification/NotificationCooldownCard.vue'
import NotificationChannelCard from './notification/NotificationChannelCard.vue'
import { BellRing, Plus, RefreshCw, ShieldAlert } from 'lucide-vue-next'
import {
  useNotificationCenter,
  type ChannelType,
  type NotificationChannelItem,
  type NotificationEventMeta,
  type NotificationTestResult,
} from '../composables/useNotificationCenter'

export type { ChannelType, NotificationChannelItem, NotificationEventMeta, NotificationTestResult }

const {
  t, loading, loadError, channels, eventTypes, cooldownSeconds, savingCooldown,
  togglingIds, testingId, testFeedback, editorOpen, savingChannel, formError,
  editingChannel, formName, formType, formEnabled, formEvents, formConfig,
  formHeaders, formClearSecret, qqBindPhase, qqBindQrImage, qqBindQrUrl,
  qqBindMessage, enabledCount, editorCtx, stopQQBindPolling, startQQBind,
  eventLabel, channelTypeLabel, hasStoredSecret, loadAll, saveCooldown,
  openCreateModal, openEditModal, onChannelTypeChange, closeEditor,
  toggleEventInForm, selectEventPreset, addHeaderRow, removeHeaderRow,
  buildConfigPayload, submitChannel, toggleChannel, testChannel, removeChannel,
  handleEditorEscape,
} = useNotificationCenter()

onMounted(() => {
  void loadAll()
  window.addEventListener?.('keydown', handleEditorEscape)
})

onBeforeUnmount(() => {
  window.removeEventListener?.('keydown', handleEditorEscape)
})

onUnmounted(() => {
  stopQQBindPolling(true)
})

defineExpose({
  loading, loadError, channels, eventTypes, cooldownSeconds, savingCooldown,
  togglingIds, testingId, testFeedback, editorOpen, savingChannel, formError,
  editingChannel, formName, formType, formEnabled, formEvents, formConfig,
  formHeaders, formClearSecret, qqBindPhase, qqBindQrImage, qqBindQrUrl,
  qqBindMessage, enabledCount, stopQQBindPolling, startQQBind, eventLabel,
  channelTypeLabel, hasStoredSecret, loadAll, saveCooldown, openCreateModal,
  openEditModal, onChannelTypeChange, closeEditor, toggleEventInForm,
  selectEventPreset, addHeaderRow, removeHeaderRow, buildConfigPayload,
  submitChannel, toggleChannel, testChannel, removeChannel,
})
</script>

<template>
  <div class="space-y-5">
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-start gap-3">
          <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
            <BellRing :size="19" />
          </div>
          <div>
            <h3 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2 flex-wrap">
              <span>{{ t('notifyCenter.title') }}</span>
              <span class="v2-pill text-[10px] text-emerald-400 border-emerald-500/30 bg-emerald-500/10">
                {{ t('notifyCenter.hotReloadBadge') }}
              </span>
              <span class="v2-pill font-mono text-[10px]">
                {{ enabledCount }}/{{ channels.length }}
              </span>
            </h3>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('notifyCenter.subtitle') }}</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2 shrink-0">
          <button type="button" class="v2-btn v2-btn-sm" :disabled="loading" @click="loadAll">
            <RefreshCw :size="13" :class="{ 'animate-spin': loading }" />
            <span>{{ t('notifyCenter.drawer.refresh') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="openCreateModal">
            <Plus :size="14" />
            <span>{{ t('notifyCenter.addChannel') }}</span>
          </button>
        </div>
      </div>

      <NotificationCooldownCard
        v-model="cooldownSeconds"
        :saving="savingCooldown"
        @save="saveCooldown"
      />

      <div v-if="loadError" class="rounded-xl border border-red-500/30 bg-red-500/10 text-red-400 px-3.5 py-2.5 text-xs flex flex-wrap items-center justify-between gap-2">
        <span class="min-w-0">{{ loadError }}</span>
        <button
          type="button"
          data-testid="notify-center-retry"
          class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
          :disabled="loading"
          @click="loadAll"
        >
          <RefreshCw :size="12" :class="{ 'animate-spin': loading }" />
          <span>{{ t('notifyCenter.drawer.refresh') }}</span>
        </button>
      </div>
    </div>

    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div>
        <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('notifyCenter.channelsTitle') }}</h4>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('notifyCenter.channelsSubtitle') }}</p>
      </div>

      <div
        v-if="loading && channels.length === 0"
        data-testid="notify-center-skeleton"
        class="space-y-3"
      >
        <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-3 animate-pulse">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="space-y-2 min-w-0">
              <div class="h-4 w-36 rounded bg-[var(--v2-surface-2)]"></div>
              <div class="h-3 w-64 max-w-full rounded bg-[var(--v2-surface-2)]"></div>
            </div>
            <div class="flex items-center gap-1.5 shrink-0">
              <div class="h-7 w-16 rounded-lg bg-[var(--v2-surface-2)]"></div>
              <div class="h-7 w-14 rounded-lg bg-[var(--v2-surface-2)]"></div>
              <div class="h-7 w-14 rounded-lg bg-[var(--v2-surface-2)]"></div>
            </div>
          </div>
          <div class="flex items-center gap-1.5">
            <div class="h-5 w-20 rounded-md bg-[var(--v2-surface-2)]"></div>
            <div class="h-5 w-24 rounded-md bg-[var(--v2-surface-2)]"></div>
          </div>
        </div>
      </div>

      <div
        v-else-if="channels.length === 0"
        class="rounded-xl border border-dashed border-[var(--v2-border-strong)] p-8 text-center space-y-3"
      >
        <div class="w-11 h-11 mx-auto rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center">
          <ShieldAlert :size="20" />
        </div>
        <div class="space-y-1">
          <p class="text-sm font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.emptyChannels') }}</p>
          <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto">{{ t('notifyCenter.emptyChannelsDesc') }}</p>
        </div>
        <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" @click="openCreateModal">
          <Plus :size="14" />
          <span>{{ t('notifyCenter.addChannel') }}</span>
        </button>
      </div>

      <div v-else class="space-y-3">
        <NotificationChannelCard
          v-for="ch in channels"
          :key="ch.id"
          :channel="ch"
          :toggling="Boolean(togglingIds[ch.id])"
          :testing-id="testingId"
          :feedback="testFeedback[ch.id]"
          :channel-type-label="channelTypeLabel"
          :event-label="eventLabel"
          @toggle="toggleChannel"
          @test="testChannel"
          @edit="openEditModal"
          @remove="removeChannel"
        />
      </div>
    </div>

    <NotificationEditorModal :ctx="editorCtx" />
  </div>
</template>
