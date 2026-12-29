<script setup lang="ts">
import { Check, X } from 'lucide-vue-next'

defineProps<{
  currentVersion: string
  loading: boolean
  settingsReady: boolean
  savingSettings: boolean
  customRegexLoading: boolean
  saved: boolean
  error: string
}>()

const emit = defineEmits<{
  saveAll: []
  dismissSaved: []
  dismissError: []
}>()
</script>

<template>
  <section class="v2-panel p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
    <div class="flex items-center gap-3 min-w-0">
      <div>
        <div class="flex items-center gap-2.5 flex-wrap">
          <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('settings.title') }}</h1>
          <span v-if="currentVersion" class="v2-pill font-mono text-[11px]">{{ currentVersion }}</span>
        </div>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.subtitle') }}</p>
      </div>
    </div>

    <button type="button" class="v2-btn v2-btn-primary shrink-0" :disabled="loading || !settingsReady || savingSettings || customRegexLoading" @click="emit('saveAll')">
      <Check :size="15" />
      <span>{{ $t('settings.saveAll') }}</span>
      <kbd class="hidden md:inline-block font-mono text-[10px] px-1.5 py-0.5 rounded bg-black/20">{{ $t('settings.ctrlS') }}</kbd>
    </button>
  </section>

  <div v-if="saved" class="v2-panel border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
    <span>{{ $t('settings.updateSuccess') }} — {{ $t('settings.updateSuccessDesc') }}</span>
    <button type="button" :aria-label="$t('common.close')" @click="emit('dismissSaved')"><X :size="14" /></button>
  </div>

  <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
    <span>{{ error }}</span>
    <button type="button" :aria-label="$t('common.close')" @click="emit('dismissError')"><X :size="14" /></button>
  </div>

  <div v-if="loading" data-testid="settings-loading-skeleton" class="flex flex-col lg:flex-row gap-6 items-start animate-pulse">
    <div class="hidden lg:block w-60 shrink-0 v2-panel p-3 space-y-3">
      <div class="h-3 w-16 rounded bg-[var(--v2-surface-2)]"></div>
      <div v-for="i in 6" :key="`nav-${i}`" class="h-8 rounded-lg bg-[var(--v2-surface-2)]"></div>
    </div>
    <div class="flex-1 min-w-0 w-full space-y-4">
      <div class="v2-panel p-5 sm:p-6 space-y-4">
        <div class="h-4 w-40 rounded bg-[var(--v2-surface-2)]"></div>
        <div class="h-3 w-64 rounded bg-[var(--v2-surface-2)]"></div>
        <div v-for="i in 3" :key="`field-${i}`" class="h-10 rounded-lg bg-[var(--v2-surface-2)]"></div>
      </div>
    </div>
  </div>
</template>
