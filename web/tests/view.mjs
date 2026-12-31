import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { runInNewContext } from 'node:vm'
import { compileScript, parse } from 'vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'

const require = createRequire(import.meta.url)

// 在隔离上下文执行 Vue 组件，保留响应式状态，只替代浏览器和外部 HTTP。
export function view(path, request, { route = {}, storage = new Map(), props = {}, router = { push() {}, replace() {} }, translate = key => key, translationExists = () => false, globals = {}, inlineTemplate = false } = {}) {
  const source = readFileSync(new URL('../src/' + path + '.vue', import.meta.url), 'utf8')
  const { descriptor } = parse(source, { filename: path + '.vue' })
  const script = compileScript(descriptor, { id: path, inlineTemplate }).content
  const { outputText } = ts.transpileModule(script, { compilerOptions: {
    module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true,
  } })
  const mounted = [], unmounted = []
  const notices = []
  const window = { showToast: (message, type) => notices.push({ message, type }), location: {} }
  const themeStub = {
    useTheme: () => ({
      theme: vue.ref('anigo-dark'),
      isDark: vue.computed(() => true),
      setTheme() {},
      syncTheme() {},
      toggleTheme() {},
      hydrateFromServerSettings() {},
      getServerSettingsPayload: () => ({}),
    }),
  }
  const authStub = {
    useAuth: () => ({
      isAuthenticated: vue.ref(true),
      isOfflineMode: vue.ref(false),
      initAuth: async () => {},
      checkAuth: async () => {},
      setToken(newToken) {
        if (newToken) storage.set('token', newToken)
        else storage.delete('token')
      },
      logout() {
        storage.delete('token')
      },
    }),
  }
  const defaultSubgroupsRef = vue.ref([])
  const defaultSubgroupsStub = {
    useDefaultSubgroups: () => ({
      defaultSubgroups: defaultSubgroupsRef,
      loadDefaultSubgroups: async () => defaultSubgroupsRef.value,
      saveDefaultSubgroups: async names => {
        const clean = Array.isArray(names) ? names.map(s => String(s).trim()).filter(Boolean) : []
        defaultSubgroupsRef.value = clean
        return clean
      },
      isDefaultSubgroup: name => defaultSubgroupsRef.value.some(d => d.toLowerCase() === String(name).trim().toLowerCase()),
    }),
  }
  const localeStub = vue.ref('en')
  const i18nStub = {
    setAppLocale: async lang => {
      localeStub.value = lang
      storage.set('lang', lang)
    },
  }
  const modules = {
    vue: { ...vue, onMounted: fn => mounted.push(fn), onUnmounted: fn => unmounted.push(fn), onBeforeUnmount: fn => unmounted.push(fn), renderSlot: (slots, name, props, fallback, noSlotted) => { try { return vue.renderSlot(slots, name, props, fallback, noSlotted) } catch { return slots?.[name]?.(props) ?? fallback?.() ?? null } } },
    'vue-router': { onBeforeRouteLeave() {}, useRouter: () => router, useRoute: () => ({ params: {}, query: {}, ...route }) },
    'vue-i18n': { useI18n: () => ({ t: translate, te: translationExists, locale: localeStub }) },
    '../i18n': i18nStub,
    '../../i18n': i18nStub,
    '../utils/request': request,
    './utils/request': request,
    '../utils/subscriptionListHistory': require('../src/utils/subscriptionListHistory.ts'),
    '../utils/viewCache': require('../src/utils/viewCache.ts'),
    '../utils/subscriptionRules': require('../src/utils/subscriptionRules.ts'),
    '../../utils/subscriptionRules': require('../src/utils/subscriptionRules.ts'),
    '../utils/setupDownloader': require('../src/utils/setupDownloader.ts'),
    '../utils/dialogSession': require('../src/utils/dialogSession.ts'),
    '../utils/loginRedirect': require('../src/utils/loginRedirect.ts'),
    './utils/loginRedirect': require('../src/utils/loginRedirect.ts'),
    '../utils/remoteRelayFormat': require('../src/utils/remoteRelayFormat.ts'),
    '../utils/downloadFormat': require('../src/utils/downloadFormat.ts'),
    '../composables/useVersion': { currentVersion: vue.ref(''), useVersion: () => ({}) },
    './useVersion': { currentVersion: vue.ref(''), useVersion: () => ({}) },
    '../composables/useAuth': authStub,
    './composables/useAuth': authStub,
    './useAuth': authStub,
    '../composables/useDefaultSubgroups': defaultSubgroupsStub,
    './composables/useDefaultSubgroups': defaultSubgroupsStub,
    '../composables/useTheme': themeStub,
    './composables/useTheme': themeStub,
    '../components/ui': {},
  }
  const tsModuleCache = new Map()
  const sandbox = {
    console, window, AbortController, URL, crypto: globalThis.crypto,
    confirm: globals.confirm ?? (() => true), alert() {}, setTimeout() {}, clearTimeout() {}, setInterval() {}, clearInterval() {},
    ...globals,
    localStorage: { getItem: key => storage.get(key) ?? null, setItem: (key, value) => storage.set(key, value), removeItem: key => storage.delete(key) },
  }
  const loadSandboxedTs = relSrcPath => {
    if (tsModuleCache.has(relSrcPath)) return tsModuleCache.get(relSrcPath)
    const code = readFileSync(new URL('../src/' + relSrcPath + '.ts', import.meta.url), 'utf8')
    const { outputText: modText } = ts.transpileModule(code, { compilerOptions: {
      module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true,
    } })
    const modExports = {}
    tsModuleCache.set(relSrcPath, modExports)
    runInNewContext(modText, { ...sandbox, exports: modExports, require: customRequire })
    return modExports
  }
  const customRequire = name => {
    if (name in modules) return modules[name]
    if (name === '../utils/clipboard') return loadSandboxedTs('utils/clipboard')
    if (name === '../composables/useSettingsCore') return loadSandboxedTs('composables/useSettingsCore')
    if (name === '../composables/useSettingsPageState') return loadSandboxedTs('composables/useSettingsPageState')
    if (name === '../composables/useLayoutShell') return loadSandboxedTs('composables/useLayoutShell')
    if (name === '../views/settingsTabs') return loadSandboxedTs('views/settingsTabs')
    if (name === '../composables/useSubscriptionFormPreviews') return loadSandboxedTs('composables/useSubscriptionFormPreviews')
    if (name === '../composables/useSubscriptionFormState') return loadSandboxedTs('composables/useSubscriptionFormState')
    if (name === './useSubscriptionFormPreviews') return loadSandboxedTs('composables/useSubscriptionFormPreviews')
    if (name === '../composables/useSettingsIntegrations') return loadSandboxedTs('composables/useSettingsIntegrations')
    if (name === '../composables/useScheduleCovers') return loadSandboxedTs('composables/useScheduleCovers')
    if (name === '../composables/useScheduleBatch') return loadSandboxedTs('composables/useScheduleBatch')
    if (name === '../composables/useScheduleData') return loadSandboxedTs('composables/useScheduleData')
    if (name === '../composables/useScheduleModal') return loadSandboxedTs('composables/useScheduleModal')
    if (name === '../composables/useSubscriptionsDeleteQueue') return loadSandboxedTs('composables/useSubscriptionsDeleteQueue')
    if (name === '../composables/useSubscriptionEventStream') return loadSandboxedTs('composables/useSubscriptionEventStream')
    if (name === '../composables/useSubscriptionsAi') return loadSandboxedTs('composables/useSubscriptionsAi')
    if (name === '../composables/useSubscriptionsActions') return loadSandboxedTs('composables/useSubscriptionsActions')
    if (name === '../composables/useRemoteRelay') return loadSandboxedTs('composables/useRemoteRelay')
    if (name === '../composables/useLoginForm') return loadSandboxedTs('composables/useLoginForm')
    if (name === '../composables/useOnboardingWizard') return loadSandboxedTs('composables/useOnboardingWizard')
    if (name === '../composables/useDownloadsPolling') return loadSandboxedTs('composables/useDownloadsPolling')
    if (name === '../composables/useDownloadsActions') return loadSandboxedTs('composables/useDownloadsActions')
    if (name === '../composables/useDownloadsData') return loadSandboxedTs('composables/useDownloadsData')
    if (name === './useDownloadsPolling') return loadSandboxedTs('composables/useDownloadsPolling')
    if (name === '../composables/useSubscriptionDetailActions') return loadSandboxedTs('composables/useSubscriptionDetailActions')
    if (name === '../composables/useSubscriptionDetailState') return loadSandboxedTs('composables/useSubscriptionDetailState')
    if (name === '../composables/useQBHealthPanel') return loadSandboxedTs('composables/useQBHealthPanel')
    if (name === '../composables/useMediaSyncCleanup') return loadSandboxedTs('composables/useMediaSyncCleanup')
    if (name === '../composables/useAutoWash') return loadSandboxedTs('composables/useAutoWash')
    if (name === '../composables/useNotificationCenter') return loadSandboxedTs('composables/useNotificationCenter')
    if (name === '../composables/useAlertCenter') return loadSandboxedTs('composables/useAlertCenter')
    if (name === '../composables/useCloud115Strm') return loadSandboxedTs('composables/useCloud115Strm')
    if (name === './useCloud115Strm') return loadSandboxedTs('composables/useCloud115Strm')
    if (name === '../composables/usePluginPanel') return loadSandboxedTs('composables/usePluginPanel')
    if (name === '../../composables/useCommandPalette') return loadSandboxedTs('composables/useCommandPalette')
    if (name === '../composables/useSearchEngine') return loadSandboxedTs('composables/useSearchEngine')
    if (name === '../composables/useSearchSubscribe') return loadSandboxedTs('composables/useSearchSubscribe')
    if (name === '../composables/useSubscriptionsData') return loadSandboxedTs('composables/useSubscriptionsData')
    if (name === '../composables/useWashOverrideForm') return loadSandboxedTs('composables/useWashOverrideForm')
    if (name === '../composables/useSubscriptionCover') return loadSandboxedTs('composables/useSubscriptionCover')
    if (name === './settingsTabs') return loadSandboxedTs('views/settingsTabs')
    if (name === './episodeStatusMeta') return loadSandboxedTs('components/subscription/episodeStatusMeta')
    if (name === '../composables/useFocusTrap' || name === '../../composables/useFocusTrap') return loadSandboxedTs('composables/useFocusTrap')
    if (name === './subscription/reviewHelpers') return loadSandboxedTs('components/subscription/reviewHelpers')
    return name.endsWith('.vue') ? {} : require(name)
  }
  const exports = {}
  runInNewContext(outputText, {
    ...sandbox,
    exports,
    require: customRequire,
  })
  const emitted = []
  const component = exports.default.setup(props, { expose() {}, emit: (...args) => emitted.push(args) })
  return { component, notices, mounted, unmounted, emitted }
}
