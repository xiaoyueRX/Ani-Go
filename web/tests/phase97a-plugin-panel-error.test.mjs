import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { createSSRApp } from 'vue'
import { parse } from 'vue/compiler-sfc'
import { renderToString } from 'vue/server-renderer'
import { createI18n } from 'vue-i18n'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'
import { view } from './view.mjs'

const panel = 'components/PluginPanel'
const submit = {
  id: 'submit',
  label: 'settings.cloud115.submit',
  result: 'message',
  input: { key: 'magnet', label: 'settings.cloud115.magnet', format: 'magnet' },
}
const list = { id: 'tasks', label: 'settings.cloud115.tasks', result: 'tasks' }
const plugin = {
  id: 'cloud-115',
  is_builtin: true,
  origin: 'official',
  panel: { actions: [submit, list] },
}

async function mountPanel(request) {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
  const { component } = view(panel, request, {
    props: { plugin },
    translate: (key, params) => (params ? i18n.global.t(key, { ...params }) : i18n.global.t(key)),
    translationExists: i18n.global.te,
  })
  const template = parse(readFileSync(new URL('../src/' + panel + '.vue', import.meta.url), 'utf8')).descriptor.template
  component.markup = async (locale = 'zh') => {
    i18n.global.locale.value = locale
    return renderToString(createSSRApp({
      components: {
        PluginPanelActionList: { template: '<div />' },
        PluginPanelCredentialCard: { template: '<div />' },
        Cloud115StrmConfigCard: { template: '<div />' },
      },
      template: template.content,
      setup: () => ({ ...component, plugin, t: i18n.global.t }),
    }).use(i18n))
  }
  return component
}

test('usePluginPanel 优先展示脱敏后的后端 error 文案，无内容时回退 i18n', async () => {
  const axiosErr = (status, data) => Object.assign(new Error('Request failed'), {
    isAxiosError: true,
    response: { status, data },
  })

  const c = await mountPanel({
    post: async () => {
      throw axiosErr(502, {
        error: '115 网关异常 http://u:p@10.0.0.8:8080 read tcp 10.0.0.2:1234->10.0.0.8:8080 token=abc',
      })
    },
  })

  await c.execute(list, 1)
  assert.equal(c.errorFromAction.value, true)
  assert.match(c.error.value, /115 网关异常/)
  assert.doesNotMatch(c.error.value, /u:p@|10\.0\.0\.2|token=abc/)
  assert.match(c.error.value, /<redacted-conn>/)
  const html = await c.markup('zh')
  assert.match(html, /115 网关异常/)
  assert.doesNotMatch(html, /settings\.pluginPanel\./)

  const cFallback = await mountPanel({
    post: async () => {
      throw axiosErr(500, {})
    },
  })
  await cFallback.execute(list, 1)
  assert.equal(cFallback.errorFromAction.value, false)
  assert.equal(cFallback.error.value, 'loadFailed')
  assert.match(await cFallback.markup('zh'), /无法读取任务/)
  assert.match(await cFallback.markup('en'), /Could not load tasks/)
})
