<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Plus, X } from 'lucide-vue-next'

defineProps<{ ctx: any }>()
const { t } = useI18n()
</script>

<template>
  <div class="space-y-1">
    <label class="text-xs font-semibold">{{ t('notifyCenter.fields.webhookUrl') }}</label>
    <input
      v-model="ctx.formConfig.url"
      type="url"
      :placeholder="t('notifyCenter.fields.webhookUrlPlaceholder')"
      class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]"
    />
  </div>
  <div class="space-y-1">
    <label class="text-xs font-semibold">{{ t('notifyCenter.fields.webhookSecret') }}</label>
    <input
      v-model="ctx.formConfig.secret"
      type="password"
      :placeholder="ctx.hasStoredSecret('secret') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.webhookSecretPlaceholder')"
      class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]"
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
        class="v2-input v2-input-sm w-full sm:flex-1 min-w-0 font-mono bg-[var(--v2-surface)]"
      />
      <input
        v-model="pair.value"
        type="text"
        :placeholder="t('notifyCenter.headerValuePlaceholder')"
        class="v2-input v2-input-sm w-full sm:flex-1 min-w-0 font-mono bg-[var(--v2-surface)]"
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
