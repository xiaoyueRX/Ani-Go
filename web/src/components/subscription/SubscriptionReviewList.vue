<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import SubscriptionReviewRowCard, { type ReviewRow } from './SubscriptionReviewRowCard.vue'

defineProps<{
  rows: ReviewRow[]
  loading: boolean
  sending: boolean
  saved: number
  ready: boolean
}>()

const emit = defineEmits<{
  (e: 'skip', id: number): void
  (e: 'close'): void
}>()

const { t } = useI18n()
</script>

<template>
  <p v-if="loading" role="status" class="text-sm text-[var(--v2-ink-muted)]">{{ t('search.review.preparing') }}</p>
  <p v-if="saved" role="status" class="text-sm text-emerald-400">{{ t('search.action.batchSubscribeSuccess', { count: saved }) }}</p>
  <div class="min-h-0 space-y-4 overflow-y-auto">
    <SubscriptionReviewRowCard
      v-for="row in rows"
      :key="row.id"
      :row="row"
      :sending="sending"
      :can-skip="rows.length > 1"
      @skip="emit('skip', row.id)"
    />
  </div>
  <div class="flex items-center justify-end gap-2 pt-2 border-t border-[var(--v2-border)] flex-wrap">
    <button type="button" :disabled="sending" class="v2-btn v2-btn-ghost" @click="emit('close')">{{ t('common.cancel') }}</button>
    <button type="submit" :disabled="!ready" class="v2-btn v2-btn-primary">
      <span v-if="sending" class="inline-block h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
      <span>{{ t('search.review.confirm') }}</span>
    </button>
  </div>
</template>
