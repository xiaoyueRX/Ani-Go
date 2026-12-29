<script lang="ts">
export type { ReviewRelease } from './subscription/reviewHelpers'
</script>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAxiosError } from 'axios'
import request from '../utils/request'
import { bindDialogSession } from '../utils/dialogSession'
import { useFocusTrap } from '../composables/useFocusTrap'
import type { ReviewRow } from './subscription/SubscriptionReviewRowCard.vue'
import SubscriptionReviewList from './subscription/SubscriptionReviewList.vue'
import {
  buildReviewRow,
  buildSubscriptionPayload,
  reviewRowKey,
  type ParsedRelease,
  type ReviewRelease,
} from './subscription/reviewHelpers'

const props = defineProps<{ items: ReviewRelease[] }>()
const emit = defineEmits<{ close: []; saved: [items: ReviewRelease[], subscriptionId?: number] }>()
const { t } = useI18n()
const dialog = ref<HTMLDialogElement | null>(null)
const rows = ref<ReviewRow[]>([])
const loading = ref(true)
const sending = ref(false)
const saved = ref(0)
const open = ref(true)
const session = bindDialogSession(localStorage, () => dialog.value?.close())
const ready = computed(() => !loading.value && !sending.value && rows.value.length > 0 && rows.value.every(row =>
  row.title.trim() && (row.season === '' ? !!row.items[0]?.bangumi_id : Number.isSafeInteger(row.season) && row.season >= 1)))

useFocusTrap(dialog, {
  active: () => open.value,
  onEscape: () => { if (!sending.value) dialog.value?.close() },
})

async function prepare() {
  const parsedTitles = new Map<string, ParsedRelease | null>()
  const grouped = new Map<string, ReviewRow>()
  for (const [index, item] of props.items.entries()) {
    if (!session.active()) return
    let parsed = parsedTitles.get(item.title)
    if (parsed === undefined) {
      try {
        const { data } = await request.post<ParsedRelease>('/settings/custom-regex/test', { title: item.title }, session.options)
        parsed = data
      } catch { parsed = null }
      if (!session.active()) return
      parsedTitles.set(item.title, parsed)
    }
    const row = buildReviewRow(index, item, parsed)
    const groupKey = row.title ? reviewRowKey(row) : 'release-' + index
    const prior = grouped.get(groupKey)
    if (prior) {
      prior.items.push(item)
      if (prior.subgroup !== row.subgroup) prior.subgroup = ''
      if (prior.resolution !== row.resolution) prior.resolution = ''
    } else grouped.set(groupKey, row)
  }
  rows.value = [...grouped.values()]
  loading.value = false
}

async function submit() {
  if (!session.active() || !ready.value) return
  const seen = new Set<string>()
  let repeated = false
  for (const row of rows.value) {
    row.error = ''
    if (seen.has(reviewRowKey(row))) { row.error = t('search.review.duplicate'); repeated = true }
    seen.add(reviewRowKey(row))
  }
  if (repeated) return

  sending.value = true
  const pending: ReviewRow[] = []
  for (const row of rows.value) {
    if (!session.active()) return
    try {
      const response = await request.post<{ id?: number }>('/subscriptions', buildSubscriptionPayload(row), session.options)
      if (!session.active()) return
      saved.value++
      emit('saved', row.items, typeof response?.data?.id === 'number' ? response.data.id : undefined)
    } catch (cause) {
      if (!session.active()) return
      row.error = isAxiosError(cause) && typeof cause.response?.data?.error === 'string'
        ? cause.response.data.error : t('search.review.failed')
      pending.push(row)
    }
  }
  rows.value = pending
  sending.value = false
  if (!pending.length) {
    window.showToast?.(t('search.action.batchSubscribeSuccess', { count: saved.value }), 'success')
    dialog.value?.close()
  }
}

onMounted(() => { dialog.value?.showModal(); void prepare() })
onUnmounted(() => { open.value = false; session.abort() })
</script>

<template>
  <dialog ref="dialog" role="dialog" aria-modal="true" aria-labelledby="review-subscriptions-title" class="fixed inset-0 m-auto w-[min(92vw,42rem)] max-h-[88dvh] rounded-2xl border border-[var(--v2-border-strong)] bg-[var(--v2-surface)] p-0 text-[var(--v2-ink)] shadow-2xl backdrop:bg-black/65 backdrop:backdrop-blur-xs" @close="open = false; emit('close')" @cancel="sending && $event.preventDefault()">
    <form class="flex max-h-[88dvh] flex-col gap-4 p-4 sm:p-6" @submit.prevent="submit">
      <h2 id="review-subscriptions-title" class="text-lg font-bold text-[var(--v2-ink)]">{{ t('search.review.heading') }}</h2>
      <SubscriptionReviewList :rows="rows" :loading="loading" :sending="sending" :saved="saved" :ready="ready" @skip="rows = rows.filter(r => r.id !== $event)" @close="dialog?.close()" />
    </form>
  </dialog>
</template>
