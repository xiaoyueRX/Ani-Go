<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import { Calendar, LayoutGrid, Search, Download, Settings } from 'lucide-vue-next'
import { loadCurrentVersion, useVersion } from '../composables/useVersion'
import { useAuth } from '../composables/useAuth'
import { useLayoutShell } from '../composables/useLayoutShell'
import { setAppLocale } from '../i18n'
import LayoutDesktopNav from '../components/v2/LayoutDesktopNav.vue'
import LayoutMobileHeader from '../components/v2/LayoutMobileHeader.vue'
import LayoutMobileDrawer from '../components/v2/LayoutMobileDrawer.vue'
import LayoutMobileBottomNav from '../components/v2/LayoutMobileBottomNav.vue'
import LayoutAlertBanners from '../components/v2/LayoutAlertBanners.vue'
import LayoutFloatingOverlays from '../components/v2/LayoutFloatingOverlays.vue'

const route = useRoute(), { t, locale } = useI18n(), { logout: authLogout } = useAuth()
const username = ref(''), userAvatar = ref(''), avatarBroken = ref(false)
const isDrawerOpen = ref(false), isUserMenuOpen = ref(false)
const isDefaultPassword = ref(false), dismissDefaultPasswordAlert = ref(false)
const bgmTokenExpired = ref(false), dismissBgmTokenAlert = ref(false)
const bgmCooldownRemainingSec = ref(0), bgmAuthCooldownStep = ref(0), unreadAlertCount = ref(0)

const {
  currentTheme, emitWindowEvent, toggleTheme, toasts,
  resolvedAvatarSrc, userInitial, bindShellListeners, unbindShellListeners,
} = useLayoutShell({ username, userAvatar, avatarBroken, bgmTokenExpired, dismissBgmTokenAlert, bgmCooldownRemainingSec, bgmAuthCooldownStep, unreadAlertCount })
const { currentVersion, latestVersion, hasNewVersion, checkGitHubUpdate, updating, updateProgress, triggerUpdate, canSelfUpdate } = useVersion()

const toggleLanguage = () => { void setAppLocale(locale.value === 'zh' ? 'en' : 'zh') }
const closeDrawer = () => { isDrawerOpen.value = false }
const openDrawer = () => { isUserMenuOpen.value = false; isDrawerOpen.value = true }
const openCommandPalette = () => emitWindowEvent('anigo-open-command-palette')
const openThemeStudio = () => { isUserMenuOpen.value = false; isDrawerOpen.value = false; emitWindowEvent('anigo-open-theme-studio') }
const openAlertCenter = () => { isDrawerOpen.value = false; isUserMenuOpen.value = false; emitWindowEvent('anigo-open-alert-center') }

function handleDocClick(event: MouseEvent) {
  const target = event.target as HTMLElement | null
  if (target && !target.closest('[data-user-menu]')) isUserMenuOpen.value = false
}

function handleLayoutKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') isDrawerOpen.value ? closeDrawer() : (isUserMenuOpen.value = false)
}

onUnmounted(() => {
  unbindShellListeners()
  window.removeEventListener?.('keydown', handleLayoutKeydown)
  if (typeof document !== 'undefined') document.removeEventListener?.('click', handleDocClick)
})

onMounted(async () => {
  bindShellListeners()
  window.addEventListener?.('keydown', handleLayoutKeydown)
  if (typeof document !== 'undefined') {
    document.addEventListener?.('click', handleDocClick)
    const domTheme = document.documentElement?.getAttribute('data-theme')
    if (domTheme === 'anigo-light' || domTheme === 'anigo-dark') currentTheme.value = domTheme
    else document.documentElement?.setAttribute('data-theme', currentTheme.value)
  }
  void loadCurrentVersion()
  try {
    const { data } = await request.get('/me')
    username.value = data.username; userAvatar.value = data.avatar_url || ''
    avatarBroken.value = false; isDefaultPassword.value = !!data.is_default_password
  } catch { /* 401 handled by interceptor */ }
  try {
    const { data: settings } = await request.get('/settings')
    if (settings.AUTO_CHECK_UPDATE === 'true') checkGitHubUpdate()
    if (settings.UI_THEME_PACK || settings.UI_THEME_STYLE || settings.UI_CUSTOM_THEMES) emitWindowEvent('anigo-hydrate-theme-settings', settings)
  } catch (e) { console.error('Failed to fetch settings for update check:', e) }
  try {
    const { data: bgm } = await request.get('/bgm/token/status')
    bgmTokenExpired.value = bgm?.status === 'expired'
  } catch { /* ignore when endpoint unavailable */ }
})

function logout() { isUserMenuOpen.value = false; isDrawerOpen.value = false; authLogout() }

const nav = computed(() => [
  { path: '/schedule', label: t('nav.schedule'), icon: Calendar },
  { path: '/subscriptions', label: t('nav.subscriptions'), icon: LayoutGrid },
  { path: '/search', label: t('nav.search'), icon: Search },
  { path: '/downloads', label: t('nav.downloads'), icon: Download },
  { path: '/settings', label: t('nav.settings'), icon: Settings },
])
const themeLabel = computed(() => (currentTheme.value === 'anigo-dark' ? t('nav.themeLight') : t('nav.themeDark'))), showBottomNav = computed(() => !route.meta?.hideBottomNav)
</script>

<template>
  <div class="min-h-dvh flex flex-col bg-[var(--v2-bg)] text-[var(--v2-ink)] antialiased">
    <LayoutDesktopNav
      :nav="nav" :current-version="currentVersion" :unread-alert-count="unreadAlertCount"
      :current-theme="currentTheme" :theme-label="themeLabel" :username="username"
      :resolved-avatar-src="resolvedAvatarSrc" :user-initial="userInitial" :is-user-menu-open="isUserMenuOpen"
      @open-command-palette="openCommandPalette" @open-alert-center="openAlertCenter" @open-theme-studio="openThemeStudio"
      @toggle-theme="toggleTheme" @toggle-language="toggleLanguage" @toggle-user-menu="isUserMenuOpen = !isUserMenuOpen"
      @close-user-menu="isUserMenuOpen = false" @avatar-error="avatarBroken = true" @logout="logout"
    />
    <LayoutMobileHeader
      :current-version="currentVersion" :unread-alert-count="unreadAlertCount" :current-theme="currentTheme"
      :theme-label="themeLabel" :username="username" :resolved-avatar-src="resolvedAvatarSrc" :user-initial="userInitial"
      :is-drawer-open="isDrawerOpen" :is-user-menu-open="isUserMenuOpen"
      @open-drawer="openDrawer" @open-alert-center="openAlertCenter" @toggle-user-menu="isUserMenuOpen = !isUserMenuOpen"
      @open-theme-studio="openThemeStudio" @toggle-theme="toggleTheme" @toggle-language="toggleLanguage"
      @avatar-error="avatarBroken = true" @logout="logout"
    />
    <LayoutAlertBanners :show-default-password-alert="isDefaultPassword && !dismissDefaultPasswordAlert" :show-bgm-token-expired-alert="bgmTokenExpired && !dismissBgmTokenAlert" :cooldown-remaining-sec="bgmCooldownRemainingSec" :auth-cooldown-step="bgmAuthCooldownStep" @dismiss-default-password="dismissDefaultPasswordAlert = true" @dismiss-bgm-token="dismissBgmTokenAlert = true" />
    <main class="flex-1 pt-6 pb-6 lg:pb-10 pl-[calc(1rem+env(safe-area-inset-left,0px))] pr-[calc(1rem+env(safe-area-inset-right,0px))] sm:pl-[calc(1.5rem+env(safe-area-inset-left,0px))] sm:pr-[calc(1.5rem+env(safe-area-inset-right,0px))] lg:pl-[calc(2rem+env(safe-area-inset-left,0px))] lg:pr-[calc(2rem+env(safe-area-inset-right,0px))] max-w-[1440px] mx-auto w-full min-w-0 overflow-x-clip">
      <router-view v-slot="{ Component }">
        <transition name="page" mode="out-in">
          <component :is="Component" :key="route.name === 'subscription-detail' ? route.params.id as string : undefined" />
        </transition>
      </router-view>
    </main>
    <footer class="pt-5 pl-[calc(1rem+env(safe-area-inset-left,0px))] pr-[calc(1rem+env(safe-area-inset-right,0px))] text-center text-xs text-[var(--v2-ink-subtle)] mt-auto border-t border-[var(--v2-border)] lg:pb-6" :class="showBottomNav ? 'pb-[calc(4.5rem+env(safe-area-inset-bottom,0px))]' : 'pb-[calc(1.25rem+env(safe-area-inset-bottom,0px))]'">
      <div class="flex items-center justify-center gap-2 flex-wrap">
        <span>Ani-Go &copy; 2026</span><span class="opacity-40">•</span>
        <a href="https://github.com/xiaoyueRX/Ani-Go" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-accent)] transition-colors">GitHub</a>
        <template v-if="currentVersion"><span class="opacity-40">•</span><span class="max-w-full break-all font-mono text-[var(--v2-ink-muted)]">{{ currentVersion }}</span></template>
      </div>
    </footer>
    <LayoutMobileBottomNav :nav="nav" :current-path="route.path || ''" :hidden="!showBottomNav" />
    <div data-testid="layout-floating-stack" class="fixed right-[calc(1rem+env(safe-area-inset-right,0px))] sm:right-[calc(1.25rem+env(safe-area-inset-right,0px))] lg:bottom-5 z-[100] flex flex-col items-end gap-2.5 pointer-events-none" :class="showBottomNav ? 'bottom-[calc(4.75rem+env(safe-area-inset-bottom,0px))]' : 'bottom-[calc(1rem+env(safe-area-inset-bottom,0px))]'">
      <LayoutFloatingOverlays :toasts="toasts" :has-new-version="hasNewVersion" :latest-version="latestVersion" :updating="updating" :update-progress="updateProgress" :can-self-update="canSelfUpdate" @dismiss-update="hasNewVersion = false" @trigger-update="triggerUpdate" />
    </div>
    <LayoutMobileDrawer :is-open="isDrawerOpen" :nav="nav" :current-version="currentVersion" :unread-alert-count="unreadAlertCount" :current-theme="currentTheme" :theme-label="themeLabel" :username="username" :resolved-avatar-src="resolvedAvatarSrc" :user-initial="userInitial" @close="closeDrawer" @open-alert-center="openAlertCenter" @open-theme-studio="openThemeStudio" @toggle-theme="toggleTheme" @toggle-language="toggleLanguage" @avatar-error="avatarBroken = true" @logout="logout" />
  </div>
</template>

<style scoped>
.page-enter-active, .page-leave-active { transition: opacity 0.16s ease, transform 0.16s ease; }
.page-enter-from { opacity: 0; transform: translateY(4px); }
.page-leave-to { opacity: 0; transform: translateY(-4px); }
</style>
