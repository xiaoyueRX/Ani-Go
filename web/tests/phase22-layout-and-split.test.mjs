import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = dirname(fileURLToPath(import.meta.url))
const readWeb = (rel) => readFileSync(resolve(__dirname, '..', rel), 'utf8')

test('Phase 22: Layout.vue tracks and clears showToast timers on unmount', () => {
  const layoutSrc = readWeb('src/views/Layout.vue')
  const shellSrc = readWeb('src/composables/useLayoutShell.ts')
  assert.match(shellSrc, /const toastTimers = new Set<number>\(\)/, 'toastTimers Set should exist')
  assert.match(shellSrc, /window\.setTimeout\(/, 'showToast should use window.setTimeout')
  assert.match(shellSrc, /toastTimers\.add\(timerId\)/, 'showToast should register timerId')
  assert.match(shellSrc, /toastTimers\.delete\(timerId\)/, 'timer callback should unregister timerId')
  assert.match(shellSrc, /clearToastTimers\(\)[\s\S]*window\.clearTimeout\(timerId\)[\s\S]*toastTimers\.clear\(\)/, 'clearToastTimers should clear all pending toast timers')
  assert.match(layoutSrc, /onUnmounted\([\s\S]*unbindShellListeners\(\)/, 'onUnmounted should call unbindShellListeners')
})

test('Phase 22: SubscriptionForm.vue prevents 375px squeeze and documents Chinese anime_type contract', () => {
  const src = readWeb('src/views/SubscriptionForm.vue') + '\n' + readWeb('src/components/subscription/SubscriptionFormFields.vue')
  const combined = src + '\n' + readWeb('src/components/subscription/SubscriptionRssPreviewPanel.vue')
  assert.ok(combined.includes('min-w-0 sm:min-w-44'), 'title should relax min-w-44 on narrow screens')
  assert.ok(combined.includes('flex flex-wrap items-center gap-1 shrink-0'), 'badge row should allow wrapping')
  assert.ok(src.includes('value="剧场版"') && src.includes('value="特别篇"'), 'backend-compatible Chinese option values should be preserved')
  assert.match(src, /anime_type/, 'comment should document backend anime_type contract')
})

test('Phase 22: Schedule.vue extracts core data/filter logic into useScheduleData.ts', () => {
  const scheduleSrc = readWeb('src/views/Schedule.vue')
  const composableSrc = readWeb('src/composables/useScheduleData.ts')

  assert.match(scheduleSrc, /from '\.\.\/composables\/useScheduleData'/, 'Schedule.vue should import useScheduleData')
  assert.match(scheduleSrc, /useScheduleData<TorrentItem>\(/, 'Schedule.vue should mount useScheduleData')
  assert.ok(!scheduleSrc.includes('async function fetchSchedule('), 'fetchSchedule should be moved out of Schedule.vue')
  assert.ok(!scheduleSrc.includes('async function loadSubscribedMap('), 'loadSubscribedMap should be moved out of Schedule.vue')
  assert.ok(composableSrc.includes('export function useScheduleData'), 'useScheduleData should be exported')
  assert.ok(composableSrc.includes('getViewCache') && composableSrc.includes('If-None-Match'), 'ETag cache logic should stay intact')
  assert.ok(composableSrc.includes('fallbackMikanToBangumi'), 'Mikan->Bangumi fallback should stay intact')

  const scriptBlock = scheduleSrc.match(/<script setup lang="ts">([\s\S]*?)<\/script>/)?.[1] || ''
  const scriptLines = scriptBlock.trim().split('\n').length
  assert.ok(scriptLines < 350, `Schedule.vue <script> should be slim (<350 lines), got ${scriptLines}`)
})

test('Phase 22: RemoteRelayPanel.vue extracts pure formatters into remoteRelayFormat.ts', () => {
  const panelSrc = readWeb('src/components/RemoteRelayPanel.vue')
  const utilSrc = readWeb('src/utils/remoteRelayFormat.ts')

  assert.match(panelSrc, /from '\.\.\/utils\/remoteRelayFormat'/, 'RemoteRelayPanel should import remoteRelayFormat')
  assert.ok(!panelSrc.includes('function formatBytes('), 'formatBytes should not be duplicated in RemoteRelayPanel')
  assert.ok(!panelSrc.includes('function stateBadgeClass('), 'stateBadgeClass should not be duplicated in RemoteRelayPanel')
  assert.ok(!panelSrc.includes('function transferPercent('), 'transferPercent should not be duplicated in RemoteRelayPanel')

  for (const fn of ['ACTIVE_RELAY_STATES', 'isActiveTask', 'canRetryTask', 'stateBadgeClass', 'formatBytes', 'formatSpeed', 'formatTime', 'transferPercent']) {
    assert.ok(utilSrc.includes(`export ${fn === 'ACTIVE_RELAY_STATES' ? 'const' : 'function'} ${fn}`), `${fn} should be exported`)
  }
})

test('Phase 22: remoteRelayFormat.ts pure function behavior checks', () => {
  const src = readWeb('src/utils/remoteRelayFormat.ts')
  // Quick behavioral sanity check by stripping TS types and evaluating pure functions
  const jsSrc = src
    .replace(/export interface RelayTaskProgressLike \{[\s\S]*?\}\n\n/, '')
    .replace(/export const /g, 'const ')
    .replace(/export function /g, 'function ')
    .replace(/\(state: string\): boolean/g, '(state)')
    .replace(/\(state: string\): string/g, '(state)')
    .replace(/\(bytes: number\): string/g, '(bytes)')
    .replace(/\(bps: number\): string/g, '(bps)')
    .replace(/\(iso\?: string\): string/g, '(iso)')
    .replace(/\(task: RelayTaskProgressLike\): number/g, '(task)')

  const mod = new Function(`${jsSrc}\nreturn { isActiveTask, canRetryTask, stateBadgeClass, formatBytes, formatSpeed, formatTime, transferPercent };`)()

  assert.equal(mod.formatBytes(0), '0 B')
  assert.equal(mod.formatBytes(512), '512 B')
  assert.equal(mod.formatBytes(1024), '1.0 KB')
  assert.equal(mod.formatBytes(1536 * 1024), '1.5 MB')
  assert.equal(mod.formatSpeed(0), '0 B/s')
  assert.equal(mod.formatSpeed(2048), '2.0 KB/s')
  assert.equal(mod.formatTime(''), '—')
  assert.equal(mod.formatTime('not-a-date'), 'not-a-date')
  assert.equal(mod.isActiveTask('transferring'), true)
  assert.equal(mod.isActiveTask('completed'), false)
  assert.equal(mod.canRetryTask('failed'), true)
  assert.equal(mod.canRetryTask('cancelled'), true)
  assert.equal(mod.canRetryTask('completed'), false)
  assert.match(mod.stateBadgeClass('completed'), /emerald/)
  assert.match(mod.stateBadgeClass('failed'), /red/)
  assert.match(mod.stateBadgeClass('cancelled'), /slate/)
  assert.match(mod.stateBadgeClass('verifying'), /sky/)
  assert.match(mod.stateBadgeClass('detected_slow'), /amber/)
  assert.equal(mod.transferPercent({ state: 'completed', total_bytes: 100, transferred_bytes: 10, remote_progress: 0.1 }), 100)
  assert.equal(mod.transferPercent({ state: 'transferring', total_bytes: 200, transferred_bytes: 50, remote_progress: 0 }), 25)
  assert.equal(mod.transferPercent({ state: 'remote_downloading', total_bytes: 0, transferred_bytes: 0, remote_progress: 0.634 }), 63)
  assert.equal(mod.transferPercent({ state: 'detected_slow', total_bytes: 0, transferred_bytes: 0, remote_progress: 0 }), 0)
})
