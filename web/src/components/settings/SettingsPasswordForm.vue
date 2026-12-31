<script setup lang="ts">
import { Lock } from 'lucide-vue-next'

defineProps<{ ctx: any }>()
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-4">
    <div>
      <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.account.title') }}</h3>
      <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.account.desc') }}</p>
    </div>

    <form autocomplete="off" @submit.prevent="ctx.changePassword" class="max-w-md space-y-3.5">
      <input
        id="settings-account-username"
        type="text"
        name="username"
        value="admin"
        autocomplete="username"
        :aria-label="$t('login.username')"
        readonly
        tabindex="-1"
        class="hidden"
      />

      <div>
        <label for="settings-old-password" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">
          {{ $t('settings.account.oldPass') }}
        </label>
        <input
          id="settings-old-password"
          v-model="ctx.oldPassword"
          type="password"
          autocomplete="current-password"
          :placeholder="$t('settings.account.oldPassPlaceholder')"
          class="v2-input"
        />
      </div>
      <div>
        <label for="settings-new-password" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">
          {{ $t('settings.account.newPass') }}
        </label>
        <input
          id="settings-new-password"
          v-model="ctx.newPassword"
          type="password"
          autocomplete="new-password"
          :placeholder="$t('settings.account.newPassPlaceholder')"
          class="v2-input"
        />
      </div>
      <div>
        <label for="settings-confirm-password" class="block text-xs font-semibold text-[var(--v2-ink-muted)] mb-1">
          {{ $t('settings.account.confirmPass') }}
        </label>
        <input
          id="settings-confirm-password"
          v-model="ctx.confirmPassword"
          type="password"
          autocomplete="new-password"
          :placeholder="$t('settings.account.confirmPassPlaceholder')"
          class="v2-input"
        />
      </div>

      <button type="submit" :disabled="ctx.changingPassword" class="v2-btn v2-btn-primary">
        <Lock :size="14" />
        <span>{{ ctx.changingPassword ? $t('settings.account.submitting') : $t('settings.account.submit') }}</span>
      </button>

      <p v-if="ctx.passwordMsg" class="text-xs text-emerald-400 bg-emerald-500/10 border border-emerald-500/25 p-2.5 rounded-lg">
        {{ ctx.passwordMsg }}
      </p>
      <p v-if="ctx.passwordError" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 p-2.5 rounded-lg">
        {{ ctx.passwordError }}
      </p>
    </form>
  </div>
</template>
