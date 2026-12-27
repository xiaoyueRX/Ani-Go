<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue"
import { useI18n } from "vue-i18n"
import { activeDownloader, downloaderForms, downloaderProbe, downloaderSettings, type DownloaderType } from "../utils/setupDownloader"
import request from "../utils/request"
import {
  ShieldCheck,
  FolderSync,
  Download,
  Rss,
  Sparkles,
  ChevronRight,
  ChevronLeft,
  Check,
  X,
  RefreshCw,
  HardDrive
} from "lucide-vue-next"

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

function getPresets() {
  const tvDir = t("wizard.tvDirName")
  const movieDir = t("wizard.movieDirName")
  return {
    fnos: { tv: `/vol2/1000/TV/Media/${tvDir}`, movie: `/vol2/1000/TV/Media/${movieDir}` },
    synology: { tv: "/volume1/video/Anime/TV", movie: "/volume1/video/Anime/Movies" },
    linux: { tv: `/data/media/${tvDir}`, movie: `/data/media/${movieDir}` },
    windows: { tv: "D:/Media/Anime/TV", movie: "D:/Media/Anime/Movies" }
  }
}

function applyPreset(key: "fnos" | "synology" | "linux" | "windows") {
  const p = getPresets()[key]
  if (p) {
    tvBasePath.value = p.tv
    movieBasePath.value = p.movie
  }
}

const dlType = ref<DownloaderType>("qbittorrent")
const forms = ref(downloaderForms({}))
const downloader = computed(() => forms.value[dlType.value])
const dlTesting = ref(false)
const dlTestResult = ref<{ success?: boolean; error?: string } | null>(null)
let probeRevision = 0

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

const mikanRssUrl = ref("")
const bgmUserToken = ref("")
const STORAGE_KEY = "ani-go-setup-wizard-dismissed"
let redirectTimer: ReturnType<typeof setTimeout> | null = null

function handleWizardKeydown(e: KeyboardEvent) {
  if (e.key === "Escape" && show.value && !saving.value) {
    skipWizard()
  }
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
    if (isDefaultPassword.value || !s?.[hostKey] || !s?.MIKAN_RSS_URL) {
      show.value = true
    }
  } catch (e: any) {
    initError.value = e?.response?.data?.error || e?.message || t("wizard.loadFailed")
  } finally {
    loadingInit.value = false
  }
}

onMounted(async () => {
  window.addEventListener?.("keydown", handleWizardKeydown)
  const dismissed = localStorage.getItem(STORAGE_KEY)
  if (dismissed === "true") return
  await loadInitialSetup()
})

function skipWizard() {
  localStorage.setItem(STORAGE_KEY, "true")
  show.value = false
}

function nextStep() {
  errorMsg.value = ""
  if (currentStep.value === 0 && isDefaultPassword.value && !keepDefaultPassword.value) {
    if (newPassword.value || confirmPassword.value) {
      if (newPassword.value.length < 6) {
        errorMsg.value = t("wizardP5.passwordTooShort")
        return
      }
      if (newPassword.value !== confirmPassword.value) {
        errorMsg.value = t("wizardP5.passwordMismatch")
        return
      }
    }
  }
  if (currentStep.value < steps.length - 1) {
    currentStep.value++
  }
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
      await request.post("/user/change-password", {
        old_password: "admin",
        new_password: newPassword.value,
      })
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
            <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)] text-[var(--v2-accent-ink)] flex items-center justify-center shadow-sm">
              <Sparkles :size="20" />
            </div>
            <div>
              <h2 class="text-lg font-bold tracking-tight text-[var(--v2-ink)]">{{ $t("wizard.title") }}</h2>
              <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t("wizard.subtitle") }}</p>
            </div>
          </div>
          <button type="button" @click="skipWizard" class="v2-btn v2-btn-ghost v2-btn-sm">
            {{ $t("wizard.skipBtn") }}
          </button>
        </div>

        <div class="flex items-center justify-between gap-1.5 sm:gap-2 mt-3">
          <div
            v-for="(st, idx) in steps"
            :key="st"
            class="flex-1 flex flex-col items-center gap-1.5 cursor-pointer"
            @click="idx <= currentStep ? currentStep = idx : null"
          >
            <div
              class="w-full h-1.5 rounded-full transition-all duration-300"
              :class="idx <= currentStep ? 'bg-[var(--v2-accent)]' : 'bg-[var(--v2-surface-3)]'"
            ></div>
            <span
              class="text-[10px] font-semibold uppercase tracking-wider transition-colors hidden sm:inline"
              :class="idx === currentStep ? 'text-[var(--v2-accent)]' : (idx < currentStep ? 'text-[var(--v2-ink-muted)]' : 'text-[var(--v2-ink-subtle)]')"
            >
              {{ $t(`wizard.steps.${st}`) }}
            </span>
          </div>
        </div>
      </div>

      <div class="p-6 sm:p-8 overflow-y-auto flex-1 space-y-5">
        <div v-if="loadingInit" data-testid="wizard-loading" class="p-3 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink-muted)] text-xs font-medium flex items-center gap-2 animate-pulse">
          <RefreshCw :size="14" class="animate-spin" />
          <span>{{ $t("wizard.loadingState") }}</span>
        </div>
        <div v-if="initError" data-testid="wizard-init-error" class="p-3 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 text-xs font-medium flex items-center justify-between gap-3">
          <span>{{ initError }}</span>
          <button type="button" data-testid="wizard-retry-btn" class="v2-btn v2-btn-sm v2-btn-ghost shrink-0" @click="loadInitialSetup">{{ $t("wizard.retryBtn") }}</button>
        </div>
        <div v-else-if="initEmpty" data-testid="wizard-empty" class="p-3 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink-muted)] text-xs font-medium">
          <span>{{ $t("wizard.emptyState") }}</span>
        </div>
        <div v-if="errorMsg" class="p-3 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 text-xs font-medium">
          <span>{{ errorMsg }}</span>
        </div>

        <!-- Step 0: 安全初始化 -->
        <div v-if="currentStep === 0" class="space-y-5 animate-in fade-in duration-200">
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
                v-model="newPassword"
                type="password"
                :placeholder="$t('wizard.security.newPassPlaceholder')"
                class="input input-bordered w-full rounded-2xl font-bold bg-base-200/50 focus:bg-base-100"
                :disabled="keepDefaultPassword"
              />
            </div>

            <div class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.security.confirmPass") }}</label>
              <input
                v-model="confirmPassword"
                type="password"
                :placeholder="$t('wizard.security.confirmPassPlaceholder')"
                class="input input-bordered w-full rounded-2xl font-bold bg-base-200/50 focus:bg-base-100"
                :disabled="keepDefaultPassword"
              />
            </div>

            <label class="flex items-center gap-2.5 cursor-pointer pt-1">
              <input type="checkbox" v-model="keepDefaultPassword" class="checkbox checkbox-warning checkbox-sm rounded-lg" />
              <span class="text-xs font-bold text-base-content/60">{{ $t("wizard.security.keepDefault") }}</span>
            </label>
          </div>
          <div v-else class="p-4 rounded-2xl bg-success/10 text-success text-xs font-bold flex items-center gap-2">
            <Check :size="16" />
            <span>{{ $t("wizardP5.customPasswordReady") }}</span>
          </div>
        </div>

        <!-- Step 1: 存储与目录 -->
        <div v-if="currentStep === 1" class="space-y-6 animate-in fade-in duration-200">
          <div class="flex items-start gap-4">
            <div class="w-12 h-12 rounded-2xl bg-primary/10 text-primary flex items-center justify-center shrink-0">
              <FolderSync :size="24" />
            </div>
            <div class="space-y-1">
              <h3 class="text-base font-black text-base-content">{{ $t("wizard.storage.title") }}</h3>
              <p class="text-xs text-base-content/60 leading-relaxed font-medium">{{ $t("wizard.storage.desc") }}</p>
            </div>
          </div>

          <div class="space-y-2">
            <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.storage.presetLabel") }}</label>
            <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
              <button type="button" @click="applyPreset('fnos')" class="btn btn-outline btn-sm rounded-xl font-bold text-xs hover:btn-primary">{{ $t("wizardP5.presetFnos") }}</button>
              <button type="button" @click="applyPreset('synology')" class="btn btn-outline btn-sm rounded-xl font-bold text-xs hover:btn-primary">{{ $t("wizardP5.presetSynology") }}</button>
              <button type="button" @click="applyPreset('linux')" class="btn btn-outline btn-sm rounded-xl font-bold text-xs hover:btn-primary">{{ $t("wizardP5.presetLinux") }}</button>
              <button type="button" @click="applyPreset('windows')" class="btn btn-outline btn-sm rounded-xl font-bold text-xs hover:btn-primary">{{ $t("wizardP5.presetWindows") }}</button>
            </div>
          </div>

          <div class="space-y-4">
            <div class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.storage.tvPath") }}</label>
              <input v-model="tvBasePath" type="text" class="input input-bordered w-full rounded-2xl font-mono text-xs font-bold bg-base-200/50" />
            </div>
            <div class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.storage.moviePath") }}</label>
              <input v-model="movieBasePath" type="text" class="input input-bordered w-full rounded-2xl font-mono text-xs font-bold bg-base-200/50" />
            </div>
          </div>

          <div class="space-y-2 pt-2 border-t border-base-200/60">
            <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.storage.modeLabel") }}</label>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label class="p-4 rounded-2xl border cursor-pointer transition-all flex flex-col gap-1" :class="useHardLink === 'true' ? 'border-primary bg-primary/5 shadow-sm' : 'border-base-200 bg-base-200/30'">
                <div class="flex items-center justify-between">
                  <span class="font-black text-xs text-base-content">{{ $t("wizardP5.hardlinkTitle") }}</span>
                  <input type="radio" value="true" v-model="useHardLink" class="radio radio-primary radio-sm" />
                </div>
                <span class="text-[10px] text-base-content/50 font-medium">{{ $t("wizardP5.hardlinkDesc") }}</span>
              </label>
              <label class="p-4 rounded-2xl border cursor-pointer transition-all flex flex-col gap-1" :class="useHardLink === 'false' ? 'border-primary bg-primary/5 shadow-sm' : 'border-base-200 bg-base-200/30'">
                <div class="flex items-center justify-between">
                  <span class="font-black text-xs text-base-content">{{ $t("wizardP5.moveTitle") }}</span>
                  <input type="radio" value="false" v-model="useHardLink" class="radio radio-primary radio-sm" />
                </div>
                <span class="text-[10px] text-base-content/50 font-medium">{{ $t("wizardP5.moveDesc") }}</span>
              </label>
            </div>
          </div>
        </div>

        <!-- Step 2: 下载客户端 -->
        <div v-if="currentStep === 2" class="space-y-6 animate-in fade-in duration-200">
          <div class="flex items-start gap-4">
            <div class="w-12 h-12 rounded-2xl bg-secondary/10 text-secondary flex items-center justify-center shrink-0">
              <Download :size="24" />
            </div>
            <div class="space-y-1">
              <h3 class="text-base font-black text-base-content">{{ $t("wizard.downloader.title") }}</h3>
              <p class="text-xs text-base-content/60 leading-relaxed font-medium">{{ $t("wizard.downloader.desc") }}</p>
            </div>
          </div>

          <div class="grid grid-cols-1 min-[360px]:grid-cols-3 gap-2">
            <button type="button" @click="dlType = 'qbittorrent'" class="btn btn-sm rounded-xl font-bold text-xs" :class="dlType === 'qbittorrent' ? 'btn-primary' : 'btn-outline'">qBittorrent</button>
            <button type="button" @click="dlType = 'transmission'" class="btn btn-sm rounded-xl font-bold text-xs" :class="dlType === 'transmission' ? 'btn-primary' : 'btn-outline'">Transmission</button>
            <button type="button" @click="dlType = 'aria2'" class="btn btn-sm rounded-xl font-bold text-xs" :class="dlType === 'aria2' ? 'btn-primary' : 'btn-outline'">Aria2</button>
          </div>

          <div class="space-y-3.5">
            <div class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.downloader.host") }}</label>
              <input v-model="downloader.host" type="text" class="input input-bordered w-full rounded-2xl font-mono text-xs font-bold bg-base-200/50" />
            </div>

            <div v-if="dlType !== 'aria2'" class="grid grid-cols-2 gap-3">
              <div class="space-y-1.5">
                <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.downloader.user") }}</label>
                <input v-model="downloader.username" type="text" class="input input-bordered w-full rounded-2xl text-xs font-bold bg-base-200/50" />
              </div>
              <div class="space-y-1.5">
                <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.downloader.pass") }}</label>
                <input v-model="downloader.password" type="password" class="input input-bordered w-full rounded-2xl text-xs font-bold bg-base-200/50" />
              </div>
            </div>

            <div v-if="dlType === 'aria2'" class="space-y-1.5">
              <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.downloader.secret") }}</label>
              <input v-model="downloader.secret" type="password" class="input input-bordered w-full rounded-2xl text-xs font-bold bg-base-200/50" />
            </div>

            <div class="pt-2 flex items-center justify-between">
              <button type="button" @click="testDownloader" :disabled="dlTesting" class="btn btn-outline btn-sm rounded-xl font-bold gap-2 text-xs">
                <RefreshCw v-if="dlTesting" :size="13" class="animate-spin" />
                <HardDrive v-else :size="13" />
                <span>{{ dlTesting ? $t("wizard.downloader.testing") : $t("wizard.downloader.testBtn") }}</span>
              </button>
              <div v-if="dlTestResult" class="text-xs font-bold">
                <span v-if="dlTestResult.success" class="text-success flex items-center gap-1"><Check :size="14" /> {{ $t("wizard.downloader.testSuccess") }}</span>
                <span v-else class="text-error flex items-center gap-1"><X :size="14" /> {{ $t("wizard.downloader.testFailed") }}{{ dlTestResult.error }}</span>
              </div>
            </div>
          </div>
        </div>

        <!-- Step 3: 数据源与账号 -->
        <div v-if="currentStep === 3" class="space-y-6 animate-in fade-in duration-200">
          <div class="flex items-start gap-4">
            <div class="w-12 h-12 rounded-2xl bg-accent/10 text-accent flex items-center justify-center shrink-0">
              <Rss :size="24" />
            </div>
            <div class="space-y-1">
              <h3 class="text-base font-black text-base-content">{{ $t("wizard.source.title") }}</h3>
              <p class="text-xs text-base-content/60 leading-relaxed font-medium">{{ $t("wizard.source.desc") }}</p>
            </div>
          </div>

          <div class="space-y-4">
            <div class="space-y-1.5">
              <div class="flex items-center justify-between">
                <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.source.mikanTokenLabel") }}</label>
                <a href="https://mikanani.me" target="_blank" class="text-[10px] text-primary hover:underline font-bold">{{ $t("wizardP5.mikanLoginLink") }}</a>
              </div>
              <input v-model="mikanRssUrl" type="text" :placeholder="$t('wizard.source.mikanPlaceholder')" class="input input-bordered w-full rounded-2xl font-mono text-xs font-bold bg-base-200/50" />
              <p class="text-[10px] text-base-content/40 leading-relaxed">{{ $t("wizard.source.mikanTip") }}</p>
            </div>

            <div class="space-y-1.5 pt-2 border-t border-base-200/60">
              <div class="flex items-center justify-between">
                <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t("wizard.source.bgmTokenLabel") }}</label>
                <a href="https://bgm.tv/dev/app" target="_blank" class="text-[10px] text-primary hover:underline font-bold">{{ $t("wizardP5.bgmApplyLink") }}</a>
              </div>
              <input v-model="bgmUserToken" type="text" :placeholder="$t('wizard.source.bgmPlaceholder')" class="input input-bordered w-full rounded-2xl font-mono text-xs font-bold bg-base-200/50" />
              <p class="text-[10px] text-base-content/40 leading-relaxed">{{ $t("wizard.source.bgmTip") }}</p>
            </div>
          </div>
        </div>

        <!-- Step 4: 准备就绪 -->
        <div v-if="currentStep === 4" class="space-y-6 animate-in fade-in duration-200">
          <div class="text-center py-3 space-y-2">
            <div class="w-14 h-14 rounded-2xl bg-[var(--v2-accent)] text-[var(--v2-accent-ink)] flex items-center justify-center mx-auto shadow-lg">
              <Sparkles :size="28" />
            </div>
            <h3 class="text-xl font-bold text-[var(--v2-ink)] pt-2">{{ $t("wizard.ready.title") }}</h3>
            <p class="text-xs text-[var(--v2-ink-muted)] max-w-md mx-auto leading-relaxed">{{ $t("wizard.ready.desc") }}</p>
          </div>

          <div class="v2-panel-muted p-4 sm:p-5 space-y-2.5">
            <h4 class="text-xs font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)] mb-2">{{ $t("wizard.ready.summaryTitle") }}</h4>
            <div class="flex items-center justify-between text-xs font-semibold">
              <span class="text-[var(--v2-ink-muted)]">{{ $t("wizardP5.summaryMediaDir") }}</span>
              <span class="font-mono text-[var(--v2-accent)]">{{ tvBasePath }}</span>
            </div>
            <div class="flex items-center justify-between text-xs font-semibold">
              <span class="text-[var(--v2-ink-muted)]">{{ $t("wizardP5.summaryDownloader") }}</span>
              <span class="v2-pill font-mono uppercase text-[10px]">{{ dlType }}</span>
            </div>
            <div class="flex items-center justify-between text-xs font-semibold">
              <span class="text-[var(--v2-ink-muted)]">{{ $t("wizardP5.summaryMikan") }}</span>
              <span :class="mikanRssUrl ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'">{{ mikanRssUrl ? $t("wizard.ready.configured") : $t("wizard.ready.unconfigured") }}</span>
            </div>
            <div class="flex items-center justify-between text-xs font-semibold">
              <span class="text-[var(--v2-ink-muted)]">{{ $t("wizardP5.summaryBgm") }}</span>
              <span :class="bgmUserToken ? 'text-emerald-400' : 'text-[var(--v2-ink-subtle)]'">{{ bgmUserToken ? $t("wizard.ready.configured") : $t("wizard.ready.unconfigured") }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Bottom Nav Bar -->
      <div class="px-6 sm:px-8 py-4 bg-[var(--v2-surface-2)]/70 border-t border-[var(--v2-border)] flex items-center justify-between">
        <button
          v-if="currentStep > 0"
          type="button"
          @click="prevStep"
          class="v2-btn v2-btn-ghost v2-btn-sm"
        >
          <ChevronLeft :size="15" />
          <span>{{ $t("wizard.prevBtn") }}</span>
        </button>
        <div v-else></div>

        <div class="flex items-center gap-2">
          <button
            v-if="currentStep < steps.length - 1"
            type="button"
            @click="nextStep"
            class="v2-btn v2-btn-primary v2-btn-sm px-5"
          >
            <span>{{ $t("wizard.nextBtn") }}</span>
            <ChevronRight :size="15" />
          </button>

          <button
            v-else
            type="button"
            @click="finishSetup"
            :disabled="saving"
            class="v2-btn v2-btn-primary v2-btn-sm px-6"
          >
            <RefreshCw v-if="saving" :size="14" class="animate-spin" />
            <Sparkles v-else :size="14" />
            <span>{{ saving ? $t("wizard.saving") : $t("wizard.finishBtn") }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.animate-in {
  animation-fill-mode: both;
}
@keyframes fade-in {
  from { opacity: 0; }
  to { opacity: 1; }
}
@keyframes zoom-in {
  from { transform: scale(0.96); }
  to { transform: scale(1); }
}
.fade-in { animation-name: fade-in; }
.zoom-in { animation-name: zoom-in; }
</style>