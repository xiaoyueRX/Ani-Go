import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'

const webRoot = path.resolve(import.meta.dirname, '..')
const read = (rel) => fs.readFileSync(path.join(webRoot, rel), 'utf8')

function extractSectionKeys(source, sectionName) {
  const re = new RegExp(`\\b${sectionName}:\\s*\\{([\\s\\S]*?)\\n  \\},`)
  const match = source.match(re)
  assert.ok(match, `missing section ${sectionName}`)
  const keys = []
  for (const line of match[1].split('\n')) {
    const m = line.match(/^\s{4}([a-zA-Z0-9_]+):\s*(.+),?\s*$/)
    if (m) {
      keys.push(m[1])
      assert.ok(m[2].trim().length > 0, `empty value for ${sectionName}.${m[1]}`)
    }
  }
  return keys.sort()
}

test('Phase 5 i18n sections themePanel and wizardP5 are symmetric between zh.ts and en.ts', () => {
  const zh = read('src/locales/zh.ts')
  const en = read('src/locales/en.ts')

  for (const section of ['themePanel', 'wizardP5']) {
    const zhKeys = extractSectionKeys(zh, section)
    const enKeys = extractSectionKeys(en, section)
    assert.ok(zhKeys.length >= 10, `${section} should have >=10 keys`)
    assert.deepEqual(zhKeys, enKeys, `${section} keys must match symmetrically`)
  }
})

test('OnboardingModal adds Escape handler and uses i18n wizardP5 keys', () => {
  const src = read('src/components/OnboardingModal.vue') + '\n' + read('src/composables/useOnboardingWizard.ts')
  assert.match(src, /addEventListener\?\.\("keydown",\s*handleWizardKeydown\)/)
  assert.match(src, /removeEventListener\?\.\("keydown",\s*handleWizardKeydown\)/)
  assert.match(src, /e\.key\s*===\s*"Escape"/)
  assert.match(src, /wizardP5\.passwordTooShort/)
  assert.match(src, /wizardP5\.passwordMismatch/)
  assert.match(src, /wizardP5\.initSuccess/)
  assert.doesNotMatch(src, /新密码不能少于 6 位/)
  assert.doesNotMatch(src, /两次输入的密码不一致/)
})

test('ThemeAppearancePanel replaces native confirm() with in-app modal and Escape close', () => {
  const src = read('src/components/v2/ThemeAppearancePanel.vue') + '\n' + read('src/components/v2/ThemeRemoveConfirmModal.vue')
  assert.doesNotMatch(src, /\bconfirm\s*\(/)
  assert.match(src, /pendingRemovePack/)
  assert.match(src, /themePanel\.removeConfirmTitle/)
  assert.match(src, /themePanel\.removeConfirmBtn/)
  assert.match(src, /addEventListener\?\.\('keydown',\s*handleThemePanelKeydown\)/)
  assert.match(src, /removeEventListener\?\.\('keydown',\s*handleThemePanelKeydown\)/)
  assert.match(src, /e\.key\s*===\s*'Escape'/)
})

test('Search.vue and Layout.vue handle Escape close for modals and drawer', () => {
  const search = read('src/views/Search.vue')
  assert.match(search, /handleSearchModalKeydown/)
  assert.match(search, /searchSubgroupPromptMode\.value\s*=\s*null/)
  assert.match(search, /closeGroups\(\)/)
  assert.match(search, /removeEventListener\?\.\('keydown',\s*handleSearchModalKeydown\)/)

  const layout = read('src/views/Layout.vue')
  assert.match(layout, /handleLayoutKeydown/)
  assert.match(layout, /isDrawerOpen\.value/)
  assert.match(layout, /closeDrawer\(\)/)
  assert.match(layout, /removeEventListener\?\.\('keydown',\s*handleLayoutKeydown\)/)
})
