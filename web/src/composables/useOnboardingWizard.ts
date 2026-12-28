import { computed, onMounted, onUnmounted, ref, watch } from "vue"
import { useI18n } from "vue-i18n"
import { activeDownloader, downloaderForms, downloaderProbe, downloaderSettings, type DownloaderType } from "../utils/setupDownloader"
import request from "../utils/request"

export const STORAGE_KEY = "ani-go-setup-wizard-dismissed"

export function useOnboardingWizard() {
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

  return {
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
    forms,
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
  }
}
