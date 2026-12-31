<script setup lang="ts">
import { ref } from "vue"
import { useOnboardingWizard } from "../composables/useOnboardingWizard"
import { useFocusTrap } from "../composables/useFocusTrap"
import OnboardingSecurityStep from "./onboarding/OnboardingSecurityStep.vue"
import OnboardingStorageStep from "./onboarding/OnboardingStorageStep.vue"
import OnboardingDownloaderStep from "./onboarding/OnboardingDownloaderStep.vue"
import OnboardingSourceSummaryStep from "./onboarding/OnboardingSourceSummaryStep.vue"
import { Sparkles, ChevronRight, ChevronLeft, RefreshCw } from "lucide-vue-next"

const modalRef = ref<HTMLElement | null>(null)
const {
  show,
  currentStep,
  saving,
  loadingInit,
  initError,
  initEmpty,
  errorMsg,
  steps,
  isDefaultPassword,
  keepDefaultPassword,
  newPassword,
  confirmPassword,
  tvBasePath,
  movieBasePath,
  useHardLink,
  dlType,
  downloader,
  dlTesting,
  dlTestResult,
  mikanRssUrl,
  bgmUserToken,
  testDownloader,
  loadInitialSetup,
  skipWizard,
  nextStep,
  prevStep,
  finishSetup,
} = useOnboardingWizard()

useFocusTrap(modalRef, {
  active: () => show.value,
  onEscape: () => { if (!saving.value) skipWizard() },
})
</script>

<template>
  <div v-if="show" class="fixed inset-0 z-[120] flex items-center justify-center p-3 sm:p-6">
    <button type="button" class="absolute inset-0 w-full h-full border-0 bg-black/75 backdrop-blur-md transition-opacity cursor-default" :aria-label="$t('wizard.skipBtn')" @click="skipWizard"></button>
    <div ref="modalRef" role="dialog" aria-modal="true" aria-labelledby="onboarding-modal-title" class="relative w-full max-w-2xl v2-panel shadow-2xl overflow-hidden flex flex-col max-h-[92dvh] animate-in fade-in zoom-in duration-300">
      <div class="px-6 sm:px-8 pt-6 pb-4 border-b border-[var(--v2-border)] bg-[var(--v2-surface-2)]/70">
        <div class="flex items-center justify-between mb-4">
          <div class="flex items-center gap-3">
            <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)] text-[var(--v2-accent-ink)] flex items-center justify-center shadow-sm"><Sparkles :size="20" /></div>
            <div>
              <h2 id="onboarding-modal-title" class="text-lg font-bold tracking-tight text-[var(--v2-ink)]">{{ $t("wizard.title") }}</h2>
              <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t("wizard.subtitle") }}</p>
            </div>
          </div>
          <button type="button" @click="skipWizard" class="v2-btn v2-btn-ghost v2-btn-sm">{{ $t("wizard.skipBtn") }}</button>
        </div>
        <div class="flex items-center justify-between gap-1.5 sm:gap-2 mt-3">
          <button type="button" v-for="(st, idx) in steps" :key="st" class="flex-1 flex flex-col items-center gap-1.5 bg-transparent border-0 p-0 disabled:cursor-default cursor-pointer" :disabled="idx > currentStep" :aria-current="idx === currentStep ? 'step' : undefined" :aria-label="$t(`wizard.steps.${st}`)" @click="idx <= currentStep ? currentStep = idx : null">
            <span class="w-full h-1.5 rounded-full transition-all duration-300" :class="idx <= currentStep ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-surface-3)]'"></span>
            <span class="text-[10px] font-semibold uppercase tracking-wider transition-colors hidden sm:inline" :class="idx === currentStep ? 'text-[var(--v2-accent)]' : (idx < currentStep ? 'text-[var(--v2-ink-muted)]' : 'text-[var(--v2-ink-subtle)]')">{{ $t(`wizard.steps.${st}`) }}</span>
          </button>
        </div>
      </div>

      <div class="p-6 sm:p-8 overflow-y-auto overscroll-contain flex-1 space-y-5">
        <div v-if="loadingInit" data-testid="wizard-loading" class="p-3 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink-muted)] text-xs font-medium flex items-center gap-2 animate-pulse">
          <RefreshCw :size="14" class="animate-spin" /><span>{{ $t("wizard.loadingState") }}</span>
        </div>
        <div v-if="initError" data-testid="wizard-init-error" class="p-3 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 text-xs font-medium flex items-center justify-between gap-3">
          <span>{{ initError }}</span>
          <button type="button" data-testid="wizard-retry-btn" class="v2-btn v2-btn-sm v2-btn-ghost shrink-0" @click="loadInitialSetup">{{ $t("wizard.retryBtn") }}</button>
        </div>
        <div v-else-if="initEmpty" data-testid="wizard-empty" class="p-3 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink-muted)] text-xs font-medium">
          <span>{{ $t("wizard.emptyState") }}</span>
        </div>
        <div v-if="errorMsg" class="p-3 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 text-xs font-medium"><span>{{ errorMsg }}</span></div>

        <OnboardingSecurityStep
          v-if="currentStep === 0"
          :is-default-password="isDefaultPassword"
          v-model:new-password="newPassword"
          v-model:confirm-password="confirmPassword"
          v-model:keep-default-password="keepDefaultPassword"
        />
        <OnboardingStorageStep v-else-if="currentStep === 1" v-model:tv-base-path="tvBasePath" v-model:movie-base-path="movieBasePath" v-model:use-hard-link="useHardLink" />
        <OnboardingDownloaderStep v-else-if="currentStep === 2" :dl-type="dlType" :downloader="downloader" :dl-testing="dlTesting" :dl-test-result="dlTestResult" @update:dl-type="dlType = $event" @test="testDownloader" />
        <OnboardingSourceSummaryStep v-else :step="currentStep === 3 ? 3 : 4" v-model:mikan-rss-url="mikanRssUrl" v-model:bgm-user-token="bgmUserToken" :tv-base-path="tvBasePath" :dl-type="dlType" />
      </div>

      <div class="px-6 sm:px-8 py-4 bg-[var(--v2-surface-2)]/70 border-t border-[var(--v2-border)] flex items-center justify-between">
        <button v-if="currentStep > 0" type="button" @click="prevStep" class="v2-btn v2-btn-ghost v2-btn-sm"><ChevronLeft :size="15" /><span>{{ $t("wizard.prevBtn") }}</span></button>
        <div v-else></div>
        <div class="flex items-center gap-2">
          <button v-if="currentStep < steps.length - 1" type="button" @click="nextStep" class="v2-btn v2-btn-primary v2-btn-sm px-5"><span>{{ $t("wizard.nextBtn") }}</span><ChevronRight :size="15" /></button>
          <button v-else type="button" @click="finishSetup" :disabled="saving" class="v2-btn v2-btn-primary v2-btn-sm px-6">
            <RefreshCw v-if="saving" :size="14" class="animate-spin" /><Sparkles v-else :size="14" /><span>{{ saving ? $t("wizard.saving") : $t("wizard.finishBtn") }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.animate-in { animation-fill-mode: both; }
@keyframes fade-in { from { opacity: 0; } to { opacity: 1; } }
@keyframes zoom-in { from { transform: scale(0.96); } to { transform: scale(1); } }
.fade-in { animation-name: fade-in; }
.zoom-in { animation-name: zoom-in; }
</style>
