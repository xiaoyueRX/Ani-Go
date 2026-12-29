<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Search, History, Trash2, X, Sparkles } from 'lucide-vue-next'

const { t } = useI18n()

defineProps<{
  hasSearched: boolean
  error: string
  searchHistory: string[]
}>()

const emit = defineEmits<{
  (e: 'quick-search', keyword: string): void
  (e: 'remove-history', item: string): void
  (e: 'clear-history'): void
}>()

const popularTags = computed(() => [
  t('search.popularTags.frieren'),
  t('search.popularTags.oshiNoKo'),
  t('search.popularTags.dungeonMeshi'),
  t('search.popularTags.bocchi'),
  t('search.popularTags.demonSlayer'),
  t('search.popularTags.spyFamily'),
  t('search.popularTags.mushoku'),
  t('search.popularTags.res1080p'),
  t('search.popularTags.res4k'),
  t('search.popularTags.bilingual'),
])
</script>

<template>
  <div class="space-y-4">
    <div v-if="hasSearched && !error" class="v2-panel py-10 sm:py-12 px-5 sm:px-6 text-center space-y-2">
      <div class="w-11 h-11 rounded-2xl bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] flex items-center justify-center mx-auto">
        <Search :size="20" />
      </div>
      <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('search.empty.noResults') }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)]">{{ $t('search.empty.noResultsDesc') }}</p>
    </div>

    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <!-- 最近搜索 -->
      <div class="v2-panel p-4 sm:p-5 space-y-3.5">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-xs font-semibold text-[var(--v2-ink)]">
            <History :size="14" class="text-[var(--v2-accent)]" />
            <span>{{ $t('search.historyTitle') }}</span>
          </div>
          <button
            v-if="searchHistory.length > 0"
            type="button"
            class="text-xs text-[var(--v2-ink-subtle)] hover:text-red-400 flex items-center gap-1 cursor-pointer"
            @click="emit('clear-history')"
          >
            <Trash2 :size="12" />
            <span>{{ $t('search.historyClear') }}</span>
          </button>
        </div>
        <div v-if="searchHistory.length > 0" class="flex flex-wrap gap-2">
          <div
            v-for="hist in searchHistory"
            :key="hist"
            class="flex items-center gap-1.5 bg-[var(--v2-surface-2)] hover:border-[var(--v2-accent)]/40 px-2.5 py-1 rounded-lg text-xs font-medium transition-colors border border-[var(--v2-border)]"
          >
            <button type="button" class="cursor-pointer hover:text-[var(--v2-accent)] transition-colors" @click="emit('quick-search', hist)">
              {{ hist }}
            </button>
            <button type="button" class="opacity-50 hover:opacity-100 hover:text-red-400 p-0.5 cursor-pointer" :aria-label="$t('common.remove')" @click="emit('remove-history', hist)">
              <X :size="12" />
            </button>
          </div>
        </div>
        <p v-else class="text-xs text-[var(--v2-ink-subtle)] py-2">
          {{ $t('search.empty.noHistory') }}
        </p>
      </div>

      <!-- 热门发现 -->
      <div class="v2-panel p-4 sm:p-5 space-y-3.5">
        <div class="flex items-center gap-2 text-xs font-semibold text-[var(--v2-ink)]">
          <Sparkles :size="14" class="text-emerald-400" />
          <span>{{ $t('search.recommendTitle') }}</span>
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            v-for="tag in popularTags"
            :key="tag"
            type="button"
            class="bg-[var(--v2-surface-2)] hover:bg-[var(--v2-accent)]/12 hover:text-[var(--v2-accent)] hover:border-[var(--v2-accent)]/35 px-3 py-1.5 rounded-lg text-xs font-medium transition-colors border border-[var(--v2-border)] cursor-pointer"
            @click="emit('quick-search', tag)"
          >
            {{ tag }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
