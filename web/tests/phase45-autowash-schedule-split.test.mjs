import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { parse } from '@vue/compiler-sfc'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = (rel) => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')
const lineCount = (rel) => read(rel).trimEnd().split('\n').length
const stripHtmlComments = (s) => s.replace(/<!--[\s\S]*?-->/g, '')
const hasChinese = (s) => /[\u4e00-\u9fff]/.test(s)
const privateIpRe = /\b(?:10\.\d{1,3}|192\.168|172\.(?:1[6-9]|2\d|3[01]))\.\d{1,3}\.\d{1,3}\b/

function collectLeafKeys(obj, prefix = '') {
  const out = []
  for (const [k, v] of Object.entries(obj || {})) {
    const p = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) out.push(...collectLeafKeys(v, p))
    else out.push(p)
  }
  return out.sort()
}

test('Phase 45A: AutoWashPanel <= 185L 且拆出 AutoWashHeader / AutoWashStates 保留 defineExpose 契约', () => {
  const panelRel = 'src/components/AutoWashPanel.vue'
  const headerRel = 'src/components/AutoWashHeader.vue'
  const statesRel = 'src/components/AutoWashStates.vue'

  for (const rel of [panelRel, headerRel, statesRel]) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少文件 ${rel}`)
  }

  const lines = lineCount(panelRel)
  assert.ok(lines <= 185, `AutoWashPanel.vue 应 <= 185L，当前 ${lines}L`)

  const panel = read(panelRel)
  const header = read(headerRel)
  const states = read(statesRel)

  assert.match(panel, /import AutoWashHeader from '\.\/AutoWashHeader\.vue'/)
  assert.match(panel, /import AutoWashStates from '\.\/AutoWashStates\.vue'/)
  assert.match(panel, /<AutoWashHeader/)
  assert.match(panel, /<AutoWashStates/)
  assert.match(panel, /<AutoWashPolicyCard/)
  assert.match(panel, /v-else/)
  assert.match(panel, /defineExpose\(/)
  assert.match(header, /settings\.washTab\.title/)
  assert.match(header, /min-w-0/)
  assert.match(states, /data-testid="auto-wash-skeleton"/)
  assert.match(states, /animate-pulse/)
  assert.match(states, /break-words/)
})

test('Phase 45A: Schedule.vue <= 180L 且拆出 ScheduleToolbar / ScheduleSkeleton 与 375px 防撑宽', () => {
  const scheduleRel = 'src/views/Schedule.vue'
  const toolbarRel = 'src/components/schedule/ScheduleToolbar.vue'
  const skeletonRel = 'src/components/schedule/ScheduleSkeleton.vue'

  for (const rel of [scheduleRel, toolbarRel, skeletonRel]) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少文件 ${rel}`)
  }

  const lines = lineCount(scheduleRel)
  assert.ok(lines <= 180, `Schedule.vue 应 <= 180L，当前 ${lines}L`)

  const schedule = read(scheduleRel)
  const scheduleBundle = schedule + '\n' + read('src/components/schedule/ScheduleWeekGrid.vue')
  const toolbar = read(toolbarRel)
  const skeleton = read(skeletonRel)

  assert.match(schedule, /import ScheduleToolbar from '\.\.\/components\/schedule\/ScheduleToolbar\.vue'/)
  assert.match(scheduleBundle, /import ScheduleSkeleton from '\.\/ScheduleSkeleton\.vue'/)
  assert.match(schedule, /<ScheduleToolbar/)
  assert.match(scheduleBundle, /<ScheduleSkeleton v-if="loading" \/>/)
  assert.match(schedule, /fetchSchedule\(false, true\)/)
  assert.match(toolbar, /overflow-x-auto scroll-smooth/)
  assert.match(toolbar, /min-w-0/)
  assert.match(toolbar, /max-w-full/)
  assert.match(skeleton, /data-testid="schedule-skeleton"/)
  assert.match(skeleton, /v-for="j in 6"/)
  assert.match(skeleton, /animate-pulse/)
})

test('Phase 45A: ThemeStudioDrawer 375px 响应式列数防溢出、全量模板零硬编码中文与零私有 IP', () => {
  const drawerRel = 'src/components/v2/ThemeStudioDrawer.vue'
  const cardRel = 'src/components/v2/ThemePackCard.vue'
  const card = read(cardRel)
  assert.match(card, /grid-cols-2 sm:grid-cols-4/, 'ThemePackCard 预览条应使用响应式 grid-cols-2 sm:grid-cols-4')
  assert.doesNotMatch(card, /class="grid grid-cols-4 /, 'ThemePackCard 不应保留固定 4 列 grid-cols-4')

  const files = [
    'src/components/AutoWashPanel.vue',
    'src/components/AutoWashHeader.vue',
    'src/components/AutoWashStates.vue',
    'src/views/Schedule.vue',
    'src/components/schedule/ScheduleToolbar.vue',
    'src/components/schedule/ScheduleSkeleton.vue',
    drawerRel,
    cardRel,
  ]
  for (const rel of files) {
    const src = read(rel)
    assert.doesNotMatch(src, privateIpRe, `${rel} 不得含私有 IP 字面量`)
    const tpl = parse(src).descriptor.template?.content ?? ''
    assert.equal(hasChinese(stripHtmlComments(tpl)), false, `${rel} 模板不得含硬编码中文`)
  }
  assert.deepEqual(collectLeafKeys(zh), collectLeafKeys(en))
})
