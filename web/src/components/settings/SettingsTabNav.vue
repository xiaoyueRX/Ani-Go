<script setup lang="ts">
import type { Component } from 'vue'

export interface SettingsTabItem {
  key: string
  label: string
  icon: Component
}

export interface SettingsTabGroup {
  name: string
  tabs: SettingsTabItem[]
}

defineProps<{
  activeTab: string
  allFlatTabs: SettingsTabItem[]
  tabGroups: SettingsTabGroup[]
}>()

const emit = defineEmits<{
  (e: 'select', key: string): void
}>()
</script>

<template>
  <!-- 移动端横向标签条（带左右渐变遮罩提示可横滑） -->
  <div class="lg:hidden w-full sticky top-[calc(3.5rem+env(safe-area-inset-top,0px))] z-20">
    <div class="pointer-events-none absolute inset-y-0 left-0 w-5 rounded-l-xl bg-gradient-to-r from-[var(--v2-surface)] to-transparent z-10"></div>
    <div class="pointer-events-none absolute inset-y-0 right-0 w-5 rounded-r-xl bg-gradient-to-l from-[var(--v2-surface)] to-transparent z-10"></div>
    <div class="w-full overflow-x-auto overscroll-x-contain touch-pan-x no-scrollbar flex items-center gap-1.5 v2-panel p-1.5 px-3">
      <button
        v-for="tab in allFlatTabs"
        :key="tab.key"
        type="button"
        @click="emit('select', tab.key)"
        class="px-3 py-1.5 rounded-lg text-xs font-semibold whitespace-nowrap flex items-center gap-1.5 shrink-0 transition-colors cursor-pointer"
        :class="activeTab === tab.key ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)]'"
      >
        <component :is="tab.icon" :size="13" />
        <span>{{ tab.label }}</span>
      </button>
    </div>
  </div>

  <!-- 桌面端左侧粘性分类栏 -->
  <aside class="hidden lg:block w-60 shrink-0 lg:sticky lg:top-20 v2-panel p-3 space-y-4">
    <div v-for="group in tabGroups" :key="group.name" class="space-y-1">
      <div class="px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)]">
        {{ group.name }}
      </div>
      <button
        v-for="tab in group.tabs"
        :key="tab.key"
        type="button"
        @click="emit('select', tab.key)"
        class="w-full flex items-center justify-between px-2.5 py-2 rounded-lg text-[13px] transition-colors cursor-pointer"
        :class="activeTab === tab.key
          ? 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] font-semibold'
          : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)] font-medium'"
      >
        <div class="flex items-center gap-2 min-w-0">
          <component :is="tab.icon" :size="15" class="shrink-0" />
          <span class="truncate">{{ tab.label }}</span>
        </div>
        <span v-if="activeTab === tab.key" class="w-1.5 h-1.5 rounded-full bg-[var(--v2-accent)] shrink-0"></span>
      </button>
    </div>
  </aside>
</template>

<style scoped>
.no-scrollbar { -ms-overflow-style: none; scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
</style>
