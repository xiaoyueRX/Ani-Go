<script setup lang="ts">
import { useSubscriptionFormState } from '../composables/useSubscriptionFormState'
import SubscriptionRssPreviewPanel from '../components/subscription/SubscriptionRssPreviewPanel.vue'
import SubscriptionFormFields from '../components/subscription/SubscriptionFormFields.vue'
import { ChevronLeft, Plus, AlertTriangle, X, Rss, FolderOutput, FileEdit } from 'lucide-vue-next'

const {
  router, mode, titleCN, season, animeType, subgroupName, bangumiId,
  rssUrl, customPath, filterJson, excludedKeywords, allowedSubgroups,
  loading, error, rssSubgroups, rssPreviewing, rssPreviewError, rssPreview,
  organizePreview, organizePreviewLoading, subgroupSuggestions,
  handlePreviewRSS, selectSuggestedSubgroup, handleSubmit,
} = useSubscriptionFormState()
</script>

<template>
  <div class="max-w-3xl mx-auto space-y-5 pb-16">
    <section class="v2-panel p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div class="min-w-0">
        <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('form.title') }}</h1>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('form.subtitle') }}</p>
      </div>
      <div class="flex items-center gap-2 shrink-0 flex-wrap">
        <div class="inline-flex rounded-xl p-1 bg-[var(--v2-surface-2)] border border-[var(--v2-border)]">
          <button type="button" class="px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition-colors" :class="mode === 'manual' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-sm' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'" @click="mode = 'manual'">
            <FileEdit :size="13" /><span>{{ $t('form.mode.manual') }}</span>
          </button>
          <button type="button" class="px-3 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1.5 transition-colors" :class="mode === 'rss' ? 'bg-[var(--v2-surface)] text-[var(--v2-ink)] shadow-sm' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'" @click="mode = 'rss'">
            <Rss :size="13" /><span>{{ $t('form.mode.rss') }}</span>
          </button>
        </div>
        <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="router.push('/subscriptions')">
          <ChevronLeft :size="15" /><span>{{ $t('common.back') }}</span>
        </button>
      </div>
    </section>

    <SubscriptionRssPreviewPanel
      v-if="mode === 'rss'"
      :rss-url="rssUrl"
      :rss-previewing="rssPreviewing"
      :rss-preview-error="rssPreviewError"
      :rss-preview="rssPreview"
      :rss-subgroups="rssSubgroups"
      :subgroup-name="subgroupName"
      @update:rss-url="rssUrl = $event"
      @preview="handlePreviewRSS"
      @select-subgroup="selectSuggestedSubgroup"
    />

    <section class="v2-panel p-5 sm:p-6">
      <div v-if="error" role="alert" class="mb-5 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 px-4 py-3 flex items-center gap-3 text-xs">
        <AlertTriangle :size="17" class="shrink-0" />
        <div class="flex-1 min-w-0">
          <p class="font-bold">{{ $t('form.error.title') }}</p>
          <p class="opacity-85 mt-0.5">{{ error }}</p>
        </div>
        <button type="button" class="p-1 hover:bg-red-500/15 rounded" :aria-label="$t('common.close')" @click="error = ''"><X :size="14" /></button>
      </div>

      <form @submit.prevent="handleSubmit" class="space-y-5">
        <SubscriptionFormFields
          v-model:title-c-n="titleCN"
          v-model:season="season"
          v-model:anime-type="animeType"
          v-model:subgroup-name="subgroupName"
          v-model:bangumi-id="bangumiId"
          v-model:rss-url="rssUrl"
          v-model:custom-path="customPath"
          v-model:filter-json="filterJson"
          v-model:excluded-keywords="excludedKeywords"
          v-model:allowed-subgroups="allowedSubgroups"
          :mode="mode"
          :subgroup-suggestions="subgroupSuggestions"
          :rss-previewing="rssPreviewing"
          @preview="handlePreviewRSS"
        />

        <div v-if="organizePreview || organizePreviewLoading" class="rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] px-3.5 py-2.5 space-y-1.5">
          <div class="flex items-center justify-between gap-2 text-[11px] font-semibold text-[var(--v2-ink-muted)]">
            <span class="flex items-center gap-1.5"><FolderOutput :size="13" class="text-[var(--v2-accent)]" /><span>{{ $t('form.organizePreview.title') }}</span></span>
            <span v-if="organizePreviewLoading" class="text-[var(--v2-ink-subtle)]">{{ $t('form.organizePreview.loading') }}</span>
          </div>
          <div v-if="organizePreviewLoading" data-testid="organize-preview-skeleton" class="h-4 w-3/4 rounded bg-[var(--v2-surface)] animate-pulse"></div>
          <p v-else-if="organizePreview?.final_path" class="text-xs font-mono text-[var(--v2-ink)] break-all">{{ organizePreview.final_path }}</p>
        </div>

        <div class="pt-2 flex justify-end gap-2">
          <button type="button" class="v2-btn v2-btn-ghost" @click="router.push('/subscriptions')">{{ $t('common.cancel') }}</button>
          <button type="submit" class="v2-btn v2-btn-primary px-6" :disabled="loading">
            <span v-if="loading" class="loading loading-spinner loading-xs"></span>
            <template v-else><Plus :size="15" /><span>{{ $t('form.submit') }}</span></template>
          </button>
        </div>
      </form>
    </section>
  </div>
</template>
