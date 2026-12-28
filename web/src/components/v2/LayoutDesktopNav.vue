<script setup lang="ts">
import type { Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Search, Bell, Palette, Sun, Moon, Languages, Settings, LogOut,
} from 'lucide-vue-next'

interface NavItem {
  path: string
  label: string
  icon: Component
}

defineProps<{
  nav: NavItem[]
  currentVersion: string
  unreadAlertCount: number
  currentTheme: 'anigo-dark' | 'anigo-light'
  themeLabel: string
  username: string
  resolvedAvatarSrc: string
  userInitial: string
  isUserMenuOpen: boolean
}>()

const emit = defineEmits<{
  (e: 'open-command-palette'): void
  (e: 'open-alert-center'): void
  (e: 'open-theme-studio'): void
  (e: 'toggle-theme'): void
  (e: 'toggle-language'): void
  (e: 'toggle-user-menu'): void
  (e: 'close-user-menu'): void
  (e: 'avatar-error'): void
  (e: 'logout'): void
}>()

const router = useRouter()
const route = useRoute()
const { t, locale } = useI18n()
</script>

<template>
  <!-- 桌面端悬浮玻璃顶栏（必须用 nav 而非 header，保证移动端 header 契约） -->
  <nav class="hidden lg:block sticky top-0 z-30 border-b border-[var(--v2-border)] bg-[var(--v2-dock-bg)] backdrop-blur-xl select-none">
    <div class="max-w-[1440px] mx-auto h-16 px-6 flex items-center justify-between gap-4">
      <!-- 左侧品牌 + 脉冲在线指示 + Mono 版本号 -->
      <div class="flex items-center gap-3 min-w-0 shrink-0">
        <button
          type="button"
          class="flex items-center gap-2.5 group cursor-pointer bg-transparent border-0 p-0 text-left"
          @click="router.push('/subscriptions')"
        >
          <img
            src="/logo.png"
            alt="Ani-Go"
            class="w-8 h-8 rounded-xl object-cover border border-[var(--v2-border-strong)] shadow-xs transition-transform group-hover:scale-105"
          />
          <div class="flex items-center gap-2">
            <span class="text-[15px] font-bold tracking-tight text-[var(--v2-ink)]">Ani-Go</span>
            <span class="relative flex h-2 w-2" :title="t('nav.engineOnline')">
              <span class="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75"></span>
              <span class="relative inline-flex rounded-full h-2 w-2 bg-emerald-500"></span>
            </span>
          </div>
        </button>
        <span
          v-if="currentVersion"
          :title="currentVersion"
          class="v2-pill font-mono text-[11px] max-w-[116px] truncate"
        >
          {{ currentVersion }}
        </span>
      </div>

      <!-- 中央悬浮胶囊导航 Dock（5 个核心路由） -->
      <div class="v2-nav-dock shadow-xs">
        <router-link
          v-for="item in nav"
          :key="item.path"
          :to="item.path"
          class="flex items-center gap-2 px-3.5 py-1.5 rounded-full text-[13px] font-medium transition-all duration-150 whitespace-nowrap"
          :class="route.path.startsWith(item.path)
            ? 'bg-[var(--v2-accent)] text-white font-semibold shadow-sm'
            : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:bg-[var(--v2-surface)]'"
        >
          <component :is="item.icon" :size="15" class="shrink-0" />
          <span>{{ item.label }}</span>
        </router-link>
      </div>

      <!-- 右侧全局指令入口 + 主题/语言开关 + 安全头像菜单 -->
      <div class="flex items-center gap-2 shrink-0">
        <button
          type="button"
          class="h-8 px-2.5 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface-2)] hover:border-[var(--v2-border-strong)] text-xs text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] flex items-center gap-2 transition-colors cursor-pointer"
          :title="t('nav.commandPalette')"
          @click="emit('open-command-palette')"
        >
          <Search :size="13" />
          <span class="hidden xl:inline">{{ t('nav.jump') }}</span>
          <kbd class="font-mono text-[10px] px-1.5 py-0.5 rounded bg-[var(--v2-surface)] border border-[var(--v2-border)] text-[var(--v2-ink-subtle)]">⌘K</kbd>
        </button>

        <button
          type="button"
          class="relative w-8 h-8 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-accent)] transition-colors cursor-pointer"
          :title="t('notifyCenter.drawer.title')"
          :aria-label="t('notifyCenter.drawer.title')"
          @click="emit('open-alert-center')"
        >
          <Bell :size="15" />
          <span
            v-if="unreadAlertCount > 0"
            class="absolute -top-1 -right-1 min-w-[16px] h-4 px-1 rounded-full bg-red-500 text-white text-[9px] font-bold flex items-center justify-center leading-none shadow-xs"
          >
            {{ unreadAlertCount > 99 ? '99+' : unreadAlertCount }}
          </span>
        </button>

        <button
          type="button"
          class="w-8 h-8 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-accent)] transition-colors cursor-pointer"
          :title="t('nav.themes')"
          :aria-label="t('nav.themes')"
          @click="emit('open-theme-studio')"
        >
          <Palette :size="15" />
        </button>

        <button
          type="button"
          class="w-8 h-8 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] hover:bg-[var(--v2-surface-2)] flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] transition-colors cursor-pointer"
          :title="themeLabel"
          :aria-label="themeLabel"
          @click="emit('toggle-theme')"
        >
          <Sun v-if="currentTheme === 'anigo-dark'" :size="15" />
          <Moon v-else :size="15" />
        </button>

        <button
          type="button"
          class="h-8 px-2.5 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] hover:bg-[var(--v2-surface-2)] flex items-center gap-1.5 text-xs font-semibold text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] transition-colors cursor-pointer"
          :title="locale === 'zh' ? 'English' : '中文'"
          @click="emit('toggle-language')"
        >
          <Languages :size="13" class="text-[var(--v2-accent)]" />
          <span>{{ locale === 'zh' ? 'EN' : '中' }}</span>
        </button>

        <!-- 账户菜单 -->
        <div class="relative" data-user-menu>
          <button
            type="button"
            :aria-expanded="isUserMenuOpen"
            class="flex items-center gap-2 pl-1 pr-2.5 py-1 rounded-full border border-[var(--v2-border)] bg-[var(--v2-surface)] hover:border-[var(--v2-border-strong)] transition-colors cursor-pointer"
            @click.stop="emit('toggle-user-menu')"
          >
            <div
              class="w-7 h-7 rounded-full overflow-hidden flex items-center justify-center text-xs font-bold shrink-0"
              :style="!resolvedAvatarSrc ? { background: 'linear-gradient(135deg, var(--v2-accent) 0%, #fb923c 100%)', color: '#fff' } : undefined"
            >
              <img
                v-if="resolvedAvatarSrc"
                :src="resolvedAvatarSrc"
                :alt="username || 'admin'"
                class="w-full h-full object-cover"
                @error="emit('avatar-error')"
              />
              <span v-else>{{ userInitial }}</span>
            </div>
            <span class="text-xs font-semibold max-w-[84px] truncate text-[var(--v2-ink)]">{{ username || 'admin' }}</span>
          </button>

          <Transition name="fade">
            <div
              v-if="isUserMenuOpen"
              class="absolute right-0 mt-2 w-52 v2-panel p-1.5 shadow-2xl z-50 border border-[var(--v2-border-strong)]"
            >
              <div class="px-3 py-2 border-b border-[var(--v2-border)] mb-1">
                <div class="text-xs font-semibold text-[var(--v2-ink)] truncate">{{ username || 'admin' }}</div>
                <div class="text-[11px] text-emerald-500 flex items-center gap-1.5 mt-0.5">
                  <span class="w-1.5 h-1.5 rounded-full bg-emerald-500"></span>
                  <span>{{ t('nav.activeNow') }}</span>
                </div>
              </div>
              <router-link
                to="/settings?tab=account"
                class="flex items-center gap-2.5 px-3 py-2 rounded-lg text-xs font-medium text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)] transition-colors"
                @click="emit('close-user-menu')"
              >
                <Settings :size="14" />
                <span>{{ t('nav.accountSecurity') }}</span>
              </router-link>
              <button
                type="button"
                class="w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-xs font-medium text-red-400 hover:bg-red-500/10 transition-colors cursor-pointer"
                @click="emit('logout')"
              >
                <LogOut :size="14" />
                <span>{{ t('nav.logout') }}</span>
              </button>
            </div>
          </Transition>
        </div>
      </div>
    </div>
  </nav>
</template>
