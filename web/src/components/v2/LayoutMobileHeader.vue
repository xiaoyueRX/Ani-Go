<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Menu, Bell, Palette, Sun, Moon, Languages, LogOut } from 'lucide-vue-next'

defineProps<{
  currentVersion: string
  unreadAlertCount: number
  currentTheme: string
  themeLabel: string
  username: string
  resolvedAvatarSrc: string
  userInitial: string
  isDrawerOpen: boolean
  isUserMenuOpen: boolean
}>()

const emit = defineEmits<{
  openDrawer: []
  openAlertCenter: []
  toggleUserMenu: []
  openThemeStudio: []
  toggleTheme: []
  toggleLanguage: []
  avatarError: []
  logout: []
}>()

const { t, locale } = useI18n()
</script>

<template>
  <!-- 移动端顶栏：唯一 header，长版本字符串 min-w-0 truncate 防挤出 -->
  <header class="sticky top-0 z-30 flex h-[calc(3.5rem+env(safe-area-inset-top,0px))] pt-[env(safe-area-inset-top,0px)] pl-[calc(0.5rem+env(safe-area-inset-left,0px))] pr-[calc(0.5rem+env(safe-area-inset-right,0px))] sm:pl-[calc(0.75rem+env(safe-area-inset-left,0px))] sm:pr-[calc(0.75rem+env(safe-area-inset-right,0px))] w-full items-center justify-between gap-1 bg-[var(--v2-dock-bg)] backdrop-blur-xl border-b border-[var(--v2-border)] lg:hidden">
    <button type="button" class="w-9 h-9 shrink-0 rounded-lg flex items-center justify-center text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)]" :aria-label="t('nav.menu')" :aria-expanded="isDrawerOpen" @click="emit('openDrawer')">
      <Menu :size="19" />
    </button>
    <router-link to="/subscriptions" class="flex flex-1 min-w-0 items-center justify-center gap-1.5 sm:gap-2 px-1 sm:px-2 no-underline overflow-hidden" :aria-label="t('nav.subscriptions')">
      <img src="/logo.png" alt="Ani-Go" class="w-6 h-6 shrink-0 rounded-md object-cover border border-[var(--v2-border)]" />
      <span class="shrink-0 text-sm font-bold tracking-tight whitespace-nowrap text-[var(--v2-ink)]">Ani-Go</span>
      <span v-if="currentVersion" :title="currentVersion" class="v2-pill font-mono text-[10px] min-w-0 max-w-[110px] truncate">{{ currentVersion }}</span>
    </router-link>
    <div class="flex items-center gap-1.5 shrink-0">
      <button type="button" class="relative w-8 h-8 rounded-lg flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-accent)] hover:bg-[var(--v2-surface-2)]" :aria-label="t('notifyCenter.drawer.title')" @click="emit('openAlertCenter')">
        <Bell :size="17" />
        <span v-if="unreadAlertCount > 0" class="absolute top-0.5 right-0.5 w-2 h-2 rounded-full bg-red-500 ring-2 ring-[var(--v2-dock-bg)]"></span>
      </button>
      <div class="relative shrink-0" data-user-menu>
        <button type="button" class="avatar w-8 h-8 rounded-full overflow-hidden flex items-center justify-center text-xs font-bold border border-[var(--v2-border-strong)]" aria-haspopup="menu" :aria-label="username || 'admin'" :aria-expanded="isUserMenuOpen" :style="!resolvedAvatarSrc ? { background: 'linear-gradient(135deg, var(--v2-accent) 0%, #fb923c 100%)', color: '#fff' } : undefined" @click.stop="emit('toggleUserMenu')">
          <img v-if="resolvedAvatarSrc" :src="resolvedAvatarSrc" :alt="username || 'admin'" class="w-full h-full object-cover" @error="emit('avatarError')" />
          <span v-else>{{ userInitial }}</span>
        </button>
        <div v-if="isUserMenuOpen" class="absolute right-0 mt-2 w-48 v2-panel p-1.5 shadow-xl z-50 border border-[var(--v2-border-strong)]">
          <ul class="m-0 p-0 list-none"><li class="px-3 py-1.5 text-xs font-semibold text-[var(--v2-ink-muted)] truncate">{{ username || 'admin' }}</li></ul>
          <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium hover:bg-[var(--v2-surface-2)]" @click="emit('openThemeStudio')"><Palette :size="14" class="text-[var(--v2-accent)]" /><span>{{ t('nav.themes') }}</span></button>
          <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium hover:bg-[var(--v2-surface-2)]" @click="emit('toggleTheme')"><Sun v-if="currentTheme === 'anigo-dark'" :size="14" class="text-[var(--v2-accent)]" /><Moon v-else :size="14" class="text-[var(--v2-accent)]" /><span>{{ themeLabel }}</span></button>
          <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium hover:bg-[var(--v2-surface-2)]" @click="emit('toggleLanguage')"><Languages :size="14" class="text-[var(--v2-accent)]" /><span>{{ locale === 'zh' ? 'English' : '中文' }}</span></button>
          <div class="my-1 border-t border-[var(--v2-border)]"></div>
          <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium text-red-400 hover:bg-red-500/10" @click="emit('logout')"><LogOut :size="14" /><span>{{ t('nav.logout') }}</span></button>
        </div>
      </div>
    </div>
  </header>
</template>
