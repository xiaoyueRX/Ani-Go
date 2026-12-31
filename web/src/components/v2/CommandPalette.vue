<script setup lang="ts">
import { ref } from 'vue'
import { Search, ArrowRight, Command } from 'lucide-vue-next'
import { useFocusTrap } from '../../composables/useFocusTrap'
import { useCommandPalette } from '../../composables/useCommandPalette'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const dialogRef = ref<HTMLElement | null>(null)
const inputRef = ref<HTMLInputElement | null>(null)

const { keyword, actions, submitSearch } = useCommandPalette(
  () => props.open,
  () => emit('close'),
)

useFocusTrap(dialogRef, {
  active: () => props.open,
  onEscape: () => emit('close'),
  initialFocus: () => inputRef.value,
})
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="fixed inset-0 z-[130] flex items-start justify-center pt-[14vh] px-4">
      <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="emit('close')"></div>
      <div
        ref="dialogRef"
        role="dialog"
        aria-modal="true"
        aria-labelledby="command-palette-title"
        class="relative w-full max-w-lg rounded-2xl bg-[var(--v2-surface)] border border-[var(--v2-border-strong)] shadow-2xl overflow-hidden z-10"
      >
        <h2 id="command-palette-title" class="sr-only">{{ $t('commandPalette.placeholder') }}</h2>
        <div class="flex items-center gap-3 px-4 h-12 border-b border-[var(--v2-border)]">
          <Search :size="16" class="text-[var(--v2-accent)] shrink-0" />
          <input
            ref="inputRef"
            v-model="keyword"
            type="text"
            :aria-label="$t('commandPalette.placeholder')"
            :placeholder="$t('commandPalette.placeholder')"
            class="w-full bg-transparent text-sm text-[var(--v2-ink)] placeholder:text-[var(--v2-ink-subtle)] focus:outline-none"
            @keydown.enter.prevent="submitSearch"
          />
          <kbd class="px-1.5 py-0.5 text-[10px] font-mono rounded bg-[var(--v2-surface-2)] border border-[var(--v2-border)] text-[var(--v2-ink-subtle)]">ESC</kbd>
        </div>

        <div class="max-h-[340px] overflow-y-auto p-2 space-y-1">
          <button
            v-if="keyword.trim()"
            type="button"
            class="w-full flex items-center justify-between gap-3 px-3 py-2.5 rounded-xl bg-[color-mix(in_srgb,var(--v2-accent)_12%,transparent)] text-[var(--v2-accent)] hover:bg-[color-mix(in_srgb,var(--v2-accent)_18%,transparent)] transition-colors text-left"
            @click="submitSearch"
          >
            <span class="flex items-center gap-2.5 text-xs font-semibold">
              <Search :size="15" />
              <span>{{ $t('commandPalette.searchPrompt', { q: keyword.trim() }) }}</span>
            </span>
            <ArrowRight :size="14" />
          </button>

          <button
            v-for="item in actions"
            :key="item.id"
            type="button"
            class="w-full flex items-center justify-between gap-3 px-3 py-2 rounded-xl text-xs font-medium text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)] transition-colors text-left"
            @click="item.run"
          >
            <span class="flex items-center gap-2.5">
              <component :is="item.icon" :size="15" class="text-[var(--v2-ink-muted)]" />
              <span>{{ item.label }}</span>
            </span>
            <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ item.group }}</span>
          </button>
        </div>

        <div class="flex items-center justify-between px-4 py-2 border-t border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60 text-[11px] text-[var(--v2-ink-subtle)]">
          <span class="flex items-center gap-1.5"><Command :size="12" /> Ani-Go Workbench</span>
          <span>Enter {{ $t('commandPalette.enterHint') }}</span>
        </div>
      </div>
    </div>
  </Teleport>
</template>
