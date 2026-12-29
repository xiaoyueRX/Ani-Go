import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { parse } from 'vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const lineCount = (src) => src.replace(/\r\n/g, '\n').trimEnd().split('\n').length
const stripHtmlComments = (s) => s.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = (s) => /[\u4e00-\u9fff]/.test(s)
const collectLeafKeys = (obj, prefix = '') => {
  const out = []
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...collectLeafKeys(v, p))
    else out.push(p)
  }
  return out.sort()
}

test('Phase 53A: NotificationChannelFields 拆分瘦身 (<115L) 并统一迁移 v2-input-sm', () => {
  const fieldsRel = 'src/components/notification/NotificationChannelFields.vue'
  const webhookRel = 'src/components/notification/NotificationWebhookFields.vue'
  const barkRel = 'src/components/notification/NotificationBarkFields.vue'
  const modalRel = 'src/components/notification/NotificationEditorModal.vue'
  const cssRel = 'src/style.css'

  const fields = read(fieldsRel)
  const webhook = read(webhookRel)
  const bark = read(barkRel)
  const modal = read(modalRel)
  const css = read(cssRel)

  assert.ok(lineCount(fields) < 115, `NotificationChannelFields.vue 应 <115L，当前 ${lineCount(fields)}L`)
  assert.ok(lineCount(webhook) <= 90, `NotificationWebhookFields.vue 应 <=90L，当前 ${lineCount(webhook)}L`)
  assert.ok(lineCount(bark) <= 65, `NotificationBarkFields.vue 应 <=65L，当前 ${lineCount(bark)}L`)

  assert.match(css, /\.v2-input-sm\s*\{/)
  assert.ok(fields.includes('<NotificationWebhookFields'))
  assert.ok(fields.includes('<NotificationBarkFields'))
  assert.ok(webhook.includes('flex-col sm:flex-row'))
  assert.ok(webhook.includes('defineProps<{ ctx: any }>()'))
  assert.ok(bark.includes('defineProps<{ ctx: any }>()'))

  for (const [rel, src] of [
    [fieldsRel, fields],
    [webhookRel, webhook],
    [barkRel, bark],
    [modalRel, modal],
  ]) {
    assert.ok(!src.includes('input-bordered'), `${rel} 不应残留 input-bordered`)
    assert.ok(src.includes('v2-input v2-input-sm'), `${rel} 应使用 v2-input v2-input-sm`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
})

test('Phase 53A: LayoutDesktopNav 拆分瘦身 (<150L) 并抽离 LayoutUserMenu 与补齐 a11y', () => {
  const navRel = 'src/components/v2/LayoutDesktopNav.vue'
  const menuRel = 'src/components/v2/LayoutUserMenu.vue'
  const drawerRel = 'src/components/v2/LayoutMobileDrawer.vue'
  const layoutRel = 'src/views/Layout.vue'
  const searchBarRel = 'src/components/search/SearchSourceBar.vue'

  const nav = read(navRel)
  const menu = read(menuRel)
  const drawer = read(drawerRel)
  const layout = read(layoutRel) + '\n' + read('src/components/v2/LayoutMobileHeader.vue')
  const searchBar = read(searchBarRel)

  assert.ok(lineCount(nav) < 150, `LayoutDesktopNav.vue 应 <150L，当前 ${lineCount(nav)}L`)
  assert.ok(lineCount(menu) <= 90, `LayoutUserMenu.vue 应 <=90L，当前 ${lineCount(menu)}L`)

  assert.match(nav, /<nav\b/)
  assert.doesNotMatch(nav, /<header\b/)
  assert.match(nav, /:title="t\('nav\.engineOnline'\)"/)
  assert.match(nav, /:aria-label="t\('nav\.commandPalette'\)"/)
  assert.match(nav, /:aria-label="locale === 'zh' \? 'English' : '中文'"/)
  assert.ok(nav.includes('<LayoutUserMenu'))

  assert.ok(menu.includes('data-user-menu'))
  assert.match(menu, /:aria-expanded="isUserMenuOpen"/)
  assert.match(menu, /aria-haspopup="menu"/)
  for (const ev of ['toggle-user-menu', 'close-user-menu', 'avatar-error', 'logout']) {
    assert.ok(menu.includes(`'${ev}'`), `LayoutUserMenu.vue 缺少事件 ${ev}`)
  }

  assert.ok(!drawer.includes('aria-label="Close"'), 'LayoutMobileDrawer 不应残留硬编码 aria-label="Close"')
  assert.ok(drawer.includes(`:aria-label="t('common.close')"`))
  assert.match(layout, /:aria-expanded="isDrawerOpen"/)

  const closeAriaMatches = searchBar.match(/:aria-label="\$t\('common\.close'\)"/g) || []
  assert.ok(closeAriaMatches.length >= 2, `SearchSourceBar.vue 至少 2 个关闭按钮应补齐 :aria-label="$t('common.close')"，当前 ${closeAriaMatches.length}`)

  const menuTpl = parse(menu).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(menuTpl)), false, 'LayoutUserMenu.vue 模板不得含硬编码中文')
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
