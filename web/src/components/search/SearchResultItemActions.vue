<script setup lang="ts">
import { Download, Plus, Check, CloudUpload, Copy, ExternalLink } from 'lucide-vue-next'
import type { SearchTorrentItem } from './SearchResultList.vue'

const props = defineProps<{
  item: SearchTorrentItem
  canDownload: boolean
  isDirectDownloading: boolean
  pluginTargetsCount: number
  isSubscribed: boolean
  subscribedId?: number
  magnet: string
  sourceUrl: string
}>()

const emit = defineEmits<{
  (e: 'direct-download', item: SearchTorrentItem): void
  (e: 'choose-plugin', item: SearchTorrentItem): void
  (e: 'copy-magnet', item: SearchTorrentItem): void
  (e: 'open-subscribe', item: SearchTorrentItem): void
  (e: 'view-detail', id: number): void
}>()
</script>

<template>
  <div class="flex items-center gap-1.5 shrink-0 flex-wrap">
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
      :aria-label="$t('search.plugin.open')"
      @click="emit('choose-plugin', props.item)"
    >
      <CloudUpload :size="13" />
    </button>

    <button
      v-if="props.magnet"
      type="button"
      class="v2-btn v2-btn-sm"
      :title="$t('search.action.copyMagnet')"
      :aria-label="$t('search.action.copyMagnet')"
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
      :aria-label="$t('search.action.openSource')"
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
</template>
