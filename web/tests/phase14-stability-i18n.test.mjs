import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = dirname(fileURLToPath(import.meta.url))
const root = resolve(__dirname, '..')

const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

function extractTemplate(src) {
  const m = src.match(/<template>([\s\S]*?)<\/template>/)
  return m ? m[1] : ''
}

function stripHtmlComments(tpl) {
  return tpl.replace(/<!--[\s\S]*?-->/g, '')
}

test('Phase 14: Login.vue uses responsive width w-full max-w-[390px] for 375px screens', () => {
  const login = read('src/views/Login.vue')
  assert.ok(login.includes('w-full max-w-[390px]'), 'Login card must use w-full max-w-[390px]')
  assert.ok(!/(?<![a-z-])w-\[390px\]/.test(login), 'Login card must not use fixed w-[390px]')
})

test('Phase 14: AutoWashPanel & NotificationCenterPanel templates have zero hardcoded Chinese', () => {
  for (const rel of [
    'src/components/AutoWashPanel.vue',
    'src/components/NotificationCenterPanel.vue',
  ]) {
    const tpl = stripHtmlComments(extractTemplate(read(rel)))
    const matches = tpl.match(/[\u4e00-\u9fff]+/g) || []
    assert.deepEqual(matches, [], `${rel} template must not contain hardcoded Chinese, found: ${matches.join(', ')}`)
  }
})

test('Phase 14: AutoWashPanel, NotificationCenterPanel, MediaSyncCleanupPanel include retry buttons and empty states', () => {
  const wash = read('src/components/AutoWashPanel.vue') + '\n' + read('src/components/AutoWashStates.vue')
  assert.ok(wash.includes('auto-wash-config-retry'), 'AutoWashPanel must have config retry button')
  assert.ok(wash.includes('auto-wash-audits-retry'), 'AutoWashPanel must have audits retry button')
  assert.ok(wash.includes("t('settings.washTab.auditEmpty')"), 'AutoWashPanel must render audit empty state')
  assert.ok(wash.includes("t('settings.washTab.rulesEmpty')"), 'AutoWashPanel must render rules empty state')

  const notify = read('src/components/NotificationCenterPanel.vue')
  assert.ok(notify.includes('data-testid="notify-center-retry"'), 'NotificationCenterPanel must have retry button')
  assert.ok(notify.includes("t('notifyCenter.emptyChannels')"), 'NotificationCenterPanel must render empty state')

  const sync = read('src/components/MediaSyncCleanupPanel.vue')
  assert.ok(sync.includes('data-testid="media-sync-retry"'), 'MediaSyncCleanupPanel must have retry button')
  assert.ok(sync.includes("$t('settings.syncCleanup.cleanupEmpty')"), 'MediaSyncCleanupPanel must render cleanup empty state')
})
