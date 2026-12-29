<script setup lang="ts">
import { Rss, Sparkles } from 'lucide-vue-next'
import type { DownloaderType } from '../../utils/setupDownloader'

defineProps<{
  step: 3 | 4
  mikanRssUrl: string
  bgmUserToken: string
  tvBasePath: string
  dlType: DownloaderType
}>()

const emit = defineEmits<{
  (e: 'update:mikanRssUrl', value: string): void
  (e: 'update:bgmUserToken', value: string): void
}>()
</script>

<template>
  <div v-if="step === 3" class="space-y-6 animate-in fade-in duration-200">
    <div class="flex items-start gap-4">
      <div class="w-12 h-12 rounded-2xl bg-[var(--v2-accent)]/10 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
        <Rss :size="24" />
      </div>
      <div class="space-y-1">
        <h3 class="text-base font-black text-[var(--v2-ink)]">{{ $t('wizard.source.title') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed font-medium">{{ $t('wizard.source.desc') }}</p>
      </div>
    </div>

    <div class="space-y-4">
      <div class="space-y-1.5">
        <div class="flex items-center justify-between">
          <label for="onboarding-mikan-rss" class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t('wizard.source.mikanTokenLabel') }}</label>
          <a href="https://mikanani.me" target="_blank" class="text-[10px] text-[var(--v2-accent)] hover:underline font-bold">{{ $t('wizardP5.mikanLoginLink') }}</a>
        </div>
        <input
          id="onboarding-mikan-rss"
          :value="mikanRssUrl"
          type="text"
          :placeholder="$t('wizard.source.mikanPlaceholder')"
          class="v2-input w-full rounded-2xl font-mono text-xs font-bold bg-[var(--v2-surface-2)]/50"
          @input="emit('update:mikanRssUrl', ($event.target as HTMLInputElement).value)"
        />
        <p class="text-[10px] text-[var(--v2-ink-subtle)] leading-relaxed">{{ $t('wizard.source.mikanTip') }}</p>
      </div>

      <div class="space-y-1.5 pt-2 border-t border-[var(--v2-border)]">
        <div class="flex items-center justify-between">
          <label for="onboarding-bgm-token" class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t('wizard.source.bgmTokenLabel') }}</label>
          <a href="https://bgm.tv/dev/app" target="_blank" class="text-[10px] text-[var(--v2-accent)] hover:underline font-bold">{{ $t('wizardP5.bgmApplyLink') }}</a>
        </div>
        <input
          id="onboarding-bgm-token"
          :value="bgmUserToken"
          type="text"
          :placeholder="$t('wizard.source.bgmPlaceholder')"
          class="v2-input w-full rounded-2xl font-mono text-xs font-bold bg-[var(--v2-surface-2)]/50"
          @input="emit('update:bgmUserToken', ($event.target as HTMLInputElement).value)"
        />
        <p class="text-[10px] text-[var(--v2-ink-subtle)] leading-relaxed">{{ $t('wizard.source.bgmTip') }}</p>
      </div>
    </div>
  </div>

  <div v-else class="space-y-6 animate-in fade-in duration-200">
    <div class="text-center py-3 space-y-2">
      <div class="w-14 h-14 rounded-2xl bg-[var(--v2-accent)] text-[var(--v2-accent-ink)] flex items-center justify-center mx-auto shadow-lg">
        <Sparkles :size="28" />
      </div>
      <h3 class="text-xl font-bold text-[var(--v2-ink)] pt-2">{{ $t('wizard.ready.title') }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto leading-relaxed">{{ $t('wizard.ready.desc') }}</p>
    </div>

    <div class="v2-panel-muted p-4 sm:p-5 space-y-2.5">
      <h4 class="text-xs font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)] mb-2">{{ $t('wizard.ready.summaryTitle') }}</h4>
      <div class="flex items-center justify-between gap-2 text-xs font-semibold">
        <span class="text-[var(--v2-ink-muted)] shrink-0">{{ $t('wizardP5.summaryMediaDir') }}</span>
        <span class="font-mono text-[var(--v2-accent)] truncate">{{ tvBasePath }}</span>
      </div>
      <div class="flex items-center justify-between text-xs font-semibold">
        <span class="text-[var(--v2-ink-muted)]">{{ $t('wizardP5.summaryDownloader') }}</span>
        <span class="v2-pill font-mono uppercase text-[10px]">{{ dlType }}</span>
      </div>
      <div class="flex items-center justify-between text-xs font-semibold">
        <span class="text-[var(--v2-ink-muted)]">{{ $t('wizardP5.summaryMikan') }}</span>
        <span :class="mikanRssUrl ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'">{{ mikanRssUrl ? $t('wizard.ready.configured') : $t('wizard.ready.unconfigured') }}</span>
      </div>
      <div class="flex items-center justify-between text-xs font-semibold">
        <span class="text-[var(--v2-ink-muted)]">{{ $t('wizardP5.summaryBgm') }}</span>
        <span :class="bgmUserToken ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'">{{ bgmUserToken ? $t('wizard.ready.configured') : $t('wizard.ready.unconfigured') }}</span>
      </div>
    </div>
  </div>
</template>
