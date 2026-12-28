import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = dirname(fileURLToPath(import.meta.url))
const readWeb = (rel) => readFileSync(resolve(__dirname, '..', rel), 'utf8')
const countLines = (src) => src.split('\n').length

test('Phase 46: OnboardingModal.vue <= 130L with extracted composable & security step', () => {
  const modal = readWeb('src/components/OnboardingModal.vue')
  const comp = readWeb('src/composables/useOnboardingWizard.ts')
  const sec = readWeb('src/components/onboarding/OnboardingSecurityStep.vue')

  assert.ok(countLines(modal) <= 130, `OnboardingModal.vue should be <= 130 lines, got ${countLines(modal)}`)
  assert.ok(modal.includes('useOnboardingWizard'))
  assert.ok(modal.includes('OnboardingSecurityStep'))
  assert.ok(comp.includes('STORAGE_KEY = "ani-go-setup-wizard-dismissed"'))
  assert.ok(comp.includes('probeRevision'))
  assert.ok(comp.includes('redirectTimer'))
  assert.ok(comp.includes('!saving.value'))
  for (const tid of ['wizard-loading', 'wizard-init-error', 'wizard-retry-btn', 'wizard-empty']) {
    assert.ok(modal.includes(`data-testid="${tid}"`), `missing data-testid ${tid}`)
  }
  assert.ok(sec.includes('update:newPassword') && sec.includes('update:confirmPassword') && sec.includes('update:keepDefaultPassword'))
})

test('Phase 46: SettingsPluginsTab.vue <= 180L with extracted PluginImportModal', () => {
  const tab = readWeb('src/components/settings/SettingsPluginsTab.vue')
  const modal = readWeb('src/components/settings/PluginImportModal.vue')

  assert.ok(countLines(tab) <= 180, `SettingsPluginsTab.vue should be <= 180 lines, got ${countLines(tab)}`)
  assert.ok(tab.includes('<PluginImportModal :ctx="ctx" />'))
  assert.ok(modal.includes('<fieldset :disabled="ctx.pluginSaving"'))
  assert.ok(modal.includes('accept=".json,application/json"'))
  assert.ok(modal.includes(':aria-label="$t(\'settings.plugins.cancel\')"'))
  assert.ok(modal.includes('ctx.pluginModalTab') && modal.includes('ctx.pluginForm') && modal.includes('ctx.pluginJsonText') && modal.includes('ctx.pluginJsonError'))
})

test('Phase 46: SubscriptionEpisodeTable adds mobile right-side scroll fade hint', () => {
  const tbl = readWeb('src/components/subscription/SubscriptionEpisodeTable.vue')
  assert.match(tbl, /bg-gradient-to-l[\s\S]*sm:hidden/)
  assert.ok(tbl.includes('aria-hidden="true"'))
  assert.ok(tbl.includes('overflow-x-auto'))
})
