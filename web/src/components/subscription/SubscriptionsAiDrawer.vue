<script setup lang="ts">
import { ref } from 'vue'
import { Check, RefreshCw, Search, SlidersHorizontal, Sparkles } from 'lucide-vue-next'
import { useFocusTrap } from '../../composables/useFocusTrap'

const props = defineProps<{
  open: boolean
  aiInput: string
  aiParsing: boolean
  aiResult: any | null
  aiSubscribing: boolean
}>()

const emit = defineEmits<{
  (e: 'update:aiInput', val: string): void
  (e: 'parse'): void
  (e: 'subscribe'): void
  (e: 'adjust-rules'): void
  (e: 'search', title: string): void
  (e: 'close'): void
}>()

const dialogRef = ref<HTMLElement | null>(null)
useFocusTrap(dialogRef, {
  active: () => props.open,
  onEscape: () => emit('close'),
})
</script>

<template>
  <Transition name="fade">
    <div
      v-if="open"
      ref="dialogRef"
      role="dialog"
      aria-modal="true"
      aria-labelledby="subs-ai-drawer-title"
      tabindex="-1"
      class="v2-panel-muted p-3.5 space-y-3 border border-[var(--v2-accent)]/25 focus:outline-none"
    >
      <h3 id="subs-ai-drawer-title" class="sr-only">{{ $t('subs.quickSubscribeBtn') }}</h3>
      <div class="flex flex-col sm:flex-row gap-2">
        <input
          id="subs-ai-drawer-input"
          :value="aiInput"
          type="text"
          :aria-label="$t('subs.quickSubscribePlaceholder')"
          :placeholder="$t('subs.quickSubscribePlaceholder')"
          class="v2-input flex-1"
          @input="emit('update:aiInput', ($event.target as HTMLInputElement).value)"
          @keyup.enter="emit('parse')"
        />
        <button
          type="button"
          class="v2-btn v2-btn-primary shrink-0"
          :disabled="aiParsing || !aiInput.trim()"
          @click="emit('parse')"
        >
          <RefreshCw v-if="aiParsing" :size="14" class="animate-spin" />
          <Sparkles v-else :size="14" />
          <span>{{ aiParsing ? $t('subs.quickSubscribeParsing') : $t('subs.quickSubscribeBtn') }}</span>
        </button>
      </div>
      <div v-if="aiResult" class="v2-panel p-3 flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2 text-xs">
          <span class="px-2 py-0.5 rounded-full bg-[var(--v2-accent)] text-white font-semibold">
            {{ aiResult.action === 'subscribe' ? $t('subsP10.actionSubscribe') : aiResult.action }}
          </span>
          <span class="font-semibold text-[var(--v2-ink)]">{{ aiResult.title }}</span>
          <span class="v2-pill font-mono">S{{ aiResult.season || 1 }}</span>
          <span v-if="aiResult.subgroup_pref" class="v2-pill">{{ aiResult.subgroup_pref }}</span>
        </div>
        <div class="flex flex-wrap items-center gap-1.5">
          <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="aiSubscribing" @click="emit('subscribe')">
            <Check :size="12" />
            <span>{{ $t('subs.oneClickSubscribe') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-sm" @click="emit('adjust-rules')">
            <SlidersHorizontal :size="12" />
            <span>{{ $t('subs.adjustRules') }}</span>
          </button>
          <button type="button" class="v2-btn v2-btn-sm" @click="emit('search', aiResult.title)">
            <Search :size="12" />
            <span>{{ $t('subs.goToSearch') }}</span>
          </button>
        </div>
      </div>
    </div>
  </Transition>
</template>
