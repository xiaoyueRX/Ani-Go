<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import {
  Download, Plus, Check, HardDrive, Calendar, CloudUpload, Copy, ExternalLink
} from 'lucide-vue-next'
import type { SearchTorrentItem } from './SearchResultList.vue'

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

function proxyImage(url: string | undefined): string {
  if (!url) return ''
  if (url.startsWith('http') || url.startsWith('//')) {
    const target = url.startsWith('//') ? 'https:' + url : url
    return `/api/proxy/image?url=${encodeURIComponent(target)}`
  }
  return url
}

function extractQualityTags(title: string): string[] {
  const hits: string[] = []
  const patterns: [RegExp, string][] = [
    [/2160p|4K/i, '4K'],
    [/1080p/i, '1080P'],
    [/720p/i, '720P'],
    [/HEVC|x265|H\.265/i, 'HEVC'],
    [/简日|简繁|CHS|CHT/i, t('search.quality.chinese')],
  ]
  for (const [re, label] of patterns) {
    if (re.test(title) && !hits.includes(label)) hits.push(label)
  }
  return hits.slice(0, 3)
}

function formatSize(size: number): string {
  if (!size || size <= 0) return '0 B'
  const mb = size / 1024 / 1024
  return mb >= 1024 ? (mb / 1024).toFixed(2) + ' GB' : mb.toFixed(1) + ' MB'
}

function sourceBadgeClass(source: string): string {
  const map: Record<string, string> = {
    Mikan: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/30',
    Nyaa: 'bg-sky-500/12 text-sky-400 border-sky-500/30',
    'ACG.RIP': 'bg-emerald-500/12 text-emerald-400 border-emerald-500/30',
    AnimeTosho: 'bg-violet-500/12 text-violet-400 border-violet-500/30',
  }
  return map[source] || 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
}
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
            class="text-[11px] font-semibold px-2 py-0.5 rounded-md bg-[var(--v2-surface-2)] text-[var(--v2-ink)] border border-[var(--v2-border)]"
          >
            {{ props.subgroup }}
          </span>

          <span
            v-for="tag in extractQualityTags(props.item.title)"
            :key="tag"
            class="text-[10px] font-mono font-semibold px-1.5 py-0.5 rounded bg-[var(--v2-accent)]/10 text-[var(--v2-accent)]"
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

    <div class="flex items-center gap-1.5 shrink-0 flex-wrap w-full lg:w-auto justify-start sm:justify-end">
      <button
        v-if="props.canDownload"
        type="button"
        :disabled="props.isDirectDownloading"
        class="v2-btn v2-btn-sm text-[var(--v2-accent)]"
        :title="$t('search.action.downloadDirect')"
        @click="emit('direct-download', props.item)"
      >
        <Download :size="13" />
        <span>{{ $t('search.action.downloadDirect') }}</span>
      </button>

      <button
        v-if="props.magnet && props.pluginTargetsCount > 0"
        type="button"
        class="v2-btn v2-btn-sm"
        :title="$t('search.plugin.open')"
        @click="emit('choose-plugin', props.item)"
      >
        <CloudUpload :size="13" />
      </button>

      <button
        v-if="props.magnet"
        type="button"
        class="v2-btn v2-btn-sm"
        :title="$t('search.action.copyMagnet')"
        @click="emit('copy-magnet', props.item)"
      >
        <Copy :size="13" />
        <span class="hidden sm:inline">{{ $t('search.action.copyMagnet') }}</span>
      </button>

      <a
        v-if="props.sourceUrl"
        :href="props.sourceUrl"
        target="_blank"
        rel="noopener noreferrer"
        class="v2-btn v2-btn-sm w-8 px-0"
        :title="$t('search.action.openSource')"
      >
        <ExternalLink :size="13" />
      </a>

      <button
        v-if="props.isSubscribed && props.subscribedId"
        type="button"
        class="v2-btn v2-btn-sm bg-emerald-500/15 border-emerald-500/40 text-emerald-400 hover:bg-emerald-500/25"
        @click="emit('view-detail', props.subscribedId)"
      >
        <Check :size="13" />
        <span>{{ $t('search.action.viewDetail') }}</span>
      </button>
      <button
        v-else
        type="button"
        class="v2-btn v2-btn-sm"
        :class="props.isSubscribed ? 'bg-emerald-500/20 border-emerald-500/40 text-emerald-400' : 'v2-btn-primary'"
        :disabled="props.isSubscribed"
        @click="emit('open-subscribe', props.item)"
      >
        <component :is="props.isSubscribed ? Check : Plus" :size="13" />
        <span>{{ props.isSubscribed ? $t('search.action.subscribed') : $t('search.action.subscribe') }}</span>
      </button>
    </div>
  </div>
</template>
