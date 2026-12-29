<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ ctx: any }>()
const { t } = useI18n()
</script>

<template>
  <div class="space-y-1">
    <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkUrl') }}</label>
    <input
      v-model="ctx.formConfig.push_url"
      type="password"
      :placeholder="ctx.hasStoredSecret('push_url') ? t('notifyCenter.secretPlaceholderHint') : t('notifyCenter.fields.barkUrlPlaceholder')"
      class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]"
    />
  </div>
  <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
    <div class="space-y-1">
      <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkGroup') }}</label>
      <input
        v-model="ctx.formConfig.group"
        type="text"
        :placeholder="t('notifyCenter.fields.barkGroupPlaceholder')"
        class="v2-input v2-input-sm bg-[var(--v2-surface)]"
      />
    </div>
    <div class="space-y-1">
      <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkSound') }}</label>
      <input
        v-model="ctx.formConfig.sound"
        type="text"
        :placeholder="t('notifyCenter.fields.barkSoundPlaceholder')"
        class="v2-input v2-input-sm bg-[var(--v2-surface)]"
      />
    </div>
  </div>
  <div class="space-y-1">
    <label class="text-xs font-semibold">{{ t('notifyCenter.fields.barkIcon') }}</label>
    <input
      v-model="ctx.formConfig.icon"
      type="url"
      :placeholder="t('notifyCenter.fields.barkIconPlaceholder')"
      class="v2-input v2-input-sm font-mono bg-[var(--v2-surface)]"
    />
  </div>
</template>
