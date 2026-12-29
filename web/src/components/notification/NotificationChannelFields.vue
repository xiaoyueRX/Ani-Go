<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import NotificationQQBindCard from './NotificationQQBindCard.vue'
import NotificationWebhookFields from './NotificationWebhookFields.vue'
import NotificationBarkFields from './NotificationBarkFields.vue'

defineProps<{ ctx: any }>()
const { t } = useI18n()
</script>

<template>
  <div class="rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface-2)]/50 p-4 space-y-3">
    <template v-if="ctx.formType === 'qqbot'">
      <NotificationQQBindCard :ctx="ctx" />
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div class="space-y-1">
          <label for="notify-qq-app-id" class="text-xs font-semibold">{{ t('notifyCenter.fields.qqAppId') }}</label>
          <input id="notify-qq-app-id" v-model="ctx.formConfig.app_id" type="text" :aria-label="t('notifyCenter.fields.qqAppId')" :placeholder="t('notifyCenter.fields.qqAppIdPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
        </div>
        <div class="space-y-1">
          <label for="notify-qq-app-secret" class="text-xs font-semibold">{{ t('notifyCenter.fields.qqAppSecret') }}</label>
          <input id="notify-qq-app-secret" v-model="ctx.formConfig.app_secret" type="password" :aria-label="t('notifyCenter.fields.qqAppSecret')" :placeholder="ctx.hasStoredSecret('app_secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.qqAppSecretPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
        </div>
      </div>
      <div class="space-y-1">
        <label for="notify-qq-user-openid" class="text-xs font-semibold">{{ t('notifyCenter.fields.qqUserOpenId') }}</label>
        <input id="notify-qq-user-openid" v-model="ctx.formConfig.user_openid" type="text" :aria-label="t('notifyCenter.fields.qqUserOpenId')" :placeholder="t('notifyCenter.fields.qqUserOpenIdPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
      </div>
    </template>

    <NotificationWebhookFields v-else-if="ctx.formType === 'webhook'" :ctx="ctx" />

    <template v-else-if="ctx.formType === 'telegram'">
      <div class="space-y-1">
        <label for="notify-tg-bot-token" class="text-xs font-semibold">{{ t('notifyCenter.fields.tgBotToken') }}</label>
        <input id="notify-tg-bot-token" v-model="ctx.formConfig.bot_token" type="password" :aria-label="t('notifyCenter.fields.tgBotToken')" :placeholder="ctx.hasStoredSecret('bot_token') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.tgBotTokenPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
      </div>
      <div class="space-y-1">
        <label for="notify-tg-chat-id" class="text-xs font-semibold">{{ t('notifyCenter.fields.tgChatId') }}</label>
        <input id="notify-tg-chat-id" v-model="ctx.formConfig.chat_id" type="text" :aria-label="t('notifyCenter.fields.tgChatId')" :placeholder="t('notifyCenter.fields.tgChatIdPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
      </div>
      <div class="space-y-1">
        <label for="notify-tg-api-base" class="text-xs font-semibold">{{ t('notifyCenter.fields.tgApiBase') }}</label>
        <input id="notify-tg-api-base" v-model="ctx.formConfig.api_base" type="url" :aria-label="t('notifyCenter.fields.tgApiBase')" :placeholder="t('notifyCenter.fields.tgApiBasePlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
      </div>
    </template>

    <template v-else-if="ctx.formType === 'wecom'">
      <div class="space-y-1">
        <label for="notify-wecom-webhook" class="text-xs font-semibold">{{ t('notifyCenter.fields.wecomWebhook') }}</label>
        <input id="notify-wecom-webhook" v-model="ctx.formConfig.webhook_url" type="password" :aria-label="t('notifyCenter.fields.wecomWebhook')" :placeholder="ctx.hasStoredSecret('webhook_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.wecomWebhookPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
      </div>
    </template>

    <template v-else-if="ctx.formType === 'feishu'">
      <div class="space-y-1">
        <label for="notify-feishu-webhook" class="text-xs font-semibold">{{ t('notifyCenter.fields.feishuWebhook') }}</label>
        <input id="notify-feishu-webhook" v-model="ctx.formConfig.webhook_url" type="password" :aria-label="t('notifyCenter.fields.feishuWebhook')" :placeholder="ctx.hasStoredSecret('webhook_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.feishuWebhookPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
      </div>
      <div class="space-y-1">
        <label for="notify-feishu-secret" class="text-xs font-semibold">{{ t('notifyCenter.fields.feishuSecret') }}</label>
        <input id="notify-feishu-secret" v-model="ctx.formConfig.secret" type="password" :aria-label="t('notifyCenter.fields.feishuSecret')" :placeholder="ctx.hasStoredSecret('secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.feishuSecretPlaceholder')" class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]" />
        <label v-if="ctx.hasStoredSecret('secret')" class="flex items-center gap-2 text-[11px] text-[var(--v2-ink-muted)] pt-1 cursor-pointer">
          <input v-model="ctx.formClearSecret" type="checkbox" :aria-label="t('notifyCenter.clearOptionalSecret')" class="w-3.5 h-3.5 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer shrink-0" />
          <span>{{ t('notifyCenter.clearOptionalSecret') }}</span>
        </label>
      </div>
    </template>

    <NotificationBarkFields v-else :ctx="ctx" />
  </div>
</template>
