<script setup lang="ts">
import { useTheme } from '../composables/useTheme'
import { useLoginForm } from '../composables/useLoginForm'
import LoginBrandPanel from '../components/LoginBrandPanel.vue'
import {
  AlertTriangle, User, Lock, LogIn, Languages, Sun, Moon,
} from 'lucide-vue-next'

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
  <div class="min-h-screen grid lg:grid-cols-12 bg-[var(--v2-bg)] text-[var(--v2-ink)] relative overflow-hidden">
    <!-- 右上角主题与语言开关 -->
    <div class="fixed top-4 right-4 sm:top-5 sm:right-5 z-30 flex items-center gap-2">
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
    <section class="lg:col-span-5 flex flex-col items-center justify-center px-5 pt-20 pb-10 sm:py-16 relative">
      <div class="w-full max-w-[390px] space-y-6">
        <div class="v2-panel p-6 sm:p-8 shadow-2xl border border-[var(--v2-border-strong)]">
          <!-- 头部 -->
          <div class="flex items-center gap-3 mb-7">
            <img
              src="/logo.png"
              alt="Ani-Go Logo"
              class="w-11 h-11 rounded-xl object-cover border border-[var(--v2-border-strong)] shadow-xs lg:hidden"
            />
            <div class="min-w-0">
              <h2 class="text-xl font-bold tracking-tight text-[var(--v2-ink)] truncate">
                {{ $t('loginP6.formTitle') }}
              </h2>
              <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('login.subtitle') }}</p>
            </div>
          </div>

          <!-- 错误提示 -->
          <Transition name="fade">
            <div
              v-if="error"
              role="alert"
              class="bg-red-500/10 border border-red-500/25 text-red-400 rounded-xl px-3.5 py-2.5 mb-5 flex items-center gap-2.5 text-xs font-medium"
            >
              <AlertTriangle :size="16" class="shrink-0" />
              <span>{{ error }}</span>
            </div>
          </Transition>

          <!-- 登录表单 -->
          <form @submit.prevent="handleLogin" class="space-y-4">
            <div>
              <label for="login-username" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1.5">
                {{ $t('login.username') }}
              </label>
              <div class="relative group">
                <div class="pointer-events-none absolute inset-y-0 left-3.5 flex items-center text-[var(--v2-ink-subtle)] group-focus-within:text-[var(--v2-accent)] transition-colors">
                  <User :size="15" />
                </div>
                <input
                  id="login-username"
                  v-model="username"
                  type="text"
                  :placeholder="$t('login.usernamePlaceholder')"
                  class="v2-input pl-10"
                  autocomplete="username"
                />
              </div>
            </div>

            <div>
              <label for="login-password" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1.5">
                {{ $t('login.password') }}
              </label>
              <div class="relative group">
                <div class="pointer-events-none absolute inset-y-0 left-3.5 flex items-center text-[var(--v2-ink-subtle)] group-focus-within:text-[var(--v2-accent)] transition-colors">
                  <Lock :size="15" />
                </div>
                <input
                  id="login-password"
                  v-model="password"
                  type="password"
                  :placeholder="$t('login.passwordPlaceholder')"
                  class="v2-input pl-10"
                  autocomplete="current-password"
                />
              </div>
            </div>

            <div class="flex items-center justify-between pt-0.5">
              <label class="flex items-center gap-2 cursor-pointer select-none">
                <input v-model="remember" type="checkbox" class="checkbox checkbox-primary checkbox-sm" />
                <span class="text-xs text-[var(--v2-ink-muted)]">{{ $t('login.remember') }}</span>
              </label>
            </div>

            <button
              type="submit"
              class="v2-btn v2-btn-primary w-full h-10 text-sm font-semibold mt-2 shadow-lg shadow-[var(--v2-accent)]/20"
              :disabled="loading"
            >
              <span v-if="loading" class="loading loading-spinner loading-sm"></span>
              <template v-else>
                <span>{{ $t('login.submit') }}</span>
                <LogIn :size="16" />
              </template>
            </button>
          </form>

          <div class="mt-6 pt-4 border-t border-[var(--v2-border)] text-center">
            <p class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('login.securing') }}</p>
          </div>
        </div>

        <!-- 移动端底部链接 -->
        <div class="flex lg:hidden justify-center gap-5 text-xs text-[var(--v2-ink-subtle)]">
          <a href="https://github.com/xiaoyueRX/Ani-Go" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-ink)]">GitHub</a>
          <a :href="locale === 'zh' ? 'https://github.com/xiaoyueRX/Ani-Go/blob/HEAD/docs/05_DEPLOYMENT.md' : 'https://github.com/xiaoyueRX/Ani-Go/blob/HEAD/docs/05_DEPLOYMENT_EN.md'" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-ink)]">Documentation</a>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
input:-webkit-autofill,
input:-webkit-autofill:hover,
input:-webkit-autofill:focus {
  -webkit-text-fill-color: var(--v2-ink);
  -webkit-box-shadow: 0 0 0 1000px var(--v2-surface-2) inset;
  transition: background-color 5000s ease-in-out 0s;
}
</style>
