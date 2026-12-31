<script setup lang="ts">
import type { Component } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  X, Bell, Palette, Sun, Moon, Languages, LogOut,
} from 'lucide-vue-next'

interface NavItem {
  path: string
  label: string
  icon: Component
}

defineProps<{
  isOpen: boolean
  nav: NavItem[]
  currentVersion?: string
  unreadAlertCount: number
  currentTheme: 'anigo-dark' | 'anigo-light'
  themeLabel: string
  username: string
  resolvedAvatarSrc: string
  userInitial: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'open-alert-center'): void
  (e: 'open-theme-studio'): void
  (e: 'toggle-theme'): void
  (e: 'toggle-language'): void
  (e: 'avatar-error'): void
  (e: 'logout'): void
}>()

const route = useRoute()
const { t, locale } = useI18n()
</script>

<template>
  <!-- 移动端侧滑导航抽屉（必须不透明底色且包含 a[href='/settings']） -->
  <Teleport to="body">
    <div v-if="isOpen" class="fixed inset-0 z-[110] lg:hidden flex">
      <button type="button" class="fixed inset-0 bg-black/65 backdrop-blur-xs border-0 p-0 cursor-default" :aria-label="t('common.close')" @click="emit('close')"></button>

      <div
        role="dialog"
        aria-modal="true"
        aria-label="Ani-Go Navigation"
        class="relative w-72 max-w-[82vw] h-full pt-[env(safe-area-inset-top,0px)] pb-[env(safe-area-inset-bottom,0px)] pl-[env(safe-area-inset-left,0px)] bg-[var(--v2-surface)] border-r border-[var(--v2-border-strong)] shadow-2xl flex flex-col z-10"
      >
        <div class="h-14 px-4 border-b border-[var(--v2-border)] flex items-center justify-between gap-2 shrink-0">
          <div class="flex items-center gap-2 min-w-0">
            <img src="/logo.png" alt="Ani-Go" class="w-7 h-7 shrink-0 rounded-lg object-cover border border-[var(--v2-border)]" />
            <span class="shrink-0 text-base font-bold tracking-tight text-[var(--v2-ink)]">Ani-Go</span>
            <span v-if="currentVersion" :title="currentVersion" class="v2-pill font-mono text-[10px] min-w-0 max-w-[110px] truncate">{{ currentVersion }}</span>
          </div>
          <button type="button" class="w-8 h-8 shrink-0 rounded-lg flex items-center justify-center hover:bg-[var(--v2-surface-2)]" @click="emit('close')" :aria-label="t('common.close')">
            <X :size="17" />
          </button>
        </div>

        <div class="flex-1 px-2.5 py-3 overflow-y-auto space-y-1">
          <router-link
            v-for="item in nav"
            :key="item.path"
            :to="item.path"
            class="flex items-center gap-3 px-3 py-2.5 rounded-xl transition-colors text-sm relative"
            :class="route.path.startsWith(item.path)
              ? 'bg-[var(--v2-accent)] text-white font-semibold'
              : 'text-[var(--v2-ink-muted)] hover:bg-[var(--v2-surface-2)] hover:text-[var(--v2-ink)] font-medium'"
            @click="emit('close')"
          >
            <component :is="item.icon" :size="18" />
            <span>{{ item.label }}</span>
          </router-link>
          <button
            type="button"
            class="w-full flex items-center justify-between gap-3 px-3 py-2.5 rounded-xl transition-colors text-sm text-[var(--v2-ink-muted)] hover:bg-[var(--v2-surface-2)] hover:text-[var(--v2-ink)] font-medium cursor-pointer"
            @click="emit('open-alert-center')"
          >
            <span class="flex items-center gap-3">
              <Bell :size="18" />
              <span>{{ t('nav.alerts') }}</span>
            </span>
            <span
              v-if="unreadAlertCount > 0"
              class="px-1.5 py-0.5 rounded-full bg-red-500 text-white text-[10px] font-bold leading-none"
            >
              {{ unreadAlertCount > 99 ? '99+' : unreadAlertCount }}
            </span>
          </button>
        </div>

        <div class="p-3 m-2.5 rounded-xl bg-[var(--v2-surface-2)] border border-[var(--v2-border)] space-y-2.5">
          <div class="flex items-center gap-2.5 min-w-0">
            <div
              class="w-8 h-8 rounded-lg overflow-hidden flex items-center justify-center font-bold text-xs shrink-0"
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
            <div class="min-w-0 flex-1">
              <div class="text-xs font-semibold truncate text-[var(--v2-ink)]">{{ username || 'admin' }}</div>
              <div class="text-[11px] text-emerald-500">{{ t('nav.activeNow') }}</div>
            </div>
          </div>
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-1 pt-2 border-t border-[var(--v2-border)]">
            <button type="button" @click="emit('open-theme-studio')" class="v2-btn v2-btn-ghost v2-btn-sm justify-center" :aria-label="t('nav.themes')">
              <Palette :size="14" class="text-[var(--v2-accent)]" />
            </button>
            <button type="button" @click="emit('toggle-theme')" class="v2-btn v2-btn-ghost v2-btn-sm justify-center" :aria-label="themeLabel">
              <Sun v-if="currentTheme === 'anigo-dark'" :size="14" />
              <Moon v-else :size="14" />
            </button>
            <button type="button" @click="emit('toggle-language')" class="v2-btn v2-btn-ghost v2-btn-sm justify-center gap-1">
              <Languages :size="13" class="text-[var(--v2-accent)]" />
              <span class="text-[11px]">{{ locale === 'zh' ? 'EN' : '中' }}</span>
            </button>
            <button type="button" @click="emit('logout')" class="v2-btn v2-btn-ghost v2-btn-sm justify-center text-red-400 hover:bg-red-500/10" :aria-label="t('nav.logout')">
              <LogOut :size="14" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>
