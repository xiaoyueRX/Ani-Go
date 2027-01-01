import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createSSRApp, ref } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { parse } from 'vue/compiler-sfc'
import { createI18n } from 'vue-i18n'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')

test('Phase 93B: PluginPanelActionList 任务列表 key 具备 file_id/name 回退且类型补齐 file_id', () => {
  const sfc = read('src/components/PluginPanelActionList.vue')
  const composable = read('src/composables/usePluginPanel.ts')
  assert.match(sfc, /file_id\?:\s*string/)
  assert.match(composable, /file_id\?:\s*string/)
  assert.match(sfc, /:key="task\.info_hash \|\| task\.file_id \|\| task\.name"/)
})

test('Phase 93B: PluginPanelActionList 支持 >10 条 .strm 导出结果展开与收起交互及双语 i18n', async () => {
  const tpl = parse(read('src/components/PluginPanelActionList.vue')).descriptor.template.content
  const items = Array.from({ length: 12 }, (_, idx) => ({
    cloud_path: `/anime/ep-${idx + 1}.mkv`,
    strm_path: `/tv/ep-${idx + 1}.strm`,
    status: 'generated',
  }))
  const tasks = [
    { info_hash: '', file_id: 'fid-1', name: 'Task A', status: 'completed', progress: 100 },
    { info_hash: '', file_id: 'fid-2', name: 'Task B', status: 'completed', progress: 100 },
  ]

  for (const locale of ['zh', 'en']) {
    const i18n = createI18n({ legacy: false, locale, messages: { zh, en } })
    const showAllStrmItems = ref(false)
    const render = () => renderToString(createSSRApp({
      template: tpl,
      setup() {
        return {
          actions: [{
            action: { id: 'tasks', label: 'Tasks', result: 'tasks' },
            result: { page: 1, page_count: 1, tasks },
          }],
          inputs: {},
          busy: false,
          activeActionId: '',
          isCloud115: true,
          official: true,
          strmBusy: false,
          strmNotice: '',
          strmError: '',
          strmExportResult: { items },
          showAllStrmItems,
          t: i18n.global.t,
          label: (v) => (i18n.global.te(v) ? i18n.global.t(v) : v),
          copy: (k) => i18n.global.t('settings.pluginPanel.' + k),
          emit: () => {},
        }
      },
    }).use(i18n))

    const collapsedHtml = await render()
    assert.match(collapsedHtml, /Task A/)
    assert.match(collapsedHtml, /Task B/)
    assert.match(collapsedHtml, /ep-10\.strm/)
    assert.doesNotMatch(collapsedHtml, /ep-11\.strm/)
    assert.match(collapsedHtml, /data-testid="strm-toggle-all-btn"/)
    if (locale === 'zh') {
      assert.match(collapsedHtml, /展开全部 12 条/)
    } else {
      assert.match(collapsedHtml, /Show all 12 items/)
    }

    showAllStrmItems.value = true
    const expandedHtml = await render()
    assert.match(expandedHtml, /ep-11\.strm/)
    assert.match(expandedHtml, /ep-12\.strm/)
    if (locale === 'zh') {
      assert.match(expandedHtml, /收起至前 10 条/)
    } else {
      assert.match(expandedHtml, /Collapse to first 10/)
    }
  }
})
