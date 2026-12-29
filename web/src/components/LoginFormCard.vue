<script setup lang="ts">
import { AlertTriangle, User, Lock, LogIn } from 'lucide-vue-next'

defineProps<{
  username: string
  password: string
  remember: boolean
  error: string
  loading: boolean
}>()

const emit = defineEmits<{
  (e: 'update:username', value: string): void
  (e: 'update:password', value: string): void
  (e: 'update:remember', value: boolean): void
  (e: 'submit'): void
}>()
</script>

<template>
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
    <form @submit.prevent="emit('submit')" class="space-y-4">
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
            :value="username"
            type="text"
            :placeholder="$t('login.usernamePlaceholder')"
            class="v2-input pl-10"
            autocomplete="username"
            @input="emit('update:username', ($event.target as HTMLInputElement).value)"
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
            :value="password"
            type="password"
            :placeholder="$t('login.passwordPlaceholder')"
            class="v2-input pl-10"
            autocomplete="current-password"
            @input="emit('update:password', ($event.target as HTMLInputElement).value)"
          />
        </div>
      </div>

      <div class="flex items-center justify-between pt-0.5">
        <label for="login-remember" class="flex items-center gap-2 cursor-pointer select-none">
          <input
            id="login-remember"
            :checked="remember"
            type="checkbox"
            class="h-4 w-4 rounded border border-[var(--v2-border-strong)] accent-[var(--v2-accent)] cursor-pointer"
            @change="emit('update:remember', ($event.target as HTMLInputElement).checked)"
          />
          <span class="text-xs text-[var(--v2-ink-muted)]">{{ $t('login.remember') }}</span>
        </label>
      </div>

      <button
        type="submit"
        class="v2-btn v2-btn-primary w-full h-10 text-sm font-semibold mt-2 shadow-lg shadow-[var(--v2-accent)]/20"
        :disabled="loading"
      >
        <span v-if="loading" class="inline-block h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"></span>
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
