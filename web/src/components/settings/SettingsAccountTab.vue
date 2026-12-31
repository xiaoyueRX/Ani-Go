<script setup lang="ts">
import { Download, RefreshCw, Upload, Trash2, Zap } from 'lucide-vue-next'
import UserAvatar from '../v2/UserAvatar.vue'
import SettingsPasswordForm from './SettingsPasswordForm.vue'
defineProps<{ ctx: any }>()
</script>
<template>
  <div v-if="ctx.activeTab === 'account'" class="space-y-5">
    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <div>
        <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.account.avatarTitle') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.account.avatarDesc') }}</p>
      </div>
      <div class="v2-panel-muted p-4 sm:p-5 flex flex-col sm:flex-row items-center sm:items-start gap-5">
        <button
          type="button"
          class="shrink-0 cursor-pointer rounded-full focus:outline-none focus-visible:ring-2 focus-visible:ring-[var(--v2-accent)]"
          :title="$t('settings.p10.clickUploadAvatar')"
          :aria-label="$t('settings.p10.clickUploadAvatar')"
          @click="ctx.triggerAvatarSelect"
        >
          <UserAvatar :src="ctx.getVal('USER_AVATAR_URL')" username="admin" size="lg" rounded="full" />
        </button>
        <div class="flex-1 w-full space-y-3.5">
          <div class="flex items-center gap-2.5 flex-wrap">
            <input
              id="settings-avatar-file"
              :ref="(el) => { ctx.avatarFileInput = el as HTMLInputElement | null }"
              type="file"
              accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
              :aria-label="$t('settings.account.upload')"
              class="hidden"
              @change="ctx.handleAvatarFileChange"
            />
            <button type="button" @click="ctx.triggerAvatarSelect" :disabled="ctx.avatarUploading" class="v2-btn v2-btn-primary v2-btn-sm">
              <RefreshCw v-if="ctx.avatarUploading" :size="13" class="animate-spin" />
              <Upload v-else :size="13" />
              <span>{{ ctx.avatarUploading ? $t('common.loading') : $t('settings.account.upload') }}</span>
            </button>
            <button v-if="ctx.getVal('USER_AVATAR_URL')" type="button" @click="ctx.clearAvatar" class="v2-btn v2-btn-sm text-red-400">
              <Trash2 :size="13" />
              <span>{{ $t('settings.account.resetAvatar') }}</span>
            </button>
            <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.p10.avatarFormatHint') }}</span>
          </div>
          <div class="space-y-1.5">
            <label for="settings-avatar-url" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.account.avatarUrlLabel') }}</label>
            <div class="flex gap-2">
              <input
                id="settings-avatar-url"
                type="url"
                name="anigo_custom_avatar_url"
                autocomplete="off"
                data-lpignore="true"
                data-1p-ignore="true"
                :value="ctx.getVal('USER_AVATAR_URL')"
                @input="(e: Event) => ctx.setVal('USER_AVATAR_URL', (e.target as HTMLInputElement).value)"
                placeholder="https://example.com/avatar.png"
                class="v2-input font-mono text-xs flex-1"
              />
              <button type="button" @click="ctx.saveAvatarUrl" class="v2-btn v2-btn-sm shrink-0">{{ $t('settings.p10.applyLink') }}</button>
            </div>
          </div>
          <p v-if="ctx.avatarError" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 p-2.5 rounded-lg">{{ ctx.avatarError }}</p>
          <p v-if="ctx.avatarSuccess" class="text-xs text-emerald-400 bg-emerald-500/10 border border-emerald-500/25 p-2.5 rounded-lg">{{ ctx.avatarSuccess }}</p>
        </div>
      </div>
    </div>
    <SettingsPasswordForm :ctx="ctx" />
    <div class="v2-panel p-5 sm:p-6 space-y-4">
      <div class="flex items-center justify-between gap-3">
        <div>
          <h3 class="text-sm font-bold flex items-center gap-2 text-[var(--v2-ink)]">
            <Zap class="text-[var(--v2-accent)]" :size="16" />
            <span>{{ $t('settings.p10.versionUpdateTitle') }}</span>
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.p10.versionUpdateDesc') }}</p>
        </div>
        <span v-if="ctx.currentVersion" class="v2-pill font-mono text-xs">{{ ctx.currentVersion }}</span>
      </div>
      <div class="v2-panel-muted p-4 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="text-xs space-y-1">
          <div>
            <span class="font-semibold">{{ $t('settings.p10.currentVersionLabel') }}</span>
            <span class="font-mono text-[var(--v2-accent)]">{{ ctx.currentVersion || '—' }}</span>
          </div>
          <div class="text-[11px] text-[var(--v2-ink-muted)]">
            {{ $t('settings.p10.repoLabel') }}<a href="https://github.com/xiaoyueRX/Ani-Go/releases" target="_blank" rel="noopener noreferrer" class="text-[var(--v2-accent)] hover:underline">github.com/xiaoyueRX/Ani-Go</a>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <button v-if="ctx.hasNewVersion && ctx.canSelfUpdate" type="button" @click="ctx.triggerUpdate" :disabled="ctx.updating" class="v2-btn v2-btn-primary v2-btn-sm">
            <Download :size="13" />
            <span>{{ ctx.updating ? $t('settings.p10.upgrading') : $t('settings.p10.upgradeTo', { version: ctx.latestVersion }) }}</span>
          </button>
          <button type="button" @click="ctx.triggerManualCheckUpdate" :disabled="ctx.checkingUpdate" class="v2-btn v2-btn-sm">
            <RefreshCw :size="13" :class="{ 'animate-spin': ctx.checkingUpdate }" />
            <span>{{ ctx.checkingUpdate ? $t('settings.p10.checking') : $t('settings.p10.checkNewVersion') }}</span>
          </button>
        </div>
      </div>
      <p v-if="ctx.manualCheckMsg" class="text-xs p-2.5 rounded-lg border" :class="ctx.manualCheckMsgType === 'success' ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/25' : 'bg-red-500/10 text-red-400 border-red-500/25'">
        {{ ctx.manualCheckMsg }}
      </p>
      <div class="v2-panel-muted p-3.5 flex items-center justify-between gap-4">
        <div>
          <div class="text-xs font-semibold">{{ $t('settings.p10.autoCheckTitle') }}</div>
          <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.p10.autoCheckDesc') }}</p>
        </div>
        <button
          type="button"
          role="switch"
          class="v2-switch"
          :aria-checked="ctx.getVal('AUTO_CHECK_UPDATE') !== 'false'"
          :aria-label="$t('settings.p10.autoCheckTitle')"
          @click="ctx.toggleAutoCheckUpdate"
        >
          <span class="v2-switch-thumb"></span>
        </button>
      </div>
    </div>
  </div>
</template>
