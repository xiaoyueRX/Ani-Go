<script setup lang="ts">
import {
  AlertTriangle,
  CheckCircle2,
  RefreshCw,
  ShieldAlert,
  Sparkles,
} from 'lucide-vue-next'
import type { BGMTokenStatus } from '../composables/useMediaSyncCleanup'

defineProps<{
  bgmStatus: BGMTokenStatus
  checkingBgm: boolean
  bgmBadgeTone: string
  bgmBadgeLabel: string
}>()

const emit = defineEmits<{
  (e: 'check-bgm'): void
}>()
</script>

<template>
  <div class="space-y-4">
    <!-- 顶部标题 + BGM Token 守护徽章 -->
    <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-4 border-b border-[var(--v2-border)] pb-4">
      <div class="flex items-start gap-3 min-w-0">
        <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
          <Sparkles :size="20" />
        </div>
        <div class="min-w-0 space-y-1">
          <div class="flex items-center gap-2 flex-wrap">
            <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.syncCleanup.title') }}</h3>
            <span
              class="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full text-[11px] font-semibold border"
              :class="bgmBadgeTone"
            >
              <CheckCircle2 v-if="bgmStatus.status === 'valid'" :size="12" />
              <AlertTriangle v-else-if="bgmStatus.status === 'expired'" :size="12" />
              <ShieldAlert v-else :size="12" />
              <span>{{ bgmBadgeLabel }}</span>
            </span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.syncCleanup.desc') }}</p>
          <p v-if="bgmStatus.message" class="text-[11px] text-[var(--v2-ink-subtle)] break-words">
            {{ bgmStatus.message }}
            <span v-if="bgmStatus.last_checked_at" class="font-mono ml-1.5 inline-block break-all">({{ bgmStatus.last_checked_at }})</span>
          </p>
        </div>
      </div>

      <button
        type="button"
        class="v2-btn v2-btn-sm w-full sm:w-auto justify-center shrink-0"
        :disabled="checkingBgm"
        @click="emit('check-bgm')"
      >
        <RefreshCw :size="13" :class="{ 'animate-spin': checkingBgm }" />
        <span class="truncate">{{ checkingBgm ? $t('settings.syncCleanup.checkingBgm') : $t('settings.syncCleanup.checkBgmNow') }}</span>
      </button>
    </div>

    <div v-if="bgmStatus.status === 'expired'" class="rounded-xl border border-amber-500/35 bg-amber-500/10 px-4 py-3 space-y-1.5 text-xs text-amber-300">
      <div class="font-bold flex items-center gap-2">
        <AlertTriangle :size="14" class="shrink-0" />
        <span>{{ $t('settings.syncCleanup.bgmGuideTitle') }}</span>
      </div>
      <p v-if="bgmStatus.auth_cooldown_remaining_sec && bgmStatus.auth_cooldown_remaining_sec > 0" data-testid="bgm-header-cooldown-hint" class="text-[11px] font-mono text-amber-200 break-words">
        {{ $t('settings.syncCleanup.bgmAuthCooldownActive', { sec: bgmStatus.auth_cooldown_remaining_sec, step: bgmStatus.auth_cooldown_step || 1 }) }}
      </p>
      <ol class="list-decimal list-inside space-y-1 text-[11px] opacity-90 pl-1">
        <li>{{ $t('settings.syncCleanup.bgmGuideStep1') }}</li>
        <li>{{ $t('settings.syncCleanup.bgmGuideStep2') }}</li>
        <li>{{ $t('settings.syncCleanup.bgmGuideStep3') }}</li>
      </ol>
    </div>
  </div>
</template>
