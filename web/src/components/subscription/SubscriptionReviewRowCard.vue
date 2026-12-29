<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { ReviewRelease } from '../SubscriptionReviewDialog.vue'

export interface ReviewRow {
  id: number
  items: ReviewRelease[]
  title: string
  season: number | ''
  subgroup: string
  resolution: string
  rss: string
  error: string
}

defineProps<{
  row: ReviewRow
  sending: boolean
  canSkip: boolean
}>()

const emit = defineEmits<{
  (e: 'skip'): void
}>()

const { t } = useI18n()
</script>

<template>
  <fieldset class="space-y-3 v2-panel-muted p-3.5" :disabled="sending">
    <details v-if="row.items.length > 1" class="text-sm">
      <summary class="cursor-pointer">{{ t('search.review.releases', { count: row.items.length }) }}</summary>
      <ul class="list-inside list-disc py-2"><li v-for="(item, i) in row.items" :key="i" class="break-words">{{ item.title }}</li></ul>
    </details>
    <p v-else class="break-words text-sm">{{ row.items[0]?.title }}</p>
    <div class="grid grid-cols-[minmax(0,1fr)_5rem] gap-2">
      <label class="space-y-1 text-sm"><span>{{ t('search.review.title') }}</span>
        <input v-model="row.title" required class="v2-input w-full" />
      </label>
      <label class="space-y-1 text-sm"><span>{{ t('search.review.season') }}</span>
        <input v-model.number="row.season" :required="!row.items[0]?.bangumi_id" :placeholder="row.items[0]?.bangumi_id ? t('search.review.autoSeason') : undefined" type="number" min="1" step="1" class="v2-input w-full" />
      </label>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
      <label class="space-y-1 text-sm"><span>{{ t('search.review.group') }}</span>
        <input v-model="row.subgroup" class="v2-input w-full" :placeholder="t('search.review.any')" />
      </label>
      <label class="space-y-1 text-sm"><span>{{ t('search.review.resolution') }}</span>
        <input v-model="row.resolution" class="v2-input w-full" :placeholder="t('search.review.any')" />
      </label>
    </div>
    <label class="block space-y-1 text-sm"><span>{{ t('search.review.rss') }}</span>
      <input v-model="row.rss" type="url" pattern="https?://.+" class="v2-input w-full" placeholder="https://…" />
    </label>
    <p v-if="row.error" role="alert" class="text-sm text-error">{{ row.error }}</p>
    <button v-if="canSkip" type="button" class="v2-btn v2-btn-ghost v2-btn-sm text-xs" @click="emit('skip')">{{ t('search.review.skip') }}</button>
  </fieldset>
</template>
