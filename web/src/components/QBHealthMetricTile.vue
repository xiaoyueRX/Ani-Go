<script setup lang="ts">
import type { Component } from 'vue'

defineProps<{
  label: string
  value: string | number
  subtext?: string
  cardClass?: string
  labelClass?: string
  valueClass?: string
  subtextClass?: string
  title?: string
  icon?: Component
}>()
</script>

<template>
  <div
    class="rounded-xl border px-3 py-2.5 min-w-0 transition-colors"
    :class="cardClass || 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]'"
    :title="title"
  >
    <div class="flex items-center gap-1 text-[11px] truncate" :class="labelClass || 'text-[var(--v2-ink-muted)]'">
      <component :is="icon" v-if="icon" :size="11" class="shrink-0" />
      <span class="truncate">{{ label }}</span>
    </div>
    <div class="mt-0.5 flex items-baseline justify-between gap-1 font-mono tabular-nums">
      <span class="text-base font-bold truncate" :class="valueClass || 'text-[var(--v2-ink)]'">
        {{ value }}
      </span>
      <span v-if="subtext" class="text-[10px] truncate" :class="subtextClass || 'text-[var(--v2-ink-subtle)]'">
        {{ subtext }}
      </span>
    </div>
  </div>
</template>
