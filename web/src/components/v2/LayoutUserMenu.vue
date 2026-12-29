<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Settings, LogOut } from 'lucide-vue-next'

defineProps<{
  username: string
  resolvedAvatarSrc: string
  userInitial: string
  isUserMenuOpen: boolean
}>()

const emit = defineEmits<{
  (e: 'toggle-user-menu'): void
  (e: 'close-user-menu'): void
  (e: 'avatar-error'): void
  (e: 'logout'): void
}>()

const { t } = useI18n()
</script>

<template>
  <div class="relative" data-user-menu>
    <button
      type="button"
      aria-haspopup="menu"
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
</template>
