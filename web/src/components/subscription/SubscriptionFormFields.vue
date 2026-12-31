<script setup lang="ts">
import { LayoutGrid } from 'lucide-vue-next'
import SubscriptionRuleEditor from '../v2/SubscriptionRuleEditor.vue'

defineProps<{
  mode: 'manual' | 'rss'
  titleCN: string
  season: number
  animeType: string
  subgroupName: string
  bangumiId: string
  rssUrl: string
  customPath: string
  filterJson: string
  excludedKeywords: string
  allowedSubgroups: string
  subgroupSuggestions: string[]
  rssPreviewing: boolean
}>()

const emit = defineEmits<{
  'update:titleCN': [value: string]
  'update:season': [value: number]
  'update:animeType': [value: string]
  'update:subgroupName': [value: string]
  'update:bangumiId': [value: string]
  'update:rssUrl': [value: string]
  'update:customPath': [value: string]
  'update:filterJson': [value: string]
  'update:excludedKeywords': [value: string]
  'update:allowedSubgroups': [value: string]
  preview: []
}>()
</script>

<template>
  <div class="grid grid-cols-1 sm:grid-cols-12 gap-4">
    <div class="sm:col-span-6 space-y-1.5">
      <label for="sub-form-title-cn" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.title') }}</label>
      <div class="relative">
        <LayoutGrid :size="15" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)]" />
        <input id="sub-form-title-cn" :value="titleCN" type="text" class="v2-input pl-9" :placeholder="$t('form.placeholder.title')" required @input="emit('update:titleCN', ($event.target as HTMLInputElement).value)" />
      </div>
    </div>
    <div class="sm:col-span-3 space-y-1.5">
      <label for="sub-form-season" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.season') }}</label>
      <input id="sub-form-season" :value="season" type="number" min="0" max="99" class="v2-input font-mono" @input="emit('update:season', Number(($event.target as HTMLInputElement).value))" />
    </div>
    <div class="sm:col-span-3 space-y-1.5">
      <label for="sub-form-anime-type" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.type') }}</label>
      <!-- Backend database & progress calculation rely on Chinese anime_type contract -->
      <select id="sub-form-anime-type" :value="animeType" class="v2-select-sm w-full text-xs" @change="emit('update:animeType', ($event.target as HTMLSelectElement).value)">
        <option value="TV">{{ $t('edit.types.tv') }}</option>
        <option value="剧场版">{{ $t('edit.types.movie') }}</option>
        <option value="OVA">{{ $t('edit.types.ova') }}</option>
        <option value="特别篇">{{ $t('edit.types.special') }}</option>
      </select>
    </div>
  </div>

  <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
    <div class="space-y-1.5">
      <label for="sub-form-subgroup" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.subgroup') }}</label>
      <input id="sub-form-subgroup" :value="subgroupName" type="text" list="form-known-subgroups" class="v2-input" :placeholder="$t('form.placeholder.subgroup')" @input="emit('update:subgroupName', ($event.target as HTMLInputElement).value)" />
      <datalist id="form-known-subgroups">
        <option v-for="sg in subgroupSuggestions" :key="sg" :value="sg" />
      </datalist>
    </div>
    <div class="space-y-1.5">
      <label for="sub-form-bangumi-id" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.bangumiId') }}</label>
      <input id="sub-form-bangumi-id" :value="bangumiId" type="text" class="v2-input font-mono" :placeholder="$t('form.placeholder.bangumiId')" @input="emit('update:bangumiId', ($event.target as HTMLInputElement).value)" />
    </div>
  </div>

  <div v-if="mode === 'manual'" class="space-y-1.5">
    <label for="sub-form-rss-url" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.rssUrl') }}</label>
    <div class="flex gap-2 min-w-0">
      <input id="sub-form-rss-url" :value="rssUrl" type="text" class="v2-input flex-1 min-w-0 font-mono text-xs" :placeholder="$t('form.rss.placeholder')" @input="emit('update:rssUrl', ($event.target as HTMLInputElement).value)" />
      <button v-if="rssUrl.trim()" type="button" class="v2-btn v2-btn-sm shrink-0" :disabled="rssPreviewing" @click="emit('preview')">
        {{ rssPreviewing ? $t('form.rss.parsing') : $t('form.rss.parseBtn') }}
      </button>
    </div>
  </div>

  <div class="space-y-1.5">
    <label for="sub-form-custom-path" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.path') }}</label>
    <input id="sub-form-custom-path" :value="customPath" type="text" class="v2-input font-mono text-xs" :placeholder="$t('form.placeholder.path')" @input="emit('update:customPath', ($event.target as HTMLInputElement).value)" />
  </div>

  <div class="space-y-2 pt-1 border-t border-[var(--v2-border)]">
    <div class="flex items-center justify-between">
      <span class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('form.label.rules') }}</span>
      <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('form.label.rulesHint') }}</span>
    </div>
    <SubscriptionRuleEditor
      :filter-json="filterJson"
      :excluded-keywords="excludedKeywords"
      :allowed-subgroups="allowedSubgroups"
      :subgroup-suggestions="subgroupSuggestions"
      @update:filter-json="emit('update:filterJson', $event)"
      @update:excluded-keywords="emit('update:excludedKeywords', $event)"
      @update:allowed-subgroups="emit('update:allowedSubgroups', $event)"
    />
  </div>
</template>
