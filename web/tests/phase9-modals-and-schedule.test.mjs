import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'
import zh from '../src/locales/zh.ts'
import en from '../src/locales/en.ts'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')

test('Phase 9: Schedule.vue 拆分为 3 个子组件且保留核心契约与 Escape 关闭', () => {
  const children = [
    'src/components/schedule/ScheduleDetailModal.vue',
    'src/components/schedule/ScheduleSubgroupModals.vue',
    'src/components/schedule/ScheduleWeekdayStrip.vue',
  ]
  for (const rel of children) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
  }

  const scheduleSrc = read('src/views/Schedule.vue')
  for (const tag of ['<ScheduleWeekdayStrip', '<ScheduleSubgroupModals', '<ScheduleDetailModal']) {
    assert.ok(scheduleSrc.includes(tag), `Schedule.vue 应挂载 ${tag}`)
  }

  // 严守 subscription-flow.test.mjs 契约及 Escape 快捷键
  assert.ok(scheduleSrc.includes('selectedItem'), 'Schedule.vue 应保留 selectedItem')
  assert.ok(scheduleSrc.includes('resolveSubscribedId'), 'Schedule.vue 应保留 resolveSubscribedId')
  assert.ok(scheduleSrc.includes('subgroupPromptMode'), 'Schedule.vue 应保留 subgroupPromptMode')
  assert.ok(scheduleSrc.includes('handleScheduleModalKeydown'), 'Schedule.vue 应绑定 Escape 快捷键处理')
  assert.match(scheduleSrc, /e\.key\s*!==\s*'Escape'/, 'Schedule.vue 应响应 Escape 键')

  // 子组件具备 375px 防溢出与 max-h-[90dvh] overflow-y-auto
  const strip = read('src/components/schedule/ScheduleWeekdayStrip.vue')
  assert.match(strip, /overflow-x-auto/, 'ScheduleWeekdayStrip 应支持横向滚动防溢出')
  assert.match(strip, /flex-nowrap/, 'ScheduleWeekdayStrip 周条应不换行横滑')

  const detailModal = read('src/components/schedule/ScheduleDetailModal.vue')
  assert.match(detailModal, /max-h-\[90d?vh\] overflow-y-auto/, 'ScheduleDetailModal 应限制最大高度并可滚动')
  assert.match(detailModal, /onEscape:|@cancel\.prevent/, 'ScheduleDetailModal 应处理 dialog cancel/Escape')

  const subModals = [
    read('src/components/schedule/ScheduleSubgroupModals.vue'),
    read('src/components/schedule/ScheduleSubgroupPickerDialog.vue'),
    read('src/components/schedule/ScheduleBatchResultDialog.vue'),
    read('src/components/schedule/ScheduleSubgroupPromptDialog.vue'),
  ].join('\n')
  const scrollMatches = subModals.match(/max-h-\[90d?vh\] overflow-y-auto/g) || []
  assert.equal(scrollMatches.length, 3, `ScheduleSubgroupModals 拆分后 3 个弹窗组件应含 max-h-[90dvh] overflow-y-auto，当前 ${scrollMatches.length}`)
  const cancelMatches = subModals.match(/onEscape:|@cancel\.prevent/g) || []
  assert.equal(cancelMatches.length, 3, `ScheduleSubgroupModals 拆分后 3 个弹窗组件应处理 @cancel.prevent，当前 ${cancelMatches.length}`)
})

test('Phase 9: SubscriptionDetail.vue 仅抽离底部 3 个弹窗且严守 7 处既有契约', () => {
  const children = [
    'src/components/subscription/SubscriptionEditModal.vue',
    'src/components/subscription/SubscriptionDeleteModal.vue',
    'src/components/subscription/StalledCleanupModal.vue',
  ]
  for (const rel of children) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
    const src = read(rel)
    assert.match(src, /max-h-\[90d?vh\] overflow-y-auto/, `${rel} 应包含 max-h-[90dvh] overflow-y-auto`)
    assert.match(src, /onEscape:|@cancel\.prevent/, `${rel} 应支持 Escape/cancel 关闭`)
  }

  const detailSrc = read('src/views/SubscriptionDetail.vue') + '\n' + read('src/components/subscription/SubscriptionDetailStatusBar.vue')
  for (const tag of ['<SubscriptionEditModal', '<SubscriptionDeleteModal', '<StalledCleanupModal']) {
    assert.ok(detailSrc.includes(tag), `SubscriptionDetail.vue 应挂载 ${tag}`)
  }
  assert.ok(detailSrc.includes('handleDetailModalKeydown'), 'SubscriptionDetail.vue 应绑定 Escape 关闭')

  const episodeTableSrc = read('src/components/subscription/SubscriptionEpisodeTable.vue')
  // 7 处既有测试契约（表格结构由 SubscriptionEpisodeTable.vue 承接）
  for (const marker of [
    'data-testid="subscription-detail-skeleton"',
    'animate-pulse',
    'role="alert"',
    'confirm(',
  ]) {
    assert.ok(detailSrc.includes(marker), `SubscriptionDetail.vue 必须保留契约标记 ${marker}`)
  }
  for (const marker of ['<table', '<tbody']) {
    assert.ok((detailSrc + '\n' + episodeTableSrc).includes(marker), `SubscriptionDetail + SubscriptionEpisodeTable 必须保留契约标记 ${marker}`)
  }
})

test('Phase 9: Downloads.vue 双弹窗具备 Escape 关闭与 max-h-[90dvh] overflow-y-auto', () => {
  const dl = read('src/views/Downloads.vue')
  const dialogs = dl + '\n' + read('src/components/downloads/DownloadDeleteDialog.vue') + '\n' + read('src/components/downloads/DownloadAddDialog.vue')
  assert.ok(dl.includes('handleDownloadModalKeydown'), 'Downloads.vue 应绑定 Escape 快捷键处理')
  const scrollMatches = dialogs.match(/max-h-\[90d?vh\] overflow-y-auto/g) || []
  assert.ok(scrollMatches.length >= 2, `Downloads.vue 两个弹窗应均含 max-h-[90dvh] overflow-y-auto，当前 ${scrollMatches.length}`)
})

test('Phase 9: zh.ts 与 en.ts 新增 schedule 词条 100% 对称', () => {
  assert.equal(typeof zh.schedule.allWeek, 'string')
  assert.equal(typeof en.schedule.allWeek, 'string')
  assert.equal(typeof zh.schedule.modal.closeModal, 'string')
  assert.equal(typeof en.schedule.modal.closeModal, 'string')
  assert.deepEqual(
    Object.keys(zh.schedule.picker).sort(),
    Object.keys(en.schedule.picker).sort(),
    'zh.schedule.picker 与 en.schedule.picker 键必须对称'
  )
  for (const k of Object.keys(zh.schedule.picker)) {
    assert.equal(typeof zh.schedule.picker[k], 'string', `zh.schedule.picker.${k} 缺失`)
    assert.equal(typeof en.schedule.picker[k], 'string', `en.schedule.picker.${k} 缺失`)
  }
})
