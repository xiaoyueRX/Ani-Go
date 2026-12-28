<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue"
import { useI18n } from "vue-i18n"
import { activeDownloader, downloaderForms, downloaderProbe, downloaderSettings, type DownloaderType } from "../utils/setupDownloader"
import request from "../utils/request"
import OnboardingStorageStep from "./onboarding/OnboardingStorageStep.vue"
import OnboardingDownloaderStep from "./onboarding/OnboardingDownloaderStep.vue"
import OnboardingSourceSummaryStep from "./onboarding/OnboardingSourceSummaryStep.vue"
import { ShieldCheck, Sparkles, ChevronRight, ChevronLeft, Check, RefreshCw } from "lucide-vue-next"

const { t } = useI18n()
const show = ref(false)
const currentStep = ref(0)
const saving = ref(false)
const loadingInit = ref(false)
const initError = ref("")
const initEmpty = ref(false)
const errorMsg = ref("")
const steps = ["security", "storage", "downloader", "source", "ready"]
const isDefaultPassword = ref(false)
const keepDefaultPassword = ref(false)
const newPassword = ref("")
const confirmPassword = ref("")
const tvBasePath = ref(`/vol2/1000/TV/Media/${t("wizard.tvDirName")}`)
const movieBasePath = ref(`/vol2/1000/TV/Media/${t("wizard.movieDirName")}`)
const useHardLink = ref("true")
const dlType = ref<DownloaderType>("qbittorrent")
const forms = ref(downloaderForms({}))
const downloader = computed(() => forms.value[dlType.value])
const dlTesting = ref(false)
const dlTestResult = ref<{ success?: boolean; error?: string } | null>(null)
const mikanRssUrl = ref("")
const bgmUserToken = ref("")
const STORAGE_KEY = "ani-go-setup-wizard-dismissed"
let probeRevision = 0
let redirectTimer: ReturnType<typeof setTimeout> | null = null

watch(downloader, () => {
  probeRevision++
  dlTesting.value = false
  dlTestResult.value = null
}, { deep: true, flush: "sync" })

async function testDownloader() {
  const revision = ++probeRevision
  dlTesting.value = true
  dlTestResult.value = null
  try {
    const { data } = await request.post("/downloader/test", downloaderProbe(dlType.value, downloader.value))
    if (revision === probeRevision) dlTestResult.value = data
  } catch (e: any) {
    if (revision === probeRevision) dlTestResult.value = { success: false, error: e.response?.data?.error || e.message }
  } finally {
    if (revision === probeRevision) dlTesting.value = false
  }
}

function handleWizardKeydown(e: KeyboardEvent) {
  if (e.key === "Escape" && show.value && !saving.value) skipWizard()
}

onUnmounted(() => {
  window.removeEventListener?.("keydown", handleWizardKeydown)
  if (redirectTimer !== null) {
    clearTimeout(redirectTimer)
    redirectTimer = null
  }
})

async function loadInitialSetup() {
  loadingInit.value = true
  initError.value = ""
  initEmpty.value = false
  try {
    const { data: me } = await request.get("/me")
    isDefaultPassword.value = !!me.is_default_password
    const { data: s } = await request.get("/settings")
    if (s && Object.keys(s).length > 0) {
      if (s.TV_BASE_PATH) tvBasePath.value = s.TV_BASE_PATH
      if (s.MOVIE_BASE_PATH) movieBasePath.value = s.MOVIE_BASE_PATH
      if (s.USE_HARDLINK !== undefined) useHardLink.value = s.USE_HARDLINK
      dlType.value = activeDownloader(s)
      forms.value = downloaderForms(s)
      if (s.MIKAN_RSS_URL) mikanRssUrl.value = s.MIKAN_RSS_URL
      if (s.BGMTV_USER_TOKEN) bgmUserToken.value = s.BGMTV_USER_TOKEN
    } else {
      initEmpty.value = true
    }
    const hostKey = dlType.value === "aria2" ? "ARIA2_HOST" : dlType.value === "transmission" ? "TR_HOST" : "QB_HOST"
    if (isDefaultPassword.value || !s?.[hostKey] || !s?.MIKAN_RSS_URL) show.value = true
  } catch (e: any) {
    initError.value = e?.response?.data?.error || e?.message || t("wizard.loadFailed")
  } finally {
    loadingInit.value = false
  }
}

onMounted(async () => {
  window.addEventListener?.("keydown", handleWizardKeydown)
  if (localStorage.getItem(STORAGE_KEY) === "true") return
  await loadInitialSetup()
})

function skipWizard() {
  localStorage.setItem(STORAGE_KEY, "true")
  show.value = false
}

function nextStep() {
  errorMsg.value = ""
  if (currentStep.value === 0 && isDefaultPassword.value && !keepDefaultPassword.value && (newPassword.value || confirmPassword.value)) {
    if (newPassword.value.length < 6) {
      errorMsg.value = t("wizardP5.passwordTooShort")
      return
    }
    if (newPassword.value !== confirmPassword.value) {
      errorMsg.value = t("wizardP5.passwordMismatch")
      return
    }
  }
  if (currentStep.value < steps.length - 1) currentStep.value++
}

function prevStep() {
  errorMsg.value = ""
  if (currentStep.value > 0) currentStep.value--
}

async function finishSetup() {
  saving.value = true
  errorMsg.value = ""
  try {
    const payload: Record<string, string> = {
      TV_BASE_PATH: tvBasePath.value,
      MOVIE_BASE_PATH: movieBasePath.value,
      USE_HARDLINK: useHardLink.value,
      ...downloaderSettings(dlType.value, downloader.value),
    }
    if (mikanRssUrl.value) payload.MIKAN_RSS_URL = mikanRssUrl.value
    if (bgmUserToken.value) payload.BGMTV_USER_TOKEN = bgmUserToken.value
    await request.put("/settings", { settings: payload })
    const changePassword = isDefaultPassword.value && !keepDefaultPassword.value && !!newPassword.value
    if (changePassword) {
      await request.post("/user/change-password", { old_password: "admin", new_password: newPassword.value })
    }
    window.showToast?.(t("wizardP5.initSuccess"), "success")
    localStorage.setItem(STORAGE_KEY, "true")
    show.value = false
    if (changePassword) {
      localStorage.removeItem("token")
      if (redirectTimer !== null) clearTimeout(redirectTimer)
      redirectTimer = setTimeout(() => {
        redirectTimer = null
        window.location.assign("/login")
      }, 1000)
    }
  } catch (e: any) {
    errorMsg.value = e.response?.data?.error || e.message || t("wizardP5.saveFailed")
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div v-if="show" class="fixed inset-0 z-[120] flex items-center justify-center p-3 sm:p-6">
    <div class="absolute inset-0 bg-black/75 backdrop-blur-md transition-opacity" @click="skipWizard"></div>
    <div class="relative w-full max-w-2xl v2-panel shadow-2xl overflow-hidden flex flex-col max-h-[92vh] animate-in fade-in zoom-in duration-300">
      <div class="px-6 sm:px-8 pt-6 pb-4 border-b border-[var(--v2-border)] bg-[var(--v2-surface-2)]/70">
        <div class="flex items-center justify-between mb-4">
          <div class="flex items-center gap-3">
            <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)] text-[var(--v2-accent-ink)] flex items-center justify-center shadow-sm"><Sparkles :size="20" /></div>
            <div>
              <h2 class="text-lg font-bold tracking-tight text-[var(--v2-ink)]">{{ $t("wizard.title") }}</h2>
              <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t("wizard.subtitle") }}</p>
            </div>
          </div>
          <button type="button" @click="skipWizard" class="v2-btn v2-btn-ghost v2-btn-sm">{{ $t("wizard.skipBtn") }}</button>
        </div>
        <div class="flex items-center justify-between gap-1.5 sm:gap-2 mt-3">
          <div v-for="(st, idx) in steps" :key="st" class="flex-1 flex flex-col items-center gap-1.5 cursor-pointer" @click="idx <= currentStep ? currentStep = idx : null">
            <div class="w-full h-1.5 rounded-full transition-all duration-300" :class="idx <= currentStep ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-surface-3)]'"></div>
            <span class="text-[10px] font-semibold uppercase tracking-wider transition-colors hidden sm:inline" :class="idx === currentStep ? 'text-[var(--v2-accent)]' : (idx < currentStep ? 'text-[var(--v2-ink-muted)]' : 'text-[var(--v2-ink-subtle)]')">{{ $t(`wizard.steps.${st}`) }}</span>
          </div>
        </div>
      </div>

      <div class="p-6 sm:p-8 overflow-y-auto flex-1 space-y-5">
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

        <div v-if="currentStep === 0" class="space-y-5 animate-in fade-in duration-200">
          <div class="flex items-start gap-4">
            <div class="w-12 h-12 rounded-2xl bg-warning/10 text-warning flex items-center justify-center shrink-0"><ShieldCheck :size="24" /></div>
            <div class="space-y-1">
              <h3 class="text-base font-black text-base-content">{{ $t("wizard.security.title") }}</h3>
              <p class="text-xs text-base-content/60 leading-relaxed font-medium">{{ $t("wizard.security.desc") }}</p>
            </div>
          </div>
          <div v-if="isDefaultPassword" class="space-y-4 pt-2">
            <div class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.security.newPass") }}</label>
              <input v-model="newPassword" type="password" :placeholder="$t('wizard.security.newPassPlaceholder')" class="input input-bordered w-full rounded-2xl font-bold bg-base-200/50 focus:bg-base-100" :disabled="keepDefaultPassword" />
            </div>
            <div class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.security.confirmPass") }}</label>
              <input v-model="confirmPassword" type="password" :placeholder="$t('wizard.security.confirmPassPlaceholder')" class="input input-bordered w-full rounded-2xl font-bold bg-base-200/50 focus:bg-base-100" :disabled="keepDefaultPassword" />
            </div>
            <label class="flex items-center gap-2.5 cursor-pointer pt-1">
              <input type="checkbox" v-model="keepDefaultPassword" class="checkbox checkbox-warning checkbox-sm rounded-lg" />
              <span class="text-xs font-bold text-base-content/60">{{ $t("wizard.security.keepDefault") }}</span>
            </label>
          </div>
          <div v-else class="p-4 rounded-2xl bg-success/10 text-success text-xs font-bold flex items-center gap-2">
            <Check :size="16" /><span>{{ $t("wizardP5.customPasswordReady") }}</span>
          </div>
        </div>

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
