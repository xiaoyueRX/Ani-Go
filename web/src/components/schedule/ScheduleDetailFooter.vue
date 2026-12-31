<script setup lang="ts">
import { Check, Loader2, Search, SlidersHorizontal } from 'lucide-vue-next'

defineProps<{
  selectedItem: any
  isAuthenticated: boolean
  isSubscribed: boolean
  subscribedId: string | number | null
  modalSelectedSubgroupsCount: number
  modalSubscribing: boolean
}>()

const emit = defineEmits<{
  (e: 'subscribe'): void
  (e: 'openCustomForm'): void
  (e: 'viewDetail', id: string | number): void
  (e: 'searchAnime', title: string): void
}>()
</script>

<template>
  <!-- 固定底部操作栏 -->
  <div class="shrink-0 px-3.5 sm:px-5 py-3 border-t border-[var(--v2-border)] bg-[var(--v2-surface)]">
    <div v-if="isSubscribed" class="flex items-center gap-2">
      <button v-if="subscribedId" type="button" class="v2-btn v2-btn-primary flex-1 min-w-0" @click="emit('viewDetail', subscribedId)">
        <span class="truncate">{{ $t('schedule.modal.viewDetail') }}</span>
      </button>
      <button type="button" class="v2-btn shrink-0" :class="{ 'flex-1': !subscribedId }" @click="emit('searchAnime', selectedItem?.title || '')">
        <Search :size="15" />
        <span>{{ $t('schedule.modal.searchAndSub') }}</span>
      </button>
    </div>

    <div v-else-if="isAuthenticated" class="flex items-center gap-1.5 sm:gap-2">
      <button type="button" class="v2-btn v2-btn-primary flex-1 min-w-0 px-2.5 sm:px-4" :disabled="modalSubscribing" @click="emit('subscribe')">
        <Loader2 v-if="modalSubscribing" :size="14" class="animate-spin shrink-0" />
        <Check v-else :size="14" class="shrink-0" />
        <span class="truncate">{{ modalSubscribing ? $t('schedule.modal.subscribing') : $t('schedule.modal.directSub') }}</span>
        <span v-if="!modalSubscribing && modalSelectedSubgroupsCount > 0" class="font-mono tabular-nums text-[11px] opacity-85 shrink-0">({{ modalSelectedSubgroupsCount }})</span>
      </button>
      <button type="button" class="v2-btn shrink-0 px-2.5 sm:px-3" :title="$t('schedule.modal.customRules')" :aria-label="$t('schedule.modal.customRules')" @click="emit('openCustomForm')">
        <SlidersHorizontal :size="14" />
        <span class="hidden sm:inline">{{ $t('schedule.modal.customRules') }}</span>
      </button>
      <button type="button" class="v2-btn shrink-0 px-2.5 sm:px-3" :title="$t('schedule.modal.searchAndSub')" :aria-label="$t('schedule.modal.searchAndSub')" @click="emit('searchAnime', selectedItem?.title || '')">
        <Search :size="14" />
      </button>
    </div>

    <button v-else type="button" class="v2-btn v2-btn-primary w-full" @click="emit('searchAnime', selectedItem?.title || '')">
      <Search :size="15" />
      <span>{{ $t('schedule.modal.searchAndSub') }}</span>
    </button>
  </div>
</template>
