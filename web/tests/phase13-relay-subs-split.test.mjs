import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import test from 'node:test'

const read = rel => readFileSync(new URL('../' + rel, import.meta.url), 'utf8')

test('Phase 13: RemoteRelayPanel 拆分产物、初始骨架屏与 375px 适配', () => {
  for (const rel of [
    'src/components/RemoteRelayTransferForm.vue',
    'src/components/RemoteRelayTaskTable.vue',
  ]) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
  }

  const panel = read('src/components/RemoteRelayPanel.vue') + '\n' + read('src/components/RemoteRelayHeader.vue')
  assert.ok(panel.includes('<RemoteRelayTransferForm'), 'RemoteRelayPanel 应挂载 RemoteRelayTransferForm')
  assert.ok(panel.includes('<RemoteRelayTaskTable'), 'RemoteRelayPanel 应挂载 RemoteRelayTaskTable')
  assert.ok(panel.includes('v-if="loading && !loaded"'), 'RemoteRelayPanel 应包含初始加载骨架屏条件')
  assert.ok(panel.includes('animate-pulse'), 'RemoteRelayPanel 骨架屏应包含 animate-pulse')
  assert.ok(panel.includes('w-full sm:w-auto'), 'RemoteRelayPanel 顶部按钮组应支持 375px w-full sm:w-auto')

  const taskTable = read('src/components/RemoteRelayTaskTable.vue')
  assert.ok(taskTable.includes('min-w-0 flex-1'), 'RemoteRelayTaskTable 标题外层应保留 min-w-0 flex-1')
  assert.ok(taskTable.includes('max-w-md'), 'RemoteRelayTaskTable 应保留 max-w-md 截断')
})

test('Phase 13: Subscriptions 拆分回收站、任务中心与批量删除弹窗', () => {
  for (const rel of [
    'src/components/subscription/SubscriptionsTrashView.vue',
    'src/components/subscription/SubscriptionsTaskCenter.vue',
    'src/components/subscription/SubscriptionsBatchDeleteModal.vue',
  ]) {
    assert.ok(existsSync(new URL('../' + rel, import.meta.url)), `缺少子组件 ${rel}`)
  }

  const subs = read('src/views/Subscriptions.vue') + '\n' + read('src/components/subscription/SubscriptionsContent.vue')
  assert.ok(subs.includes('<SubscriptionsTrashView'), 'Subscriptions 应挂载 SubscriptionsTrashView')
  assert.ok(subs.includes('<SubscriptionsTaskCenter'), 'Subscriptions 应挂载 SubscriptionsTaskCenter')
  assert.ok(subs.includes('<SubscriptionsBatchDeleteModal'), 'Subscriptions 应挂载 SubscriptionsBatchDeleteModal')

  const batchModal = read('src/components/subscription/SubscriptionsBatchDeleteModal.vue')
  assert.match(batchModal, /role="dialog"/, 'SubscriptionsBatchDeleteModal 应保留 role="dialog"')
  assert.match(batchModal, /aria-modal="true"/, 'SubscriptionsBatchDeleteModal 应保留 aria-modal="true"')
  assert.match(batchModal, /max-h-\[90d?vh\] overflow-y-auto/, 'SubscriptionsBatchDeleteModal 应支持滚动')
})

test('Phase 13: SubscriptionDetail 375px 主操作与悬浮批量操作栏适配且不破坏契约', () => {
  const detail = read('src/views/SubscriptionDetail.vue') + '\n' + read('src/components/subscription/SubscriptionDetailHero.vue') + '\n' + read('src/components/subscription/SubscriptionBulkToolbar.vue')
  assert.ok(detail.includes('gap-2 sm:gap-2.5'), '顶部主操作按钮组应使用 gap-2 sm:gap-2.5')
  assert.ok(detail.includes('w-full sm:w-auto min-w-0 min-h-[38px] justify-center'), '顶部主操作按钮应支持 375px 等宽折行')
  assert.ok(detail.includes('grid grid-cols-2 sm:flex sm:flex-wrap'), '悬浮批量操作栏在 <sm 下应为 2 列网格')
  assert.ok(detail.includes('px-2.5 py-1.5 text-[11px] sm:text-xs'), '悬浮批量操作栏按钮应使用紧凑尺寸')
})
