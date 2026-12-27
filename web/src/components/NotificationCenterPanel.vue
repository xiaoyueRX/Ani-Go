<script setup lang="ts">
import { onBeforeUnmount, onMounted, onUnmounted } from 'vue'
import NotificationEditorModal from './notification/NotificationEditorModal.vue'
import {
  BellRing,
  Check,
  CheckCircle2,
  Clock,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  ShieldAlert,
  Trash2,
  XCircle,
} from 'lucide-vue-next'
import {
  useNotificationCenter,
  type ChannelType,
  type NotificationChannelItem,
  type NotificationEventMeta,
  type NotificationTestResult,
} from '../composables/useNotificationCenter'

export type {
  ChannelType,
  NotificationChannelItem,
  NotificationEventMeta,
  NotificationTestResult,
}

const {
  t,
  loading,
  loadError,
  channels,
  eventTypes,
  cooldownSeconds,
  savingCooldown,
  togglingIds,
  testingId,
  testFeedback,
  editorOpen,
  savingChannel,
  formError,
  editingChannel,
  formName,
  formType,
  formEnabled,
  formEvents,
  formConfig,
  formHeaders,
  formClearSecret,
  qqBindPhase,
  qqBindQrImage,
  qqBindQrUrl,
  qqBindMessage,
  enabledCount,
  editorCtx,
  stopQQBindPolling,
  startQQBind,
  eventLabel,
  channelTypeLabel,
  hasStoredSecret,
  loadAll,
  saveCooldown,
  openCreateModal,
  openEditModal,
  onChannelTypeChange,
  closeEditor,
  toggleEventInForm,
  selectEventPreset,
  addHeaderRow,
  removeHeaderRow,
  buildConfigPayload,
  submitChannel,
  toggleChannel,
  testChannel,
  removeChannel,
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
  loading,
  loadError,
  channels,
  eventTypes,
  cooldownSeconds,
  savingCooldown,
  togglingIds,
  testingId,
  testFeedback,
  editorOpen,
  savingChannel,
  formError,
  editingChannel,
  formName,
  formType,
  formEnabled,
  formEvents,
  formConfig,
  formHeaders,
  formClearSecret,
  qqBindPhase,
  qqBindQrImage,
  qqBindQrUrl,
  qqBindMessage,
  enabledCount,
  stopQQBindPolling,
  startQQBind,
  eventLabel,
  channelTypeLabel,
  hasStoredSecret,
  loadAll,
  saveCooldown,
  openCreateModal,
  openEditModal,
  onChannelTypeChange,
  closeEditor,
  toggleEventInForm,
  selectEventPreset,
  addHeaderRow,
  removeHeaderRow,
  buildConfigPayload,
  submitChannel,
  toggleChannel,
  testChannel,
  removeChannel,
})
</script>

<template>
  <div class="space-y-5">
    <!-- 顶部概览与故障冷却去重窗口热配置 -->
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

      <!-- 静默故障冷却去重窗口设置 -->
      <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60 p-4 flex flex-col md:flex-row md:items-center justify-between gap-4">
        <div class="space-y-1 min-w-0">
          <div class="text-xs font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
            <Clock :size="14" class="text-[var(--v2-accent)] shrink-0" />
            <span>{{ t('notifyCenter.cooldownTitle') }}</span>
          </div>
          <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">{{ t('notifyCenter.cooldownDesc') }}</p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="flex flex-col">
            <label class="text-[10px] text-[var(--v2-ink-subtle)] mb-0.5">{{ t('notifyCenter.cooldownLabel') }}</label>
            <input
              v-model.number="cooldownSeconds"
              type="number"
              min="0"
              max="604800"
              step="60"
              class="input input-sm input-bordered w-28 font-mono text-xs bg-[var(--v2-surface)]"
            />
          </div>
          <button
            type="button"
            class="v2-btn v2-btn-primary v2-btn-sm self-end"
            :disabled="savingCooldown"
            @click="saveCooldown"
          >
            <Check :size="13" />
            <span>{{ t('notifyCenter.saveCooldown') }}</span>
          </button>
        </div>
      </div>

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

    <!-- 渠道卡片列表 -->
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
        <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-2.5 animate-pulse">
          <div class="h-4 w-36 rounded bg-[var(--v2-surface-2)]"></div>
          <div class="h-3 w-64 max-w-full rounded bg-[var(--v2-surface-2)]"></div>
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
        <div
          v-for="ch in channels"
          :key="ch.id"
          class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3 transition-colors"
        >
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div class="flex items-center gap-3 min-w-0">
              <button
                type="button"
                role="switch"
                :aria-checked="ch.enabled"
                :disabled="Boolean(togglingIds[ch.id])"
                class="relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors"
                :class="ch.enabled ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-border-strong)]'"
                @click="toggleChannel(ch)"
              >
                <span
                  class="inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform"
                  :class="ch.enabled ? 'translate-x-4.5' : 'translate-x-0.5'"
                />
              </button>
              <div class="min-w-0">
                <div class="flex items-center gap-2 flex-wrap">
                  <span class="text-sm font-bold text-[var(--v2-ink)] truncate">{{ ch.name }}</span>
                  <span class="v2-pill font-mono text-[10px]">{{ channelTypeLabel(ch.type) }}</span>
                  <span
                    class="text-[10px] font-semibold px-2 py-0.5 rounded-full"
                    :class="ch.enabled ? 'bg-emerald-500/15 text-emerald-400' : 'bg-zinc-500/15 text-zinc-400'"
                  >
                    {{ ch.enabled ? t('notifyCenter.enabled') : t('notifyCenter.disabled') }}
                  </span>
                </div>
                <div v-if="ch.endpoint_hint" class="text-[11px] font-mono text-[var(--v2-ink-subtle)] mt-0.5 truncate">
                  {{ ch.endpoint_hint }}
                </div>
              </div>
            </div>

            <div class="flex items-center gap-1.5 shrink-0 flex-wrap">
              <button
                type="button"
                class="v2-btn v2-btn-sm"
                :disabled="testingId !== null"
                @click="testChannel(ch)"
              >
                <Send :size="12" />
                <span>{{ testingId === ch.id ? t('notifyCenter.testing') : t('notifyCenter.testPush') }}</span>
              </button>
              <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="openEditModal(ch)">
                <Pencil :size="12" />
                <span>{{ t('notifyCenter.edit') }}</span>
              </button>
              <button
                type="button"
                class="v2-btn v2-btn-ghost v2-btn-sm text-red-400 hover:bg-red-500/10"
                @click="removeChannel(ch)"
              >
                <Trash2 :size="12" />
                <span>{{ t('notifyCenter.delete') }}</span>
              </button>
            </div>
          </div>

          <!-- 订阅事件白名单徽章 -->
          <div class="flex items-center gap-1.5 flex-wrap">
            <span
              v-for="ev in ch.events"
              :key="ev"
              class="text-[11px] px-2 py-0.5 rounded-md border"
              :class="ev.startsWith('fault.')
                ? 'border-amber-500/30 bg-amber-500/10 text-amber-300'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface)] text-[var(--v2-ink-muted)]'"
            >
              {{ eventLabel(ev) }}
            </span>
          </div>

          <!-- 最近一次测试推送结果 -->
          <div
            v-if="testFeedback[ch.id]"
            class="rounded-lg px-3 py-2 text-xs flex items-center gap-2 border"
            :class="testFeedback[ch.id].success
              ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-400'
              : 'border-red-500/30 bg-red-500/10 text-red-400'"
          >
            <CheckCircle2 v-if="testFeedback[ch.id].success" :size="14" class="shrink-0" />
            <XCircle v-else :size="14" class="shrink-0" />
            <span class="truncate">
              {{ testFeedback[ch.id].success
                ? `${t('notifyCenter.testOk')} (${testFeedback[ch.id].latency_ms}ms)`
                : `${t('notifyCenter.testFail')}: ${testFeedback[ch.id].error}` }}
            </span>
          </div>
        </div>
      </div>
    </div>

    <NotificationEditorModal :ctx="editorCtx" />
  </div>
</template>
