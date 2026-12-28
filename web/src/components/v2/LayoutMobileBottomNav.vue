<script setup lang="ts">
export interface MobileBottomNavItem {
  path: string
  label: string
  icon: any
}

defineProps<{
  nav: MobileBottomNavItem[]
  currentPath: string
}>()
</script>

<template>
  <nav class="fixed bottom-0 left-0 right-0 z-40 bg-[var(--v2-dock-bg)] backdrop-blur-xl border-t border-[var(--v2-border)] px-1.5 py-1 flex items-center justify-around lg:hidden pb-[env(safe-area-inset-bottom,6px)]">
    <router-link
      v-for="item in nav"
      :key="item.path"
      :to="item.path"
      class="flex flex-col items-center justify-center py-1 px-1.5 rounded-lg transition-colors min-w-0 max-w-[72px]"
      :class="currentPath.startsWith(item.path) ? 'text-[var(--v2-accent)] font-semibold' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] font-medium'"
    >
      <component :is="item.icon" :size="18" class="shrink-0" />
      <span class="text-[11px] mt-0.5 max-w-[72px] truncate">{{ item.label }}</span>
    </router-link>
  </nav>
</template>
