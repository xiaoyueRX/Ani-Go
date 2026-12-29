import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { createRequire } from 'node:module'
import ts from 'typescript'
import { view } from './view.mjs'

const require = createRequire(import.meta.url)

function loadSettingsTabs() {
  const code = readFileSync(new URL('../src/views/settingsTabs.ts', import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(code, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      esModuleInterop: true,
    },
  })
  const modExports = {}
  runInNewContext(outputText, { exports: modExports, require })
  return modExports
}

test('settingsTabs builds 4 groups and filters plugin-required notify tab', () => {
  const { buildSettingsTabGroups } = loadSettingsTabs()
  const t = (key) => `tr:${key}`

  const inactiveGroups = buildSettingsTabGroups(t, () => false)
  assert.equal(inactiveGroups.length, 4)
  assert.equal(inactiveGroups[0].name, 'tr:settings.groups.core')
  assert.equal(inactiveGroups[2].tabs.some((tab) => tab.key === 'notify'), false)

  const activeGroups = buildSettingsTabGroups(t, (id) => id === 'extended-notifiers')
  assert.equal(activeGroups[2].tabs.some((tab) => tab.key === 'notify'), true)
  assert.equal(activeGroups[2].tabs.find((tab) => tab.key === 'notify')?.label, 'tr:settings.tabs.notify')
})

test('SettingsPage uses settingsTabs helper and renders animate-pulse loading/tab skeletons', () => {
  const src = (readFileSync(new URL('../src/views/SettingsPage.vue', import.meta.url), 'utf8') + '\n' + readFileSync(new URL('../src/components/settings/SettingsHeaderBanners.vue', import.meta.url), 'utf8')) + '\n' + readFileSync(new URL('../src/composables/useSettingsPageState.ts', import.meta.url), 'utf8')
  assert.match(src, /from '\.\.\/views\/settingsTabs'/)
  assert.match(src, /buildSettingsTabGroups\(t, isPluginActive\)/)
  assert.match(src, /data-testid="settings-loading-skeleton"[\s\S]*animate-pulse/)
  assert.match(src, /data-testid="settings-tab-skeleton"[\s\S]*animate-pulse/)
  assert.match(src, /clearTabSwitchTimer\(\)/)
  assert.match(src, /\.\/TV\/Media\/番剧/)
  assert.match(src, /\.\/TV\/Media\/剧场版/)
})

test('OnboardingModal uses responsive downloader grid and clears redirectTimer on unmount', async () => {
  const src = readFileSync(new URL('../src/components/OnboardingModal.vue', import.meta.url), 'utf8')
  const compSrc = readFileSync(new URL('../src/composables/useOnboardingWizard.ts', import.meta.url), 'utf8')
  const dlStepSrc = readFileSync(new URL('../src/components/onboarding/OnboardingDownloaderStep.vue', import.meta.url), 'utf8')
  assert.match(src + '\n' + dlStepSrc, /grid-cols-1 min-\[360px\]:grid-cols-3 gap-2/)
  assert.match(compSrc, /let redirectTimer: ReturnType<typeof setTimeout> \| null = null/)
  assert.match(compSrc, /if \(redirectTimer !== null\)[\s\S]*clearTimeout\(redirectTimer\)/)

  const cleared = []
  let scheduledFn = null
  const mockReq = {
    async get(url) {
      if (url === '/me') return { data: { is_default_password: true } }
      return { data: {} }
    },
    async put() { return { data: { ok: true } } },
    async post() { return { data: { ok: true } } },
  }
  const { component, mounted, unmounted } = view('components/OnboardingModal', mockReq, {
    globals: {
      setTimeout(fn) {
        scheduledFn = fn
        return 42
      },
      clearTimeout(id) {
        cleared.push(id)
      },
    },
  })
  for (const fn of mounted) await fn()
  component.newPassword.value = 'newpass123'
  component.confirmPassword.value = 'newpass123'
  await component.finishSetup()
  assert.equal(typeof scheduledFn, 'function')
  for (const fn of unmounted) fn()
  assert.deepEqual(cleared, [42])
})

test('PluginPanel strip_prefix placeholder uses i18n and Search.vue pairs window listeners', () => {
  const panelSrc = readFileSync(new URL('../src/components/PluginPanel.vue', import.meta.url), 'utf8')
  const zhSrc = readFileSync(new URL('../src/locales/zh.ts', import.meta.url), 'utf8')
  const enSrc = readFileSync(new URL('../src/locales/en.ts', import.meta.url), 'utf8')
  const searchSrc = readFileSync(new URL('../src/views/Search.vue', import.meta.url), 'utf8')

  assert.match(panelSrc, /:placeholder="t\('settings\.cloud115\.strmStripPrefixPlaceholder'\)"/)
  assert.match(zhSrc, /strmStripPrefixPlaceholder:\s*'\/云下载'/)
  assert.match(enSrc, /strmStripPrefixPlaceholder:\s*'\/Cloud Downloads'/)
  assert.match(searchSrc, /window\.addEventListener\?\.\('focus', loadPluginTargets\)/)
  assert.match(searchSrc, /window\.removeEventListener\?\.\('focus', loadPluginTargets\)/)
  assert.match(searchSrc, /window\.addEventListener\?\.\('keydown', handleSearchModalKeydown\)/)
  assert.match(searchSrc, /window\.removeEventListener\?\.\('keydown', handleSearchModalKeydown\)/)
})
