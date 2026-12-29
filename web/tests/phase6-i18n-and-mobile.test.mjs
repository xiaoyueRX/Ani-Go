import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const readSrc = rel => readFileSync(new URL('../src/' + rel, import.meta.url), 'utf8')

test('Phase 6 i18n namespaces are symmetric between zh and en', () => {
  for (const ns of ['ruleEditor', 'commandPalette', 'loginP6', 'downloadsP6']) {
    assert.ok(zh[ns] && typeof zh[ns] === 'object', `zh.${ns} missing`)
    assert.ok(en[ns] && typeof en[ns] === 'object', `en.${ns} missing`)
    const zhKeys = Object.keys(zh[ns]).sort()
    const enKeys = Object.keys(en[ns]).sort()
    assert.deepEqual(zhKeys, enKeys, `Key mismatch in namespace ${ns}`)
    for (const k of zhKeys) {
      assert.equal(typeof zh[ns][k], 'string', `zh.${ns}.${k} must be string`)
      assert.equal(typeof en[ns][k], 'string', `en.${ns}.${k} must be string`)
      assert.ok(zh[ns][k].trim().length > 0, `zh.${ns}.${k} must not be empty`)
      assert.ok(en[ns][k].trim().length > 0, `en.${ns}.${k} must not be empty`)
    }
  }
})

test('SubscriptionRuleEditor, CommandPalette, Login, and Downloads remove hardcoded template Chinese', () => {
  const cjk = /[\u4e00-\u9fff]/
  const targets = [
    'components/v2/SubscriptionRuleEditor.vue',
    'components/v2/CommandPalette.vue',
    'views/Login.vue',
    'views/Downloads.vue',
  ]
  for (const rel of targets) {
    const src = readSrc(rel)
    const tmplStart = src.indexOf('<template>')
    const tmplEnd = src.lastIndexOf('</template>')
    assert.ok(tmplStart !== -1 && tmplEnd > tmplStart, `Missing template in ${rel}`)
    const templateLines = src.slice(tmplStart, tmplEnd).split('\n')
    const offenders = templateLines.filter(line => {
      const s = line.trim()
      if (!s || s.startsWith('<!--')) return false
      return cjk.test(s)
    })
    assert.deepEqual(offenders, [], `Found hardcoded CJK in ${rel} template:\n${offenders.join('\n')}`)
  }
})

test('CommandPalette and Downloads modals support Escape closing', () => {
  const cp = readSrc('components/v2/CommandPalette.vue') + '\n' + readSrc('composables/useFocusTrap.ts')
  assert.match(cp, /e\.key\s*===\s*'Escape'/)
  assert.match(cp, /emit\('close'\)/)

  const dl = readSrc('views/Downloads.vue') + '\n' + readSrc('components/downloads/DownloadsDialogs.vue')
  assert.match(dl, /<DownloadDeleteDialog\b/)
  assert.match(dl, /<DownloadAddDialog\b/)
  const delDlg = readSrc('components/downloads/DownloadDeleteDialog.vue')
  const addDlg = readSrc('components/downloads/DownloadAddDialog.vue')
  assert.match(delDlg, /<dialog[^>]*ref="deleteDialog"[^>]*@cancel=/)
  assert.match(addDlg, /<dialog[^>]*ref="addDialog"[^>]*@cancel=/)
})

test('Downloads transfer rows wrap cleanly at 375px and enforce >=36px action buttons', () => {
  const dl = readSrc('views/Downloads.vue') + '\n' + readSrc('components/downloads/DownloadTaskList.vue') + '\n' + readSrc('components/downloads/DownloadTaskRow.vue') + '\n' + readSrc('components/downloads/DownloadTaskRowActions.vue')
  const actionMatches = dl.match(/min-w-\[36px\]\s+min-h-\[36px\]/g) || []
  assert.equal(actionMatches.length, 3, 'Expected resume, pause, and delete buttons to enforce >=36px hit target')
  assert.doesNotMatch(dl, /v2-btn-sm w-7 h-7/, 'No 28px transfer action buttons should remain')
  assert.match(dl, /flex items-center gap-2 flex-wrap justify-between sm:justify-end sm:shrink-0/)
})
