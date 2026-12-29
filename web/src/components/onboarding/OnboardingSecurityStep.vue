<script setup lang="ts">
import { Check, ShieldCheck } from "lucide-vue-next"

defineProps<{
  isDefaultPassword: boolean
  newPassword: string
  confirmPassword: string
  keepDefaultPassword: boolean
}>()

const emit = defineEmits<{
  (e: "update:newPassword", value: string): void
  (e: "update:confirmPassword", value: string): void
  (e: "update:keepDefaultPassword", value: boolean): void
}>()
</script>

<template>
  <div class="space-y-5 animate-in fade-in duration-200">
    <div class="flex items-start gap-4">
      <div class="w-12 h-12 rounded-2xl bg-amber-500/12 text-amber-400 flex items-center justify-center shrink-0">
        <ShieldCheck :size="24" />
      </div>
      <div class="space-y-1">
        <h3 class="text-base font-black text-[var(--v2-ink)]">{{ $t("wizard.security.title") }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed font-medium">{{ $t("wizard.security.desc") }}</p>
      </div>
    </div>
    <div v-if="isDefaultPassword" class="space-y-4 pt-2">
      <div class="space-y-1.5">
        <label for="onboarding-new-pass" class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t("wizard.security.newPass") }}</label>
        <input
          id="onboarding-new-pass"
          :value="newPassword"
          type="password"
          :aria-label="$t('wizard.security.newPass')"
          :placeholder="$t('wizard.security.newPassPlaceholder')"
          class="v2-input w-full rounded-2xl font-bold bg-[var(--v2-surface-2)]/50 focus:bg-[var(--v2-surface)]"
          :disabled="keepDefaultPassword"
          @input="emit('update:newPassword', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <div class="space-y-1.5">
        <label for="onboarding-confirm-pass" class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t("wizard.security.confirmPass") }}</label>
        <input
          id="onboarding-confirm-pass"
          :value="confirmPassword"
          type="password"
          :aria-label="$t('wizard.security.confirmPass')"
          :placeholder="$t('wizard.security.confirmPassPlaceholder')"
          class="v2-input w-full rounded-2xl font-bold bg-[var(--v2-surface-2)]/50 focus:bg-[var(--v2-surface)]"
          :disabled="keepDefaultPassword"
          @input="emit('update:confirmPassword', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <label class="flex items-center gap-2.5 cursor-pointer pt-1">
        <input
          type="checkbox"
          :checked="keepDefaultPassword"
          :aria-label="$t('wizard.security.keepDefault')"
          class="w-4 h-4 rounded border border-[var(--v2-border)] accent-amber-500 cursor-pointer shrink-0"
          @change="emit('update:keepDefaultPassword', ($event.target as HTMLInputElement).checked)"
        />
        <span class="text-xs font-bold text-[var(--v2-ink-muted)]">{{ $t("wizard.security.keepDefault") }}</span>
      </label>
    </div>
    <div v-else class="p-4 rounded-2xl bg-emerald-500/12 text-emerald-400 text-xs font-bold flex items-center gap-2">
      <Check :size="16" /><span>{{ $t("wizardP5.customPasswordReady") }}</span>
    </div>
  </div>
</template>
