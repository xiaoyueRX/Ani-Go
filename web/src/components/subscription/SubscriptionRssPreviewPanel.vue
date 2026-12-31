<script setup lang="ts">
import { Rss, Loader2, Sparkles, CheckCircle2 } from 'lucide-vue-next'
import type { RSSPreviewResponse } from '../../composables/useSubscriptionFormPreviews'

defineProps<{
  rssUrl: string
  rssPreviewing: boolean
  rssPreviewError: string
  rssPreview: RSSPreviewResponse | null
  rssSubgroups: string[]
  subgroupName: string
}>()

const emit = defineEmits<{
  (e: 'update:rssUrl', value: string): void
  (e: 'preview'): void
  (e: 'selectSubgroup', group: string): void
}>()
</script>

<template>
  <section class="v2-panel p-5 space-y-4">
    <div class="flex items-center justify-between gap-3">
      <div>
        <h2 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-1.5">
          <Rss :size="15" class="text-[var(--v2-accent)]" />
          <span>{{ $t('form.rss.panelTitle') }}</span>
        </h2>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('form.rss.panelDesc') }}</p>
      </div>
    </div>

    <div class="flex flex-col sm:flex-row gap-2.5">
      <input
        :value="rssUrl"
        type="url"
        class="v2-input flex-1 font-mono text-xs"
        :placeholder="$t('form.rss.placeholder')"
        @input="emit('update:rssUrl', ($event.target as HTMLInputElement).value)"
        @keydown.enter.prevent="emit('preview')"
      />
      <button
        type="button"
        class="v2-btn v2-btn-primary shrink-0"
        :disabled="rssPreviewing"
        @click="emit('preview')"
      >
        <Loader2 v-if="rssPreviewing" :size="14" class="animate-spin" />
        <Sparkles v-else :size="14" />
        <span>{{ rssPreviewing ? $t('form.rss.parsing') : $t('form.rss.parseBtn') }}</span>
      </button>
    </div>

    <p v-if="rssPreviewError" role="alert" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 rounded-lg px-3 py-2">
      {{ rssPreviewError }}
    </p>

    <div v-if="rssPreview" class="rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] p-3.5 space-y-2.5">
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span class="font-semibold text-[var(--v2-ink)] flex items-center gap-1.5">
          <CheckCircle2 :size="14" class="text-emerald-400" />
          <span>{{ rssPreview.feed?.title || $t('form.rss.feedReady') }}</span>
        </span>
        <span class="v2-pill tabular-nums text-[11px]">{{ $t('form.rss.matchedCount', { count: rssPreview.total ?? rssPreview.items?.length ?? 0 }) }}</span>
      </div>

      <div v-if="rssSubgroups.length" class="flex flex-wrap items-center gap-1.5 text-[11px]">
        <span class="text-[var(--v2-ink-muted)]">{{ $t('form.rss.detectedSubgroups') }}:</span>
        <button
          v-for="grp in rssSubgroups"
          :key="grp"
          type="button"
          class="v2-pill text-[11px] hover:border-[var(--v2-accent)] cursor-pointer transition-colors"
          :class="subgroupName === grp ? 'border-[var(--v2-accent)] text-[var(--v2-accent)] bg-[var(--v2-accent)]/10' : ''"
          @click="emit('selectSubgroup', grp)"
        >
          {{ grp }}
        </button>
      </div>

      <div v-if="rssPreview.items?.length" class="space-y-1.5 max-h-44 overflow-y-auto pr-1">
        <div
          v-for="(item, idx) in rssPreview.items.slice(0, 6)"
          :key="idx"
          class="text-[11px] px-2.5 py-1.5 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)] flex flex-wrap items-center justify-between gap-2"
        >
          <span class="truncate font-medium text-[var(--v2-ink)] flex-1 min-w-0 sm:min-w-44">{{ item.title }}</span>
          <div class="flex flex-wrap items-center gap-1 shrink-0 font-mono text-[10px]">
            <span v-if="item.subgroup" class="v2-pill">{{ item.subgroup }}</span>
            <span v-if="item.resolution" class="v2-pill">{{ item.resolution }}</span>
            <span v-if="item.episode" class="v2-pill">E{{ item.episode }}</span>
            <span v-if="item.size" class="text-[var(--v2-ink-subtle)]">{{ item.size }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
