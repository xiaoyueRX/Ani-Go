import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from 'vue/compiler-sfc'
import ts from 'typescript'
import { runInNewContext } from 'node:vm'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const hasChinese = text => /[\u4e00-\u9fff]/.test(text)
const stripHtmlComments = src => src.replace(/<!--[\s\S]*?-->/g, '')
const privateIPPattern = /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/

function loadLocaleObject(rel) {
  const src = read(rel)
  const { outputText } = ts.transpileModule(src, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  })
  const exports = {}
  runInNewContext(outputText, { exports })
  return exports.default
}

function collectLeafKeys(obj, prefix = '', out = new Set()) {
  for (const [k, v] of Object.entries(obj || {})) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      collectLeafKeys(v, key, out)
    } else {
      out.add(key)
    }
  }
  return out
}

test('Phase 29: SettingsPage.vue 瘦身 <350L，拆出 SettingsGenericSections.vue 且保留契约不变量', () => {
  const settingsSrc = read('src/views/SettingsPage.vue')
  const stateSrc = read('src/composables/useSettingsPageState.ts')
  const navSrc = read('src/components/settings/SettingsTabNav.vue')
  const settingsBundle = settingsSrc + '\n' + stateSrc + '\n' + navSrc + '\n' + read('src/components/settings/SettingsHeaderBanners.vue')
  const settingsLines = settingsSrc.trimEnd().split('\n').length
  assert.ok(settingsLines < 350, `SettingsPage.vue 应瘦身至 <350 行，当前 ${settingsLines}`)

  const genericRel = 'src/components/settings/SettingsGenericSections.vue'
  assert.ok(existsSync(new URL('../' + genericRel, import.meta.url)), `缺少 ${genericRel}`)
  const genericSrc = read(genericRel)
  assert.ok(genericSrc.includes('defineProps<{ ctx: SettingsContext }>()'), 'SettingsGenericSections.vue 应使用 defineProps<{ ctx: SettingsContext }>()')

  for (const marker of [
    "l.includes('插件')",
    './TV/Media/番剧',
    './TV/Media/剧场版',
    "from '../views/settingsTabs'",
    'buildSettingsTabGroups(t, isPluginActive)',
    'data-testid="settings-loading-skeleton"',
    'data-testid="settings-tab-skeleton"',
    'animate-pulse',
    'clearTabSwitchTimer()',
    'bg-gradient-to-r',
    'bg-gradient-to-l',
    'SettingsGenericSections',
    'SettingsMirrorsTab',
    'SettingsAiTab',
    'SettingsCustomRegexTab',
    'SettingsNotifyTab',
    'SettingsPluginsTab',
    'SettingsBackupTab',
    'SettingsLogsTab',
    'SettingsAccountTab',
  ]) {
    assert.ok(settingsBundle.includes(marker), `SettingsPage.vue 集合必须保留 ${marker}`)
  }

  const settingsTpl = parse(settingsSrc).descriptor.template?.content ?? ''
  const genericTpl = parse(genericSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(settingsTpl)), false, 'SettingsPage.vue 模板不得含硬编码中文')
  assert.equal(hasChinese(stripHtmlComments(genericTpl)), false, 'SettingsGenericSections.vue 模板不得含硬编码中文')
  assert.equal(privateIPPattern.test(settingsSrc), false, 'SettingsPage.vue 不得含私有 IP 字面量')
  assert.equal(privateIPPattern.test(genericSrc), false, 'SettingsGenericSections.vue 不得含私有 IP 字面量')
})

test('Phase 29: Schedule.vue 瘦身 <400L，拆出 useScheduleModal.ts 且完成沙箱映射与生命周期清理', () => {
  const scheduleSrc = read('src/views/Schedule.vue')
  const scheduleLines = scheduleSrc.trimEnd().split('\n').length
  assert.ok(scheduleLines < 400, `Schedule.vue 应瘦身至 <400 行，当前 ${scheduleLines}`)

  const modalRel = 'src/composables/useScheduleModal.ts'
  assert.ok(existsSync(new URL('../' + modalRel, import.meta.url)), `缺少 ${modalRel}`)
  const modalSrc = read(modalRel)
  assert.ok(modalSrc.includes('AbortController'), 'useScheduleModal.ts 应包含 AbortController')
  assert.ok(modalSrc.includes('abortModalGroups'), 'useScheduleModal.ts 应导出 abortModalGroups 清理方法')
  assert.ok(modalSrc.includes('.abort()'), 'useScheduleModal.ts 应调用 abort()')
  assert.equal(privateIPPattern.test(modalSrc), false, 'useScheduleModal.ts 不得含私有 IP 字面量')

  const viewTestHelper = read('tests/view.mjs')
  assert.ok(viewTestHelper.includes('../composables/useScheduleModal'), 'web/tests/view.mjs 应注册 ../composables/useScheduleModal')

  const scheduleBundle = scheduleSrc + '\n' + read('src/components/schedule/ScheduleToolbar.vue') + '\n' + read('src/components/schedule/ScheduleSkeleton.vue')
  for (const marker of [
    '<ScheduleWeekdayStrip',
    '<ScheduleSubgroupModals',
    '<ScheduleDetailModal',
    'selectedItem',
    'resolveSubscribedId',
    'subgroupPromptMode',
    'handleScheduleModalKeydown',
    "e.key !== 'Escape'",
    'fetchSchedule(false, true)',
    'v-for="j in 6"',
    'max-w-full',
    'truncate',
    'flex-col sm:flex-row',
    'abortModalGroups()',
  ]) {
    assert.ok(scheduleBundle.includes(marker), `Schedule.vue 必须保留 ${marker}`)
  }

  const scheduleTpl = parse(scheduleSrc).descriptor.template?.content ?? ''
  assert.equal(hasChinese(stripHtmlComments(scheduleTpl)), false, 'Schedule.vue 模板不得含硬编码中文')
  assert.equal(privateIPPattern.test(scheduleSrc), false, 'Schedule.vue 不得含私有 IP 字面量')
})

test('Phase 29: zh.ts 与 en.ts 叶子键 100% 对称且保留 settings.p4 与 settings.tabs.relay', () => {
  const zhObj = loadLocaleObject('src/locales/zh.ts')
  const enObj = loadLocaleObject('src/locales/en.ts')
  const zhKeys = collectLeafKeys(zhObj)
  const enKeys = collectLeafKeys(enObj)
  const onlyZh = [...zhKeys].filter(k => !enKeys.has(k))
  const onlyEn = [...enKeys].filter(k => !zhKeys.has(k))
  assert.deepEqual(onlyZh, [], `zh.ts 存在 en.ts 缺失的键: ${onlyZh.join(', ')}`)
  assert.deepEqual(onlyEn, [], `en.ts 存在 zh.ts 缺失的键: ${onlyEn.join(', ')}`)

  assert.ok(zhObj?.settings?.p4 && enObj?.settings?.p4, '必须保留 settings.p4 国际化键组')
  assert.ok(zhObj?.settings?.tabs?.relay && enObj?.settings?.tabs?.relay, '必须保留 settings.tabs.relay 国际化键')
})
