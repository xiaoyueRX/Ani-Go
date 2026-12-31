<script setup lang="ts">
import { useTheme } from '../composables/useTheme'
import { useLoginForm } from '../composables/useLoginForm'
import LoginBrandPanel from '../components/LoginBrandPanel.vue'
import LoginFormCard from '../components/LoginFormCard.vue'
import { Languages, Sun, Moon } from 'lucide-vue-next'

const { isDark, toggleTheme } = useTheme()
const {
  locale,
  username,
  password,
  remember,
  error,
  loading,
  highlights,
  toggleLanguage,
  handleLogin,
} = useLoginForm()
</script>

<template>
  <div class="min-h-dvh grid lg:grid-cols-12 bg-[var(--v2-bg)] text-[var(--v2-ink)] relative overflow-hidden">
    <!-- 右上角主题与语言开关 -->
    <div class="fixed top-[calc(1rem+env(safe-area-inset-top,0px))] right-[calc(1rem+env(safe-area-inset-right,0px))] sm:top-[calc(1.25rem+env(safe-area-inset-top,0px))] sm:right-[calc(1.25rem+env(safe-area-inset-right,0px))] z-30 flex items-center gap-2">
      <button
        type="button"
        class="w-9 h-9 rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface)]/85 backdrop-blur-md flex items-center justify-center text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:border-[var(--v2-border-strong)] transition-colors cursor-pointer"
        :title="isDark ? $t('nav.themeLight') : $t('nav.themeDark')"
        :aria-label="isDark ? $t('nav.themeLight') : $t('nav.themeDark')"
        @click="toggleTheme"
      >
        <Sun v-if="isDark" :size="16" />
        <Moon v-else :size="16" />
      </button>
      <button
        type="button"
        class="h-9 px-3 rounded-xl border border-[var(--v2-border)] bg-[var(--v2-surface)]/85 backdrop-blur-md flex items-center gap-1.5 text-xs font-semibold text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:border-[var(--v2-border-strong)] transition-colors cursor-pointer"
        @click="toggleLanguage"
      >
        <Languages :size="14" class="text-[var(--v2-accent)]" />
        <span>{{ $t('loginP6.langSwitch') }}</span>
      </button>
    </div>

    <LoginBrandPanel :highlights="highlights" :locale="locale" />

    <!-- 右侧登录表单面板 -->
    <section class="lg:col-span-5 flex flex-col items-center justify-center pl-[calc(1.25rem+env(safe-area-inset-left,0px))] pr-[calc(1.25rem+env(safe-area-inset-right,0px))] pt-[calc(5rem+env(safe-area-inset-top,0px))] pb-[calc(2.5rem+env(safe-area-inset-bottom,0px))] sm:pt-[calc(4rem+env(safe-area-inset-top,0px))] sm:pb-[calc(4rem+env(safe-area-inset-bottom,0px))] relative">
      <div class="w-full max-w-[390px] space-y-6">
        <LoginFormCard
          v-model:username="username"
          v-model:password="password"
          v-model:remember="remember"
          :error="error"
          :loading="loading"
          @submit="handleLogin"
        />

        <!-- 移动端底部链接 -->
        <div class="flex lg:hidden justify-center gap-5 text-xs text-[var(--v2-ink-subtle)]">
          <a href="https://github.com/xiaoyueRX/Ani-Go" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-ink)]">GitHub</a>
          <a :href="locale === 'zh' ? 'https://github.com/xiaoyueRX/Ani-Go/blob/HEAD/docs/05_DEPLOYMENT.md' : 'https://github.com/xiaoyueRX/Ani-Go/blob/HEAD/docs/05_DEPLOYMENT_EN.md'" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-ink)]">Documentation</a>
        </div>
      </div>
    </section>
  </div>
</template>
