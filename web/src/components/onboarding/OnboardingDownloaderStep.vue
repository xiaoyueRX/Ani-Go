<script setup lang="ts">
import { Download, RefreshCw, HardDrive, Check, X } from 'lucide-vue-next'
import type { DownloaderType } from '../../utils/setupDownloader'

defineProps<{
  dlType: DownloaderType
  downloader: {
    host: string
    username?: string
    password?: string
    secret?: string
  }
  dlTesting: boolean
  dlTestResult: { success?: boolean; error?: string } | null
}>()

const emit = defineEmits<{
  (e: 'update:dlType', value: DownloaderType): void
  (e: 'test'): void
}>()
</script>

<template>
  <div class="space-y-6 animate-in fade-in duration-200">
    <div class="flex items-start gap-4">
      <div class="w-12 h-12 rounded-2xl bg-secondary/10 text-secondary flex items-center justify-center shrink-0">
        <Download :size="24" />
      </div>
      <div class="space-y-1">
        <h3 class="text-base font-black text-base-content">{{ $t('wizard.downloader.title') }}</h3>
        <p class="text-xs text-base-content/60 leading-relaxed font-medium">{{ $t('wizard.downloader.desc') }}</p>
      </div>
    </div>

    <div class="grid grid-cols-1 min-[360px]:grid-cols-3 gap-2">
      <button type="button" @click="emit('update:dlType', 'qbittorrent')" class="btn btn-sm rounded-xl font-bold text-xs" :class="dlType === 'qbittorrent' ? 'btn-primary' : 'btn-outline'">qBittorrent</button>
      <button type="button" @click="emit('update:dlType', 'transmission')" class="btn btn-sm rounded-xl font-bold text-xs" :class="dlType === 'transmission' ? 'btn-primary' : 'btn-outline'">Transmission</button>
      <button type="button" @click="emit('update:dlType', 'aria2')" class="btn btn-sm rounded-xl font-bold text-xs" :class="dlType === 'aria2' ? 'btn-primary' : 'btn-outline'">Aria2</button>
    </div>

    <div class="space-y-3.5">
      <div class="space-y-1.5">
        <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t('wizard.downloader.host') }}</label>
        <input v-model="downloader.host" type="text" class="input input-bordered w-full rounded-2xl font-mono text-xs font-bold bg-base-200/50" />
      </div>

      <div v-if="dlType !== 'aria2'" class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div class="space-y-1.5">
          <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t('wizard.downloader.user') }}</label>
          <input v-model="downloader.username" type="text" class="input input-bordered w-full rounded-2xl text-xs font-bold bg-base-200/50" />
        </div>
        <div class="space-y-1.5">
          <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t('wizard.downloader.pass') }}</label>
          <input v-model="downloader.password" type="password" class="input input-bordered w-full rounded-2xl text-xs font-bold bg-base-200/50" />
        </div>
      </div>

      <div v-if="dlType === 'aria2'" class="space-y-1.5">
        <label class="text-xs font-black text-base-content/70 uppercase tracking-wider">{{ $t('wizard.downloader.secret') }}</label>
        <input v-model="downloader.secret" type="password" class="input input-bordered w-full rounded-2xl text-xs font-bold bg-base-200/50" />
      </div>

      <div class="pt-2 flex flex-wrap items-center justify-between gap-2">
        <button type="button" @click="emit('test')" :disabled="dlTesting" class="btn btn-outline btn-sm rounded-xl font-bold gap-2 text-xs">
          <RefreshCw v-if="dlTesting" :size="13" class="animate-spin" />
          <HardDrive v-else :size="13" />
          <span>{{ dlTesting ? $t('wizard.downloader.testing') : $t('wizard.downloader.testBtn') }}</span>
        </button>
        <div v-if="dlTestResult" class="text-xs font-bold">
          <span v-if="dlTestResult.success" class="text-success flex items-center gap-1"><Check :size="14" /> {{ $t('wizard.downloader.testSuccess') }}</span>
          <span v-else class="text-error flex items-center gap-1"><X :size="14" /> {{ $t('wizard.downloader.testFailed') }}{{ dlTestResult.error }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
