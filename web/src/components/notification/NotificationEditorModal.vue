<script setup lang="ts">
import { onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, CheckCircle2, Plus, QrCode, X, XCircle } from 'lucide-vue-next'

const props = defineProps<{ ctx: any }>()
const { t } = useI18n()
type ChannelType = 'qqbot' | 'webhook' | 'telegram' | 'wecom' | 'feishu' | 'bark'

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.ctx.editorOpen) {
    props.ctx.closeEditor()
  }
}

onMounted(() => {
  window.addEventListener?.('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener?.('keydown', handleKeydown)
})
</script>

<template>
    <!-- 新增 / 编辑渠道弹窗 -->
    <Teleport to="body">
      <div v-if="ctx.editorOpen" class="fixed inset-0 z-[130] flex items-center justify-center p-4">
        <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="ctx.closeEditor"></div>
        <div
          role="dialog"
          aria-modal="true"
          class="relative z-10 w-full max-w-xl max-h-[90vh] overflow-y-auto v2-panel border border-[var(--v2-border-strong)] p-5 sm:p-6 space-y-4 shadow-2xl"
        >
          <div class="flex items-center justify-between gap-3">
            <h3 class="text-base font-bold text-[var(--v2-ink)] min-w-0 truncate">
              {{ ctx.editingChannel ? t('notifyCenter.editChannel') : t('notifyCenter.addChannel') }}
            </h3>
            <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="ctx.closeEditor">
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
                class="input input-sm input-bordered w-full bg-[var(--v2-surface-2)]"
              />
            </div>

            <div class="space-y-1">
              <label class="text-xs font-semibold text-[var(--v2-ink)]">{{ t('notifyCenter.channelType') }}</label>
              <select
                :value="ctx.formType"
                class="select select-sm select-bordered w-full bg-[var(--v2-surface-2)]"
                @change="ctx.onChannelTypeChange(($event.target as HTMLSelectElement).value as ChannelType)"
              >
                <option v-for="ct in ctx.CHANNEL_TYPES" :key="ct" :value="ct">
                  {{ ctx.channelTypeLabel(ct) }}
                </option>
              </select>
            </div>
          </div>

          <!-- 渠道特定参数 -->
          <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3">
            <template v-if="ctx.formType === 'qqbot'">
              <div class="rounded-xl border border-sky-500/30 bg-sky-500/8 p-3.5 space-y-3">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="space-y-0.5">
                    <div class="text-xs font-bold text-[var(--v2-ink)] flex items-center gap-1.5">
                      <QrCode :size="14" class="text-sky-400" />
                      <span>{{ t('notifyCenter.qqBind.title') }}</span>
                    </div>
                    <p class="text-[11px] text-[var(--v2-ink-muted)]">
                      {{ t('notifyCenter.qqBind.hint') }}
                    </p>
                  </div>
                  <button
                    type="button"
                    class="v2-btn v2-btn-primary v2-btn-sm shrink-0"
                    :disabled="ctx.qqBindPhase === 'loading'"
                    @click="ctx.startQQBind"
                  >
                    <QrCode :size="13" />
                    <span>
                      {{
                        ctx.qqBindPhase === 'loading'
                          ? t('notifyCenter.qqBind.generating')
                          : (ctx.qqBindQrImage || ctx.qqBindPhase === 'expired' || ctx.qqBindPhase === 'error'
                            ? t('notifyCenter.qqBind.refreshQr')
                            : t('notifyCenter.qqBind.startBtn'))
                      }}
                    </span>
                  </button>
                </div>

                <div
                  v-if="ctx.qqBindQrImage && (ctx.qqBindPhase === 'waiting' || ctx.qqBindPhase === 'scanned')"
                  class="flex flex-col sm:flex-row items-center gap-4 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3"
                >
                  <img
                    :src="ctx.qqBindQrImage"
                    alt="QQ Bot QR Code"
                    class="w-40 h-40 rounded-lg bg-white p-1.5 shrink-0 shadow-sm"
                  />
                  <div class="space-y-1.5 text-center sm:text-left">
                    <div
                      class="inline-flex items-center gap-1.5 text-xs font-semibold px-2.5 py-1 rounded-full"
                      :class="ctx.qqBindPhase === 'scanned'
                        ? 'bg-emerald-500/15 text-emerald-400'
                        : 'bg-sky-500/15 text-sky-400'"
                    >
                      <span>
                        {{ ctx.qqBindPhase === 'scanned' ? t('notifyCenter.qqBind.scanned') : t('notifyCenter.qqBind.waiting') }}
                      </span>
                    </div>
                    <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">
                      {{ t('notifyCenter.qqBind.scanTip') }}
                    </p>
                  </div>
                </div>

                <div
                  v-else-if="ctx.qqBindPhase === 'bound'"
                  class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-400 px-3 py-2 text-xs flex items-center gap-2"
                >
                  <CheckCircle2 :size="14" class="shrink-0" />
                  <span>{{ ctx.qqBindMessage || t('notifyCenter.qqBind.boundSuccess') }}</span>
                </div>

                <div
                  v-else-if="ctx.qqBindPhase === 'expired' || ctx.qqBindPhase === 'error'"
                  class="rounded-lg border border-amber-500/30 bg-amber-500/10 text-amber-300 px-3 py-2 text-xs flex items-center gap-2"
                >
                  <XCircle :size="14" class="shrink-0" />
                  <span>{{ ctx.qqBindMessage }}</span>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.qqAppId') }}</label>
                  <input
                    v-model="ctx.formConfig.app_id"
                    type="text"
                    :placeholder="t('notifyCenter.fields.qqAppIdPlaceholder')"
                    class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                  />
                </div>
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.qqAppSecret') }}</label>
                  <input
                    v-model="ctx.formConfig.app_secret"
                    type="password"
                    :placeholder="ctx.hasStoredSecret('app_secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.qqAppSecretPlaceholder')"
                    class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                  />
                </div>
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.qqUserOpenId') }}</label>
                <input
                  v-model="ctx.formConfig.user_openid"
                  type="text"
                  :placeholder="t('notifyCenter.fields.qqUserOpenIdPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>

            <template v-else-if="ctx.formType === 'webhook'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.webhookUrl') }}</label>
                <input
                  v-model="ctx.formConfig.url"
                  type="url"
                  :placeholder="t('notifyCenter.fields.webhookUrlPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.webhookSecret') }}</label>
                <input
                  v-model="ctx.formConfig.secret"
                  type="password"
                  :placeholder="ctx.hasStoredSecret('secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.webhookSecretPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
                <label v-if="ctx.hasStoredSecret('secret')" class="flex items-center gap-2 text-[11px] text-[var(--v2-ink-muted)] pt-1 cursor-pointer">
                  <input v-model="ctx.formClearSecret" type="checkbox" class="checkbox checkbox-xs" />
                  <span>{{ t('notifyCenter.clearOptionalSecret') }}</span>
                </label>
              </div>
              <div class="space-y-2">
                <div class="flex items-center justify-between">
                  <span class="text-xs font-semibold">{{ t('notifyCenter.customHeaders') }}</span>
                  <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="ctx.addHeaderRow">
                    <Plus :size="12" />
                    <span>{{ t('notifyCenter.addHeader') }}</span>
                  </button>
                </div>
                <div v-for="(pair, idx) in ctx.formHeaders" :key="idx" class="flex items-center gap-2">
                  <input
                    v-model="pair.key"
                    type="text"
                    :placeholder="t('notifyCenter.headerKeyPlaceholder')"
                    class="input input-xs input-bordered flex-1 font-mono bg-[var(--v2-surface)]"
                  />
                  <input
                    v-model="pair.value"
                    type="text"
                    :placeholder="t('notifyCenter.headerValuePlaceholder')"
                    class="input input-xs input-bordered flex-1 font-mono bg-[var(--v2-surface)]"
                  />
                  <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-red-400" @click="ctx.removeHeaderRow(idx)">
                    <X :size="13" />
                  </button>
                </div>
              </div>
            </template>

            <template v-else-if="ctx.formType === 'telegram'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.tgBotToken') }}</label>
                <input
                  v-model="ctx.formConfig.bot_token"
                  type="password"
                  :placeholder="ctx.hasStoredSecret('bot_token') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.tgBotTokenPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.tgChatId') }}</label>
                <input
                  v-model="ctx.formConfig.chat_id"
                  type="text"
                  :placeholder="t('notifyCenter.fields.tgChatIdPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.tgApiBase') }}</label>
                <input
                  v-model="ctx.formConfig.api_base"
                  type="url"
                  :placeholder="t('notifyCenter.fields.tgApiBasePlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>

            <template v-else-if="ctx.formType === 'wecom'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.wecomWebhook') }}</label>
                <input
                  v-model="ctx.formConfig.webhook_url"
                  type="password"
                  :placeholder="ctx.hasStoredSecret('webhook_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.wecomWebhookPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>

            <template v-else-if="ctx.formType === 'feishu'">
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.feishuWebhook') }}</label>
                <input
                  v-model="ctx.formConfig.webhook_url"
                  type="password"
                  :placeholder="ctx.hasStoredSecret('webhook_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.feishuWebhookPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.feishuSecret') }}</label>
                <input
                  v-model="ctx.formConfig.secret"
                  type="password"
                  :placeholder="ctx.hasStoredSecret('secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.feishuSecretPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
                <label v-if="ctx.hasStoredSecret('secret')" class="flex items-center gap-2 text-[11px] text-[var(--v2-ink-muted)] pt-1 cursor-pointer">
                  <input v-model="ctx.formClearSecret" type="checkbox" class="checkbox checkbox-xs" />
                  <span>{{ t('notifyCenter.clearOptionalSecret') }}</span>
                </label>
              </div>
            </template>

            <template v-else>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkUrl') }}</label>
                <input
                  v-model="ctx.formConfig.push_url"
                  type="password"
                  :placeholder="ctx.hasStoredSecret('push_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.barkUrlPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkGroup') }}</label>
                  <input
                    v-model="ctx.formConfig.group"
                    type="text"
                    :placeholder="t('notifyCenter.fields.barkGroupPlaceholder')"
                    class="input input-sm input-bordered w-full text-xs bg-[var(--v2-surface)]"
                  />
                </div>
                <div class="space-y-1">
                  <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkSound') }}</label>
                  <input
                    v-model="ctx.formConfig.sound"
                    type="text"
                    :placeholder="t('notifyCenter.fields.barkSoundPlaceholder')"
                    class="input input-sm input-bordered w-full text-xs bg-[var(--v2-surface)]"
                  />
                </div>
              </div>
              <div class="space-y-1">
                <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkIcon') }}</label>
                <input
                  v-model="ctx.formConfig.icon"
                  type="url"
                  :placeholder="t('notifyCenter.fields.barkIconPlaceholder')"
                  class="input input-sm input-bordered w-full font-mono text-xs bg-[var(--v2-surface)]"
                />
              </div>
            </template>
          </div>

          <!-- 订阅事件白名单 -->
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
                  class="checkbox checkbox-xs checkbox-primary"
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
            <input v-model="ctx.formEnabled" type="checkbox" class="checkbox checkbox-xs checkbox-primary" />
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
