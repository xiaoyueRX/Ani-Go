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
      <div class="w-12 h-12 rounded-2xl bg-warning/10 text-warning flex items-center justify-center shrink-0">
        <ShieldCheck :size="24" />
      </div>
      <div class="space-y-1">
        <h3 class="text-base font-black text-base-content">{{ $t("wizard.security.title") }}</h3>
        <p class="text-xs text-base-content/60 leading-relaxed font-medium">{{ $t("wizard.security.desc") }}</p>
      </div>
    </div>
    <div v-if="isDefaultPassword" class="space-y-4 pt-2">
      <div class="space-y-1.5">
        <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.security.newPass") }}</label>
        <input
          :value="newPassword"
          type="password"
          :placeholder="$t('wizard.security.newPassPlaceholder')"
          class="input input-bordered w-full rounded-2xl font-bold bg-base-200/50 focus:bg-base-100"
          :disabled="keepDefaultPassword"
          @input="emit('update:newPassword', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <div class="space-y-1.5">
        <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.security.confirmPass") }}</label>
        <input
          :value="confirmPassword"
          type="password"
          :placeholder="$t('wizard.security.confirmPassPlaceholder')"
          class="input input-bordered w-full rounded-2xl font-bold bg-base-200/50 focus:bg-base-100"
          :disabled="keepDefaultPassword"
          @input="emit('update:confirmPassword', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <label class="flex items-center gap-2.5 cursor-pointer pt-1">
        <input
          type="checkbox"
          :checked="keepDefaultPassword"
          class="checkbox checkbox-warning checkbox-sm rounded-lg"
          @change="emit('update:keepDefaultPassword', ($event.target as HTMLInputElement).checked)"
        />
        <span class="text-xs font-bold text-base-content/60">{{ $t("wizard.security.keepDefault") }}</span>
      </label>
    </div>
    <div v-else class="p-4 rounded-2xl bg-success/10 text-success text-xs font-bold flex items-center gap-2">
      <Check :size="16" /><span>{{ $t("wizardP5.customPasswordReady") }}</span>
    </div>
  </div>
</template>
