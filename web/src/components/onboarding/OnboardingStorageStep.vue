<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { FolderSync } from 'lucide-vue-next'

defineProps<{
  tvBasePath: string
  movieBasePath: string
  useHardLink: string
}>()

const emit = defineEmits<{
  (e: 'update:tvBasePath', value: string): void
  (e: 'update:movieBasePath', value: string): void
  (e: 'update:useHardLink', value: string): void
}>()

const { t } = useI18n()

function applyPreset(key: 'fnos' | 'synology' | 'linux' | 'windows') {
  const tvDir = t('wizard.tvDirName')
  const movieDir = t('wizard.movieDirName')
  const presets = {
    fnos: { tv: `/vol2/1000/TV/Media/${tvDir}`, movie: `/vol2/1000/TV/Media/${movieDir}` },
    synology: { tv: '/volume1/video/Anime/TV', movie: '/volume1/video/Anime/Movies' },
    linux: { tv: `/data/media/${tvDir}`, movie: `/data/media/${movieDir}` },
    windows: { tv: 'D:/Media/Anime/TV', movie: 'D:/Media/Anime/Movies' },
  }
  const p = presets[key]
  if (p) {
    emit('update:tvBasePath', p.tv)
    emit('update:movieBasePath', p.movie)
  }
}
</script>

<template>
  <div class="space-y-6 animate-in fade-in duration-200">
    <div class="flex items-start gap-4">
      <div class="w-12 h-12 rounded-2xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
        <FolderSync :size="24" />
      </div>
      <div class="space-y-1">
        <h3 class="text-base font-black text-[var(--v2-ink)]">{{ $t('wizard.storage.title') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed font-medium">{{ $t('wizard.storage.desc') }}</p>
      </div>
    </div>

    <div class="space-y-2">
      <label class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t('wizard.storage.presetLabel') }}</label>
      <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
        <button type="button" @click="applyPreset('fnos')" class="v2-btn v2-btn-sm rounded-xl font-bold text-xs hover:border-[var(--v2-accent)] hover:text-[var(--v2-accent)]">{{ $t('wizardP5.presetFnos') }}</button>
        <button type="button" @click="applyPreset('synology')" class="v2-btn v2-btn-sm rounded-xl font-bold text-xs hover:border-[var(--v2-accent)] hover:text-[var(--v2-accent)]">{{ $t('wizardP5.presetSynology') }}</button>
        <button type="button" @click="applyPreset('linux')" class="v2-btn v2-btn-sm rounded-xl font-bold text-xs hover:border-[var(--v2-accent)] hover:text-[var(--v2-accent)]">{{ $t('wizardP5.presetLinux') }}</button>
        <button type="button" @click="applyPreset('windows')" class="v2-btn v2-btn-sm rounded-xl font-bold text-xs hover:border-[var(--v2-accent)] hover:text-[var(--v2-accent)]">{{ $t('wizardP5.presetWindows') }}</button>
      </div>
    </div>

    <div class="space-y-4">
      <div class="space-y-1.5">
        <label class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t('wizard.storage.tvPath') }}</label>
        <input
          :value="tvBasePath"
          type="text"
          class="v2-input w-full rounded-2xl font-mono text-xs font-bold bg-[var(--v2-surface-2)]"
          @input="emit('update:tvBasePath', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <div class="space-y-1.5">
        <label class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t('wizard.storage.moviePath') }}</label>
        <input
          :value="movieBasePath"
          type="text"
          class="v2-input w-full rounded-2xl font-mono text-xs font-bold bg-[var(--v2-surface-2)]"
          @input="emit('update:movieBasePath', ($event.target as HTMLInputElement).value)"
        />
      </div>
    </div>

    <div class="space-y-2 pt-2 border-t border-[var(--v2-border)]">
      <label class="text-xs font-black text-[var(--v2-ink-muted)] uppercase tracking-wider">{{ $t('wizard.storage.modeLabel') }}</label>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <label
          class="p-4 rounded-2xl border cursor-pointer transition-all flex flex-col gap-1"
          :class="useHardLink === 'true' ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/8 shadow-sm' : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60'"
        >
          <div class="flex items-center justify-between">
            <span class="font-black text-xs text-[var(--v2-ink)]">{{ $t('wizardP5.hardlinkTitle') }}</span>
            <input
              type="radio"
              value="true"
              :checked="useHardLink === 'true'"
              class="accent-[var(--v2-accent)] w-4 h-4"
              @change="emit('update:useHardLink', 'true')"
            />
          </div>
          <span class="text-[10px] text-[var(--v2-ink-subtle)] font-medium">{{ $t('wizardP5.hardlinkDesc') }}</span>
        </label>
        <label
          class="p-4 rounded-2xl border cursor-pointer transition-all flex flex-col gap-1"
          :class="useHardLink === 'false' ? 'border-[var(--v2-accent)] bg-[var(--v2-accent)]/8 shadow-sm' : 'border-[var(--v2-border)] bg-[var(--v2-surface-2)]/60'"
        >
          <div class="flex items-center justify-between">
            <span class="font-black text-xs text-[var(--v2-ink)]">{{ $t('wizardP5.moveTitle') }}</span>
            <input
              type="radio"
              value="false"
              :checked="useHardLink === 'false'"
              class="accent-[var(--v2-accent)] w-4 h-4"
              @change="emit('update:useHardLink', 'false')"
            />
          </div>
          <span class="text-[10px] text-[var(--v2-ink-subtle)] font-medium">{{ $t('wizardP5.moveDesc') }}</span>
        </label>
      </div>
    </div>
  </div>
</template>
