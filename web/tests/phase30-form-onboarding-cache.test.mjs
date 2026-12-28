import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

const __dirname = dirname(fileURLToPath(import.meta.url))
const readWeb = (rel) => readFileSync(resolve(__dirname, '..', rel), 'utf8')
const countLines = (src) => src.split('\n').length

function findHardcodedChinese(source) {
  const hits = []
  const lines = source.split('\n')
  for (let i = 0; i < lines.length; i++) {
    const trimmed = lines[i].trim()
    if (
      trimmed.startsWith('//') ||
      trimmed.startsWith('/*') ||
      trimmed.startsWith('*') ||
      trimmed.startsWith('<!--')
    ) {
      continue
    }
    if (/[\u4e00-\u9fff]/.test(lines[i])) {
      hits.push(`L${i + 1}: ${trimmed}`)
    }
  }
  return hits
}

function loadLocaleObject(relPath) {
  const code = readWeb(relPath)
  const { outputText } = ts.transpileModule(code, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      esModuleInterop: true,
    },
  })
  const exportsObj = {}
  runInNewContext(outputText, { exports: exportsObj, module: { exports: exportsObj } })
  return exportsObj.default
}

function collectLeafKeys(obj, prefix = '') {
  const keys = []
  for (const [k, v] of Object.entries(obj)) {
    const path = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      keys.push(...collectLeafKeys(v, path))
    } else {
      keys.push(path)
    }
  }
  return keys.sort()
}

test('Phase 30: SubscriptionForm.vue < 310L and preserves contracts & lifecycle cleanup', () => {
  const formSrc = readWeb('src/views/SubscriptionForm.vue')
  const compSrc = readWeb('src/composables/useSubscriptionFormPreviews.ts')
  const panelSrc = readWeb('src/components/subscription/SubscriptionRssPreviewPanel.vue')

  const formLines = countLines(formSrc)
  assert.ok(formLines < 310, `SubscriptionForm.vue should be < 310 lines, got ${formLines}`)

  const formStateSrc = readWeb('src/composables/useSubscriptionFormState.ts')
  const formFieldsSrc = readWeb('src/components/subscription/SubscriptionFormFields.vue')
  const combinedFormSrc = formSrc + '\n' + formStateSrc + '\n' + formFieldsSrc
  assert.ok(combinedFormSrc.includes('useSubscriptionFormPreviews'), 'SubscriptionForm should use useSubscriptionFormPreviews')
  assert.ok(formSrc.includes('SubscriptionRssPreviewPanel'), 'SubscriptionForm should mount SubscriptionRssPreviewPanel')
  assert.ok(formSrc.includes('animate-pulse'), 'SubscriptionForm should show animate-pulse skeleton on organizePreviewLoading')
  assert.ok(combinedFormSrc.includes('value="剧场版"') && combinedFormSrc.includes('value="特别篇"'), 'Chinese anime_type values must stay intact')
  assert.match(combinedFormSrc, /anime_type/, 'anime_type contract comment must stay intact')

  for (const sym of ['RSSPreviewItem', 'RSSPreviewResponse', 'OrganizePreviewResult', 'isValidHttpUrl', 'handlePreviewRSS', 'scheduleOrganizePreview', 'cleanupPreviews']) {
    assert.ok(compSrc.includes(sym), `useSubscriptionFormPreviews.ts should include ${sym}`)
  }
  assert.ok(compSrc.includes('onUnmounted(cleanupPreviews)'), 'useSubscriptionFormPreviews should clean up on unmount')
  assert.ok(panelSrc.includes('min-w-0 sm:min-w-44'), 'RSS preview panel should keep 375px safe title width')
  assert.ok(panelSrc.includes('flex flex-wrap items-center gap-1 shrink-0'), 'RSS preview panel should allow wrapping badges')
})

test('Phase 30: OnboardingModal.vue < 260L and preserves all wizard invariants & responsive grids', () => {
  const modalSrc = readWeb('src/components/OnboardingModal.vue')
  const compSrc = readWeb('src/composables/useOnboardingWizard.ts')
  const combinedSrc = modalSrc + '\n' + compSrc
  const storageSrc = readWeb('src/components/onboarding/OnboardingStorageStep.vue')
  const dlSrc = readWeb('src/components/onboarding/OnboardingDownloaderStep.vue')
  const sourceSrc = readWeb('src/components/onboarding/OnboardingSourceSummaryStep.vue')

  const modalLines = countLines(modalSrc)
  assert.ok(modalLines < 260, `OnboardingModal.vue should be < 260 lines, got ${modalLines}`)

  for (const inv of [
    'handleWizardKeydown',
    'wizardP5.passwordTooShort',
    'wizardP5.passwordMismatch',
    'wizardP5.initSuccess',
    'data-testid="wizard-loading"',
    'data-testid="wizard-init-error"',
    'data-testid="wizard-retry-btn"',
    'data-testid="wizard-empty"',
    'animate-pulse',
    'redirectTimer',
    'clearTimeout(redirectTimer)',
    'finishSetup',
    'testDownloader',
  ]) {
    assert.ok(combinedSrc.includes(inv), `OnboardingModal + useOnboardingWizard must preserve ${inv}`)
  }

  assert.ok(storageSrc.includes("applyPreset('fnos')") && storageSrc.includes("applyPreset('windows')"), 'Storage step should provide 4 presets')
  assert.ok(dlSrc.includes('grid-cols-1 min-[360px]:grid-cols-3 gap-2'), 'Downloader step should preserve 360px grid')
  assert.ok(dlSrc.includes('grid-cols-1 sm:grid-cols-2 gap-3'), 'Downloader credentials row should be responsive on 375px')
  assert.ok(sourceSrc.includes('step === 3'), 'Source/Summary step should branch on step 3 vs 4')
})

test('Phase 30: CacheStatsCard supports low-hit alert (N>=20 && <35%) and stale_hits display', () => {
  const src = [readWeb('src/components/v2/CacheStatsCard.vue'), readWeb('src/components/v2/CacheLayerCard.vue'), readWeb('src/components/v2/cacheStatsFormat.ts')].join(' ')
  assert.match(src, /hits\s*\+\s*layer\.misses\s*>=\s*20\s*&&\s*layer\.hit_rate\s*<\s*35/, 'low hit rate guard should require >=20 samples and <35% hit rate')
  assert.ok(src.includes('bg-red-500/80'), 'low hit rate should use bg-red-500/80 progress bar')
  assert.ok(src.includes("t('cacheStats.lowHitRate')"), 'low hit rate badge should use i18n key')
  assert.ok(src.includes('stale_hits') && src.includes("t('cacheStats.staleHits')"), 'CacheStatsCard should display stale_hits when > 0')
})

test('Phase 30: zh.ts & en.ts 100% leaf-key symmetric, zero hardcoded Chinese in new files, zero private IPs', () => {
  const zhObj = loadLocaleObject('src/locales/zh.ts')
  const enObj = loadLocaleObject('src/locales/en.ts')
  const zhKeys = collectLeafKeys(zhObj)
  const enKeys = collectLeafKeys(enObj)
  assert.deepEqual(zhKeys, enKeys, 'zh.ts and en.ts must have 100% symmetric leaf keys')

  const newFiles = [
    'src/composables/useSubscriptionFormPreviews.ts',
    'src/components/subscription/SubscriptionRssPreviewPanel.vue',
    'src/components/onboarding/OnboardingStorageStep.vue',
    'src/components/onboarding/OnboardingDownloaderStep.vue',
    'src/components/onboarding/OnboardingSourceSummaryStep.vue',
    'src/components/OnboardingModal.vue',
    'src/components/v2/CacheStatsCard.vue',
  ]
  const privateIpRe = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/
  for (const rel of newFiles) {
    const src = readWeb(rel)
    assert.deepEqual(findHardcodedChinese(src), [], `Unexpected hardcoded Chinese in ${rel}`)
    assert.doesNotMatch(src, privateIpRe, `Unexpected private IP in ${rel}`)
  }
})
