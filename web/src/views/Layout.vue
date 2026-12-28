<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import {
  Menu, LogOut, Antenna, Languages,
  Calendar, LayoutGrid, Search, Download, Settings,
  Sparkles, TriangleAlert, Sun, Moon, Palette, Bell
} from 'lucide-vue-next'
import { loadCurrentVersion, useVersion } from '../composables/useVersion'
import { setAppLocale } from '../i18n'
import LayoutDesktopNav from '../components/v2/LayoutDesktopNav.vue'
import LayoutMobileDrawer from '../components/v2/LayoutMobileDrawer.vue'
import LayoutAlertBanners from '../components/v2/LayoutAlertBanners.vue'
import LayoutUpdateCard from '../components/v2/LayoutUpdateCard.vue'

const router = useRouter()
const route = useRoute()
const { t, locale } = useI18n()
const username = ref('')
const userAvatar = ref('')
const avatarBroken = ref(false)
const isDrawerOpen = ref(false)
const isUserMenuOpen = ref(false)
const isDefaultPassword = ref(false)
const dismissDefaultPasswordAlert = ref(false)
const bgmTokenExpired = ref(false)
const dismissBgmTokenAlert = ref(false)
const unreadAlertCount = ref(0)

// version.test.mjs 在仅注入有限模块的 VM 中运行 Layout，主题与头像校验在此内联
type ThemeName = 'anigo-dark' | 'anigo-light'
const currentTheme = ref<ThemeName>(
  typeof localStorage !== 'undefined' && localStorage.getItem('ani-go-theme') === 'anigo-light'
    ? 'anigo-light'
    : 'anigo-dark'
)

function applyTheme(next: ThemeName) {
  currentTheme.value = next
  if (typeof document !== 'undefined') {
    document.documentElement?.setAttribute('data-theme', next)
    const meta = document.querySelector?.('meta[name="theme-color"]')
    if (meta) {
      meta.setAttribute('content', next === 'anigo-light' ? '#f5f3ee' : '#09090b')
    }
  }
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('ani-go-theme', next)
  }
}

function toggleTheme() {
  const before = typeof document !== 'undefined' ? document.documentElement?.getAttribute('data-theme') : null
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent('anigo-toggle-theme-mode'))
  }
  const after = typeof document !== 'undefined' ? document.documentElement?.getAttribute('data-theme') : null
  if (!after || after === before) {
    applyTheme(currentTheme.value === 'anigo-dark' ? 'anigo-light' : 'anigo-dark')
  }
}

function openThemeStudio() {
  isUserMenuOpen.value = false
  isDrawerOpen.value = false
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent('anigo-open-theme-studio'))
  }
}

function onThemeChanged(event: Event) {
  const mode = (event as CustomEvent).detail?.mode
  if (mode === 'anigo-light' || mode === 'anigo-dark') {
    currentTheme.value = mode
  }
}

const { currentVersion, latestVersion, hasNewVersion, checkGitHubUpdate, updating, updateProgress, triggerUpdate, canSelfUpdate } = useVersion()

interface Toast {
  id: number
  message: string
  type: 'success' | 'error' | 'info'
}

const toasts = ref<Toast[]>([])
let toastId = 0
const toastTimers = new Set<number>()

function showToast(message: string, type: 'success' | 'error' | 'info' = 'success') {
  const id = ++toastId
  toasts.value.push({ id, message, type })
  const timerId = window.setTimeout(() => {
    toastTimers.delete(timerId)
    toasts.value = toasts.value.filter(item => item.id !== id)
  }, 3000)
  toastTimers.add(timerId)
}

window.showToast = showToast

function isValidAvatarUrl(raw?: string): boolean {
  const v = (raw || '').trim()
  if (!v) return false
  return /^(?:\/|https?:\/\/|data:image\/)/i.test(v)
}

function proxyImage(url: string | undefined): string {
  if (!url) return ''
  const trimmed = url.trim()
  if (!trimmed) return ''
  if (trimmed.startsWith('/api/') || trimmed.startsWith('data:image/') || trimmed.includes('api/proxy/image')) {
    return trimmed
  }
  const target = trimmed.startsWith('//') ? 'https:' + trimmed : trimmed
  return `/api/proxy/image?url=${encodeURIComponent(target)}`
}

const resolvedAvatarSrc = computed(() => {
  if (avatarBroken.value || !isValidAvatarUrl(userAvatar.value)) return ''
  return proxyImage(userAvatar.value)
})

const userInitial = computed(() => (username.value?.trim().slice(0, 1).toUpperCase() || 'A'))

function toggleLanguage() {
  void setAppLocale(locale.value === 'zh' ? 'en' : 'zh')
}

function openAlertCenter() {
  isDrawerOpen.value = false
  isUserMenuOpen.value = false
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent('anigo-open-alert-center'))
  }
}

function onBgmTokenStatusUpdated(event: Event) {
  const st = (event as CustomEvent).detail?.status
  bgmTokenExpired.value = st === 'expired'
  if (st === 'expired') dismissBgmTokenAlert.value = false
}

function onAlertsUnreadUpdated(event: Event) {
  const count = Number((event as CustomEvent).detail)
  if (!Number.isNaN(count) && count >= 0) {
    unreadAlertCount.value = count
  }
}

function openCommandPalette() {
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent('anigo-open-command-palette'))
  }
}

function updateAvatar(event: Event) {
  const url = (event as CustomEvent).detail
  if (typeof url === 'string') {
    userAvatar.value = url
    avatarBroken.value = false
  }
}

function handleDocClick(event: MouseEvent) {
  const target = event.target as HTMLElement | null
  if (target && !target.closest('[data-user-menu]')) {
    isUserMenuOpen.value = false
  }
}

function handleLayoutKeydown(event: KeyboardEvent) {
  if (event.key !== 'Escape') return
  if (isDrawerOpen.value) {
    closeDrawer()
    return
  }
  if (isUserMenuOpen.value) {
    isUserMenuOpen.value = false
  }
}

onUnmounted(() => {
  for (const timerId of toastTimers) {
    window.clearTimeout(timerId)
  }
  toastTimers.clear()
  window.removeEventListener?.('avatar-updated', updateAvatar)
  window.removeEventListener?.('anigo-theme-changed', onThemeChanged)
  window.removeEventListener?.('anigo-alerts-unread-updated', onAlertsUnreadUpdated)
  window.removeEventListener?.('anigo-bgm-token-status-updated', onBgmTokenStatusUpdated)
  window.removeEventListener?.('keydown', handleLayoutKeydown)
  if (typeof document !== 'undefined') {
    document.removeEventListener?.('click', handleDocClick)
  }
})

onMounted(async () => {
  window.addEventListener('avatar-updated', updateAvatar)
  window.addEventListener('anigo-theme-changed', onThemeChanged)
  window.addEventListener('anigo-alerts-unread-updated', onAlertsUnreadUpdated)
  window.addEventListener('anigo-bgm-token-status-updated', onBgmTokenStatusUpdated)
  window.addEventListener?.('keydown', handleLayoutKeydown)
  if (typeof document !== 'undefined') {
    document.addEventListener?.('click', handleDocClick)
    const domTheme = document.documentElement?.getAttribute('data-theme')
    if (domTheme === 'anigo-light' || domTheme === 'anigo-dark') {
      currentTheme.value = domTheme
    } else {
      document.documentElement?.setAttribute('data-theme', currentTheme.value)
    }
  }
  void loadCurrentVersion()
  try {
    const { data } = await request.get('/me')
    username.value = data.username
    userAvatar.value = data.avatar_url || ''
    avatarBroken.value = false
    isDefaultPassword.value = !!data.is_default_password
  } catch { /* 401 handled by interceptor */ }

  // 若后台配置开启了自动检查更新，则在启动后静默探测，并水合主题配置
  try {
    const { data: settings } = await request.get('/settings')
    if (settings.AUTO_CHECK_UPDATE === 'true') {
      checkGitHubUpdate()
    }
    if ((settings.UI_THEME_PACK || settings.UI_THEME_STYLE || settings.UI_CUSTOM_THEMES) &&
        typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
      window.dispatchEvent?.(new CustomEvent('anigo-hydrate-theme-settings', { detail: settings }))
    }
  } catch (e) {
    console.error('Failed to fetch settings for update check:', e)
  }

  try {
    const { data: bgm } = await request.get('/bgm/token/status')
    bgmTokenExpired.value = bgm?.status === 'expired'
  } catch { /* ignore when endpoint unavailable */ }
})

function logout() {
  isUserMenuOpen.value = false
  isDrawerOpen.value = false
  localStorage.removeItem('token')
  router.push('/login')
}

const nav = computed(() => [
  { path: '/schedule', label: t('nav.schedule'), icon: Calendar },
  { path: '/subscriptions', label: t('nav.subscriptions'), icon: LayoutGrid },
  { path: '/search', label: t('nav.search'), icon: Search },
  { path: '/downloads', label: t('nav.downloads'), icon: Download },
  { path: '/settings', label: t('nav.settings'), icon: Settings },
])

const themeLabel = computed(() => (
  currentTheme.value === 'anigo-dark' ? t('nav.themeLight') : t('nav.themeDark')
))

function closeDrawer() {
  isDrawerOpen.value = false
}
</script>

<template>
  <div class="min-h-screen flex flex-col bg-[var(--v2-bg)] text-[var(--v2-ink)] antialiased">
    <!-- 桌面端悬浮玻璃顶栏（nav） -->
    <LayoutDesktopNav
      :nav="nav"
      :current-version="currentVersion"
      :unread-alert-count="unreadAlertCount"
      :current-theme="currentTheme"
      :theme-label="themeLabel"
      :username="username"
      :resolved-avatar-src="resolvedAvatarSrc"
      :user-initial="userInitial"
      :is-user-menu-open="isUserMenuOpen"
      @open-command-palette="openCommandPalette"
      @open-alert-center="openAlertCenter"
      @open-theme-studio="openThemeStudio"
      @toggle-theme="toggleTheme"
      @toggle-language="toggleLanguage"
      @toggle-user-menu="isUserMenuOpen = !isUserMenuOpen"
      @close-user-menu="isUserMenuOpen = false"
      @avatar-error="avatarBroken = true"
      @logout="logout"
    />

    <!-- 移动端顶栏：唯一 header，长版本字符串 min-w-0 truncate 防挤出 -->
    <header class="sticky top-0 z-30 flex h-14 w-full items-center justify-between px-3 bg-[var(--v2-dock-bg)] backdrop-blur-xl border-b border-[var(--v2-border)] lg:hidden">
      <button type="button" class="w-9 h-9 shrink-0 rounded-lg flex items-center justify-center text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)]" @click="isUserMenuOpen = false; isDrawerOpen = true" :aria-label="t('nav.menu')">
        <Menu :size="19" />
      </button>

      <div class="flex min-w-0 items-center gap-2 cursor-pointer px-2" @click="router.push('/subscriptions')">
        <img src="/logo.png" alt="Ani-Go" class="w-6 h-6 shrink-0 rounded-md object-cover border border-[var(--v2-border)]" />
        <span class="shrink-0 text-sm font-bold tracking-tight text-[var(--v2-ink)]">Ani-Go</span>
        <span v-if="currentVersion" :title="currentVersion" class="v2-pill font-mono text-[10px] min-w-0 max-w-[110px] truncate">
          {{ currentVersion }}
        </span>
      </div>

      <div class="flex items-center gap-1.5 shrink-0">
        <button
          type="button"
          class="relative w-8 h-8 rounded-lg flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-accent)] hover:bg-[var(--v2-surface-2)]"
          :aria-label="t('notifyCenter.drawer.title')"
          @click="openAlertCenter"
        >
          <Bell :size="17" />
          <span
            v-if="unreadAlertCount > 0"
            class="absolute top-0.5 right-0.5 w-2 h-2 rounded-full bg-red-500 ring-2 ring-[var(--v2-dock-bg)]"
          ></span>
        </button>
        <div class="relative shrink-0" data-user-menu>
          <button
            type="button"
            class="avatar w-8 h-8 rounded-full overflow-hidden flex items-center justify-center text-xs font-bold border border-[var(--v2-border-strong)]"
            :style="!resolvedAvatarSrc ? { background: 'linear-gradient(135deg, var(--v2-accent) 0%, #fb923c 100%)', color: '#fff' } : undefined"
            @click.stop="isUserMenuOpen = !isUserMenuOpen"
          >
            <img
              v-if="resolvedAvatarSrc"
              :src="resolvedAvatarSrc"
              :alt="username || 'admin'"
              class="w-full h-full object-cover"
              @error="avatarBroken = true"
            />
            <span v-else>{{ userInitial }}</span>
          </button>

          <div
            v-if="isUserMenuOpen"
            class="absolute right-0 mt-2 w-48 v2-panel p-1.5 shadow-xl z-50 border border-[var(--v2-border-strong)]"
          >
            <ul class="m-0 p-0 list-none">
              <li class="px-3 py-1.5 text-xs font-semibold text-[var(--v2-ink-muted)] truncate">{{ username || 'admin' }}</li>
            </ul>
            <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium hover:bg-[var(--v2-surface-2)]" @click="openThemeStudio">
              <Palette :size="14" class="text-[var(--v2-accent)]" />
              <span>{{ t('nav.themes') }}</span>
            </button>
            <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium hover:bg-[var(--v2-surface-2)]" @click="toggleTheme">
              <Sun v-if="currentTheme === 'anigo-dark'" :size="14" class="text-[var(--v2-accent)]" />
              <Moon v-else :size="14" class="text-[var(--v2-accent)]" />
              <span>{{ themeLabel }}</span>
            </button>
            <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium hover:bg-[var(--v2-surface-2)]" @click="toggleLanguage">
              <Languages :size="14" class="text-[var(--v2-accent)]" />
              <span>{{ locale === 'zh' ? 'English' : '中文' }}</span>
            </button>
            <div class="my-1 border-t border-[var(--v2-border)]"></div>
            <button type="button" class="w-full flex items-center gap-2 px-3 py-2 rounded-lg text-xs font-medium text-red-400 hover:bg-red-500/10" @click="logout">
              <LogOut :size="14" />
              <span>{{ t('nav.logout') }}</span>
            </button>
          </div>
        </div>
      </div>
    </header>

    <!-- 顶部告警横幅（默认密码 / Bangumi Token 失效） -->
    <LayoutAlertBanners
      :show-default-password-alert="isDefaultPassword && !dismissDefaultPasswordAlert"
      :show-bgm-token-expired-alert="bgmTokenExpired && !dismissBgmTokenAlert"
      @dismiss-default-password="dismissDefaultPasswordAlert = true"
      @dismiss-bgm-token="dismissBgmTokenAlert = true"
    />

    <!-- 主路由视口 -->
    <main class="flex-1 px-4 sm:px-6 lg:px-8 pt-6 pb-24 lg:pb-10 max-w-[1440px] mx-auto w-full min-w-0 overflow-x-hidden">
      <router-view v-slot="{ Component }">
        <transition name="page" mode="out-in">
          <component :is="Component" :key="route.name === 'subscription-detail' ? route.params.id as string : undefined" />
        </transition>
      </router-view>
    </main>

    <!-- 页脚（保留完整单行版本号 span.font-mono 供移动端校验） -->
    <footer class="py-5 px-4 text-center text-xs text-[var(--v2-ink-subtle)] mt-auto border-t border-[var(--v2-border)] pb-24 lg:pb-6">
      <div class="flex items-center justify-center gap-2 flex-wrap">
        <span>Ani-Go &copy; 2026</span>
        <span class="opacity-40">•</span>
        <a href="https://github.com/xiaoyueRX/Ani-Go" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-accent)] transition-colors">GitHub</a>
        <template v-if="currentVersion">
          <span class="opacity-40">•</span>
          <span class="max-w-full break-all font-mono text-[var(--v2-ink-muted)]">{{ currentVersion }}</span>
        </template>
      </div>
    </footer>

    <!-- 移动端底部固定导航栏 -->
    <nav class="fixed bottom-0 left-0 right-0 z-40 bg-[var(--v2-dock-bg)] backdrop-blur-xl border-t border-[var(--v2-border)] px-1.5 py-1 flex items-center justify-around lg:hidden pb-[env(safe-area-inset-bottom,6px)]">
      <router-link
        v-for="item in nav"
        :key="item.path"
        :to="item.path"
        class="flex flex-col items-center justify-center py-1 px-2 rounded-lg transition-colors min-w-[52px]"
        :class="route.path.startsWith(item.path) ? 'text-[var(--v2-accent)] font-semibold' : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] font-medium'"
      >
        <component :is="item.icon" :size="18" />
        <span class="text-[11px] mt-0.5 whitespace-nowrap">{{ item.label }}</span>
      </router-link>
    </nav>

    <!-- 共享堆叠容器：Toast 与新版本浮窗统一垂直堆叠，防止 375px 下相互重叠 -->
    <div
      data-testid="layout-floating-stack"
      class="fixed bottom-20 lg:bottom-5 right-4 sm:right-5 z-[100] flex flex-col items-end gap-2.5 pointer-events-none"
    >
      <transition-group name="page">
        <div
          v-for="item in toasts"
          :key="item.id"
          class="pointer-events-auto v2-panel shadow-2xl px-4 py-3 w-[calc(100vw-2rem)] sm:w-auto sm:min-w-[260px] max-w-sm flex items-center gap-2.5 border"
          :class="{
            'border-[var(--v2-accent)]/40': item.type === 'success',
            'border-red-500/40 text-red-400': item.type === 'error',
            'border-sky-500/40 text-sky-400': item.type === 'info'
          }"
        >
          <Sparkles v-if="item.type === 'success'" :size="16" class="text-[var(--v2-accent)] shrink-0" />
          <TriangleAlert v-else-if="item.type === 'error'" :size="16" class="text-red-400 shrink-0" />
          <Antenna v-else :size="16" class="text-sky-400 shrink-0" />
          <span class="text-xs font-semibold text-[var(--v2-ink)]">{{ item.message }}</span>
        </div>
      </transition-group>

      <LayoutUpdateCard
        v-if="hasNewVersion"
        :latest-version="latestVersion"
        :updating="updating"
        :update-progress="updateProgress"
        :can-self-update="canSelfUpdate"
        @dismiss="hasNewVersion = false"
        @trigger-update="triggerUpdate"
      />
    </div>

    <!-- 移动端侧滑导航抽屉 -->
    <LayoutMobileDrawer
      :is-open="isDrawerOpen"
      :nav="nav"
      :unread-alert-count="unreadAlertCount"
      :current-theme="currentTheme"
      :theme-label="themeLabel"
      :username="username"
      :resolved-avatar-src="resolvedAvatarSrc"
      :user-initial="userInitial"
      @close="closeDrawer"
      @open-alert-center="openAlertCenter"
      @open-theme-studio="openThemeStudio"
      @toggle-theme="toggleTheme"
      @toggle-language="toggleLanguage"
      @avatar-error="avatarBroken = true"
      @logout="logout"
    />
  </div>
</template>

<style scoped>
.page-enter-active,
.page-leave-active {
  transition: opacity 0.16s ease, transform 0.16s ease;
}

.page-enter-from {
  opacity: 0;
  transform: translateY(4px);
}

.page-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.16s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
