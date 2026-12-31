<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { TriangleAlert, X } from 'lucide-vue-next'

defineProps<{
  showDefaultPasswordAlert: boolean
  showBgmTokenExpiredAlert: boolean
  cooldownRemainingSec?: number
  authCooldownStep?: number
}>()

const emit = defineEmits<{
  (e: 'dismiss-default-password'): void
  (e: 'dismiss-bgm-token'): void
}>()

const { t } = useI18n()
</script>

<template>
  <!-- 默认密码安全横幅 -->
  <div v-if="showDefaultPasswordAlert" class="bg-amber-500/10 border-b border-amber-500/25 py-2 pl-[calc(1rem+env(safe-area-inset-left,0px))] pr-[calc(1rem+env(safe-area-inset-right,0px))] text-amber-400 text-xs font-medium">
    <div class="max-w-[1440px] mx-auto flex items-center justify-between gap-3">
      <div class="flex items-center gap-2 min-w-0">
        <TriangleAlert :size="15" class="shrink-0" />
        <span class="truncate">{{ t('nav.defaultPwdAlert') }}</span>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <router-link to="/settings?tab=account" class="px-2.5 py-1 rounded-md bg-amber-500/20 hover:bg-amber-500/30 text-amber-300 text-xs font-semibold transition-colors whitespace-nowrap">
          {{ t('nav.defaultPwdAction') }}
        </router-link>
        <button type="button" @click="emit('dismiss-default-password')" class="p-1 rounded-md hover:bg-amber-500/20 opacity-75 hover:opacity-100" :aria-label="t('nav.bgmExpired.dismiss')">
          <X :size="14" />
        </button>
      </div>
    </div>
  </div>

  <!-- Bangumi Token 失效引导横幅 -->
  <div v-if="showBgmTokenExpiredAlert" class="bg-red-500/10 border-b border-red-500/25 px-4 py-2 text-red-400 text-xs font-medium">
    <div class="max-w-[1440px] mx-auto flex items-center justify-between gap-3">
      <div class="flex items-center gap-2 min-w-0">
        <TriangleAlert :size="15" class="shrink-0" />
        <span class="truncate" data-testid="bgm-expired-banner-text">{{ cooldownRemainingSec && cooldownRemainingSec > 0 ? t('settings.syncCleanup.bgmAuthCooldownActive', { sec: cooldownRemainingSec, step: authCooldownStep || 1 }) : t('nav.bgmExpired.message') }}</span>
      </div>
      <div class="flex items-center gap-2 shrink-0">
        <router-link to="/settings?tab=bangumi" class="px-2.5 py-1 rounded-md bg-red-500/20 hover:bg-red-500/30 text-red-300 text-xs font-semibold transition-colors whitespace-nowrap">
          {{ t('nav.bgmExpired.action') }}
        </router-link>
        <button type="button" @click="emit('dismiss-bgm-token')" class="p-1 rounded-md hover:bg-red-500/20 opacity-75 hover:opacity-100" :aria-label="t('nav.bgmExpired.dismiss')">
          <X :size="14" />
        </button>
      </div>
    </div>
  </div>
</template>
