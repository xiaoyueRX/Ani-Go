import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')

function leafKeys(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj || {})) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      out.push(...leafKeys(v, full))
    } else {
      out.push(full)
    }
  }
  return out.sort()
}

test('Phase 7 Layout splits 4 subcomponents and enforces desktop/mobile contracts', () => {
  const layout = read('src/views/Layout.vue') + '\n' + read('src/components/v2/LayoutMobileHeader.vue') + '\n' + read('src/components/v2/LayoutFloatingOverlays.vue')
  const desktopNav = read('src/components/v2/LayoutDesktopNav.vue')
  const mobileDrawer = read('src/components/v2/LayoutMobileDrawer.vue')
  const alertBanners = read('src/components/v2/LayoutAlertBanners.vue')
  const updateCard = read('src/components/v2/LayoutUpdateCard.vue')

  assert.match(layout, /<LayoutDesktopNav\b/)
  assert.match(layout, /<LayoutMobileDrawer\b/)
  assert.match(layout, /<LayoutAlertBanners\b/)
  assert.match(layout, /<LayoutUpdateCard\b/)

  // Desktop bar must use <nav>, never <header>
  assert.match(desktopNav, /<nav\b/)
  assert.doesNotMatch(desktopNav, /<header\b/)

  // Mobile header is unique in Layout.vue and version badge truncates safely
  const headerMatches = layout.match(/<header\b/g) || []
  assert.equal(headerMatches.length, 1, 'Layout.vue must have exactly one <header> (mobile)')
  assert.match(layout, /min-w-0 max-w-\[110px\] truncate/)

  // Footer keeps full span.font-mono version
  assert.match(layout, /<footer[\s\S]*?<span[^>]*font-mono[^>]*>\{\{\s*currentVersion\s*\}\}<\/span>[\s\S]*?<\/footer>/)

  // Mobile drawer keeps opaque surface background and renders nav (which includes /settings)
  assert.ok(mobileDrawer.includes('bg-[var(--v2-surface)]'))
  assert.match(layout, /path:\s*'\/settings'/)

  // Toast and LayoutUpdateCard share the same stacked container to prevent 375px overlap
  const stackMatch = layout.match(/data-testid="layout-floating-stack"[\s\S]*?<LayoutUpdateCard\b/)
  assert.ok(stackMatch, 'LayoutUpdateCard must sit inside the shared layout-floating-stack container')
  assert.ok(!updateCard.includes('fixed bottom-20'), 'LayoutUpdateCard must not use its own fixed bottom-20 positioning')
})

test('Phase 7 nav and updateCard i18n keys are symmetric between zh.ts and en.ts', () => {
  const zhNavKeys = leafKeys(zh.nav, 'nav')
  const enNavKeys = leafKeys(en.nav, 'nav')
  assert.deepEqual(zhNavKeys, enNavKeys)
  assert.ok(zhNavKeys.includes('nav.updateCard.title'))
  assert.ok(zhNavKeys.includes('nav.defaultPwdAlert'))
})
