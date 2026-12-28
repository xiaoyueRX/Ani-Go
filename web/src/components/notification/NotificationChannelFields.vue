<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Plus, X } from 'lucide-vue-next'
import NotificationQQBindCard from './NotificationQQBindCard.vue'

defineProps<{ ctx: any }>()
const { t } = useI18n()
</script>

<template>
  <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3">
    <template v-if="ctx.formType === 'qqbot'">
      <NotificationQQBindCard :ctx="ctx" />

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
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs font-semibold">{{ t('notifyCenter.customHeaders') }}</span>
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm shrink-0" @click="ctx.addHeaderRow">
            <Plus :size="12" />
            <span>{{ t('notifyCenter.addHeader') }}</span>
          </button>
        </div>
        <div v-for="(pair, idx) in ctx.formHeaders" :key="idx" class="flex flex-col sm:flex-row sm:items-center gap-2">
          <input
            v-model="pair.key"
            type="text"
            :placeholder="t('notifyCenter.headerKeyPlaceholder')"
            class="input input-xs input-bordered w-full sm:flex-1 min-w-0 font-mono bg-[var(--v2-surface)]"
          />
          <input
            v-model="pair.value"
            type="text"
            :placeholder="t('notifyCenter.headerValuePlaceholder')"
            class="input input-xs input-bordered w-full sm:flex-1 min-w-0 font-mono bg-[var(--v2-surface)]"
          />
          <button
            type="button"
            class="v2-btn v2-btn-ghost v2-btn-sm text-red-400 self-end sm:self-auto shrink-0"
            :aria-label="t('common.close')"
            @click="ctx.removeHeaderRow(idx)"
          >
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
</template>
