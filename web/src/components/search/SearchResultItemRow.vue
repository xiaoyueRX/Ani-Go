<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { HardDrive, Calendar } from 'lucide-vue-next'
import type { SearchTorrentItem } from './SearchResultList.vue'
import SearchResultItemActions from './SearchResultItemActions.vue'
import { proxyImage, extractQualityTags, formatSize, sourceBadgeClass } from '../../utils/searchResultFormat'

const props = defineProps<{
  item: SearchTorrentItem
  batchMode: boolean
  batchProcessing: boolean
  selected: boolean
  canDownload: boolean
  isDirectDownloading: boolean
  pluginTargetsCount: number
  isSubscribed: boolean
  subscribedId?: number
  magnet: string
  sourceUrl: string
  pubDateLabel: string
  subgroup: string
}>()

const emit = defineEmits<{
  (e: 'toggle-item', item: SearchTorrentItem): void
  (e: 'direct-download', item: SearchTorrentItem): void
  (e: 'choose-plugin', item: SearchTorrentItem): void
  (e: 'copy-magnet', item: SearchTorrentItem): void
  (e: 'open-subscribe', item: SearchTorrentItem): void
  (e: 'view-detail', id: number): void
}>()

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <div
    class="p-3.5 sm:px-5 hover:bg-[var(--v2-surface-2)]/55 transition-colors flex flex-col lg:flex-row lg:items-center justify-between gap-3"
    :class="{ 'bg-[var(--v2-accent)]/6': props.selected }"
  >
    <div class="flex items-start gap-3 min-w-0 flex-1">
      <input
        v-if="props.batchMode && props.canDownload"
        type="checkbox"
        :checked="props.selected"
        :disabled="props.batchProcessing"
        :aria-label="$t('search.action.selectResult', { title: props.item.title })"
        class="checkbox checkbox-primary checkbox-sm mt-1 shrink-0"
        @change="emit('toggle-item', props.item)"
      />

      <div
        v-if="props.item.cover_url"
        class="w-11 h-15 rounded-lg bg-[var(--v2-surface-2)] shrink-0 overflow-hidden border border-[var(--v2-border)] hidden sm:block"
      >
        <img
          :src="proxyImage(props.item.cover_url)"
          :alt="props.item.title"
          class="w-full h-full object-cover"
          loading="lazy"
          decoding="async"
        />
      </div>

      <div class="min-w-0 flex-1 space-y-1.5">
        <div class="flex flex-wrap items-center gap-1.5">
          <span
            v-if="props.item.url && props.item.url.includes('/Home/Bangumi/') && !props.item.magnet"
            class="text-[10px] font-bold px-2 py-0.5 rounded-md bg-[var(--v2-accent)] text-white"
          >
            {{ $t('search.seriesEntry') }}
          </span>
          <span
            v-else
            class="text-[10px] font-bold px-2 py-0.5 rounded-md border"
            :class="sourceBadgeClass(props.item.source)"
          >
            {{ props.item.source }}
          </span>

          <span
            v-if="props.subgroup"
            class="max-w-full truncate text-[11px] font-semibold px-2 py-0.5 rounded-md bg-[var(--v2-surface-2)] text-[var(--v2-ink)] border border-[var(--v2-border)]"
          >
            {{ props.subgroup }}
          </span>

          <span
            v-for="tag in extractQualityTags(props.item.title, t('search.quality.chinese'))"
            :key="tag"
            class="text-[10px] font-semibold px-1.5 py-0.5 rounded bg-[var(--v2-accent)]/10 text-[var(--v2-accent)] tabular-nums"
          >
            {{ tag }}
          </span>
        </div>

        <h3 class="text-sm font-semibold leading-snug text-[var(--v2-ink)] break-words select-all">
          {{ props.item.title }}
        </h3>

        <div class="flex flex-wrap items-center gap-3 text-[11px] font-mono text-[var(--v2-ink-subtle)] tabular-nums">
          <span v-if="props.item.size > 0" class="flex items-center gap-1">
            <HardDrive :size="11" /> {{ formatSize(props.item.size) }}
          </span>
          <span v-if="props.pubDateLabel" class="flex items-center gap-1">
            <Calendar :size="11" /> {{ props.pubDateLabel }}
          </span>
          <span v-if="props.item.bangumi_id">BGM: {{ props.item.bangumi_id }}</span>
        </div>
      </div>
    </div>

    <SearchResultItemActions
      class="w-full lg:w-auto justify-start sm:justify-end"
      :item="props.item" :can-download="props.canDownload" :is-direct-downloading="props.isDirectDownloading"
      :plugin-targets-count="props.pluginTargetsCount" :is-subscribed="props.isSubscribed"
      :subscribed-id="props.subscribedId" :magnet="props.magnet" :source-url="props.sourceUrl"
      @direct-download="emit('direct-download', $event)" @choose-plugin="emit('choose-plugin', $event)"
      @copy-magnet="emit('copy-magnet', $event)" @open-subscribe="emit('open-subscribe', $event)"
      @view-detail="emit('view-detail', $event)"
    />
  </div>
</template>
