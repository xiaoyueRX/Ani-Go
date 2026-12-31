<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, X } from 'lucide-vue-next'
import { useFocusTrap } from '../../composables/useFocusTrap'
import NotificationChannelFields from './NotificationChannelFields.vue'

const props = defineProps<{ ctx: any }>()
const { t } = useI18n()
type ChannelType = 'qqbot' | 'webhook' | 'telegram' | 'wecom' | 'feishu' | 'bark'

const dialogRef = ref<HTMLElement | null>(null)
const { deactivate } = useFocusTrap(dialogRef, {
  active: () => Boolean(props.ctx.editorOpen),
  onEscape: () => {
    if (!props.ctx.savingChannel) {
      props.ctx.closeEditor()
    }
  },
})

onBeforeUnmount(() => {
  deactivate()
})
</script>

<template>
  <Teleport to="body">
    <div v-if="ctx.editorOpen" class="fixed inset-0 z-[130] flex items-center justify-center p-4">
      <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="ctx.closeEditor"></div>
      <div
        ref="dialogRef"
        role="dialog"
        aria-modal="true"
        tabindex="-1"
        class="relative z-10 w-full max-w-xl max-h-[90dvh] overflow-y-auto overscroll-contain v2-panel border border-[var(--v2-border-strong)] p-5 sm:p-6 space-y-4 shadow-2xl"
      >
        <div class="flex items-center justify-between gap-3">
          <h3 class="text-base font-bold text-[var(--v2-ink)] min-w-0 truncate">
            {{ ctx.editingChannel ? t('notifyCenter.editChannel') : t('notifyCenter.addChannel') }}
          </h3>
          <button
            type="button"
            class="v2-btn v2-btn-ghost v2-btn-sm shrink-0"
            :aria-label="t('common.close')"
            @click="ctx.closeEditor"
          >
            <X :size="16" />
          </button>
        </div>

        <div v-if="ctx.formError" class="rounded-lg border border-red-500/30 bg-red-500/10 text-red-400 px-3 py-2 text-xs">
          {{ ctx.formError }}
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="space-y-1">
            <label class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.channelName') }}</label>
            <input
              v-model="ctx.formName"
              type="text"
              :placeholder="t('notifyCenter.channelNamePlaceholder')"
              class="v2-input v2-input-sm"
            />
          </div>

          <div class="space-y-1">
            <label class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.channelType') }}</label>
            <select
              :value="ctx.formType"
              class="v2-select-sm w-full bg-[var(--v2-surface-2)]"
              @change="ctx.onChannelTypeChange(($event.target as HTMLSelectElement).value as ChannelType)"
            >
              <option v-for="ct in ctx.CHANNEL_TYPES" :key="ct" :value="ct">
                {{ ctx.channelTypeLabel(ct) }}
              </option>
            </select>
          </div>
        </div>

        <NotificationChannelFields :ctx="ctx" />

        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.subscribedEvents') }}</div>
              <div class="text-[11px] text-[var(--v2-ink-muted)]">{{ t('notifyCenter.subscribedEventsHint') }}</div>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="ctx.selectEventPreset('all')">{{ t('notifyCenter.selectAll') }}</button>
              <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="ctx.selectEventPreset('faults')">{{ t('notifyCenter.selectFaults') }}</button>
              <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="ctx.selectEventPreset('media')">{{ t('notifyCenter.selectMedia') }}</button>
              <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-[11px]" @click="ctx.selectEventPreset('clear')">{{ t('notifyCenter.clearAll') }}</button>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <label
              v-for="ev in ctx.eventTypes"
              :key="ev.type"
              class="flex items-center gap-2.5 p-2.5 rounded-lg border cursor-pointer transition-colors"
              :class="ctx.formEvents.includes(ev.type)
                ? 'border-[var(--v2-accent)]/50 bg-[var(--v2-accent)]/8'
                : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/40'"
            >
              <input
                type="checkbox"
                class="w-3.5 h-3.5 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0"
                :checked="ctx.formEvents.includes(ev.type)"
                @change="ctx.toggleEventInForm(ev.type)"
              />
              <div class="min-w-0">
                <div class="text-xs font-medium text-[var(--v2-ink)] truncate">{{ ctx.eventLabel(ev.type) }}</div>
                <div class="text-[10px] font-mono text-[var(--v2-ink-subtle)] truncate">{{ ev.type }}</div>
              </div>
            </label>
          </div>
        </div>

        <label class="flex items-center gap-2 text-xs font-medium text-[var(--v2-ink)] cursor-pointer">
          <input v-model="ctx.formEnabled" type="checkbox" class="w-3.5 h-3.5 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer" />
          <span>{{ t('notifyCenter.enableNow') }}</span>
        </label>

        <div class="flex flex-wrap items-center justify-end gap-2 pt-2 border-t border-[var(--v2-border)]">
          <button type="button" class="v2-btn v2-btn-ghost" @click="ctx.closeEditor">{{ t('notifyCenter.cancel') }}</button>
          <button type="button" class="v2-btn v2-btn-primary" :disabled="ctx.savingChannel" @click="ctx.submitChannel">
            <Check :size="14" />
            <span>{{ t('notifyCenter.save') }}</span>
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
