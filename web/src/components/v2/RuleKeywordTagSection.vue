<script setup lang="ts">
import { Plus, X } from 'lucide-vue-next'

const props = defineProps<{
  label: string
  hint: string
  placeholder: string
  tags: string[]
  input: string
  presets: string[]
  tone: 'emerald' | 'red'
  prefix: '+' | '-'
}>()

const emit = defineEmits<{
  'update:input': [value: string]
  'add': [value: string]
  'remove': [value: string]
  'toggle-preset': [value: string]
}>()

function isSelected(tag: string) {
  return props.tags.some(item => item.toLowerCase() === tag.toLowerCase())
}
</script>

<template>
  <div class="space-y-2 pt-2 border-t border-[var(--v2-border)]">
    <div class="flex flex-wrap items-center justify-between gap-1 text-xs">
      <span class="font-semibold text-[var(--v2-ink)]">{{ label }}</span>
      <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ hint }}</span>
    </div>
    <div v-if="tags.length" class="flex flex-wrap gap-2">
      <span
        v-for="tag in tags"
        :key="tag"
        class="inline-flex items-center gap-1 px-2.5 min-h-[28px] rounded-full border text-xs font-medium"
        :class="tone === 'emerald'
          ? 'bg-emerald-500/15 border-emerald-500/30 text-emerald-400'
          : 'bg-red-500/15 border-red-500/30 text-red-400'"
      >
        <span>{{ tag }}</span>
        <button
          type="button"
          class="hover:text-white cursor-pointer p-0.5"
          :aria-label="$t('common.remove')"
          @click="emit('remove', tag)"
        >
          <X :size="12" />
        </button>
      </span>
    </div>
    <div class="flex gap-2">
      <input
        :value="input"
        type="text"
        class="v2-input h-9 text-xs flex-1 min-w-0"
        :placeholder="placeholder"
        @input="emit('update:input', ($event.target as HTMLInputElement).value)"
        @keydown.enter.prevent="emit('add', input)"
      />
      <button
        type="button"
        class="v2-btn v2-btn-sm shrink-0 min-h-[34px]"
        :disabled="!input.trim()"
        @click="emit('add', input)"
      >
        <Plus :size="13" />
        <span>{{ $t('ruleEditor.addBtn') }}</span>
      </button>
    </div>
    <div class="flex flex-wrap items-center gap-2 text-[11px]">
      <span class="text-[var(--v2-ink-subtle)]">{{ $t('ruleEditor.commonLabel') }}</span>
      <button
        v-for="preset in presets"
        :key="preset"
        type="button"
        @click="emit('toggle-preset', preset)"
        class="min-h-[34px] px-2.5 py-1 rounded border transition-colors cursor-pointer"
        :class="isSelected(preset)
          ? (tone === 'emerald'
            ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-400 font-semibold'
            : 'bg-red-500/15 border-red-500/40 text-red-400 font-semibold')
          : 'bg-[var(--v2-surface)] border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
      >
        {{ prefix }} {{ preset }}
      </button>
    </div>
  </div>
</template>
