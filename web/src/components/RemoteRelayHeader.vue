<script setup lang="ts">
import { Check, CloudDownload, Play, Search, Wifi } from 'lucide-vue-next'

defineProps<{
  enabled: boolean
  dryRun: boolean
  activeCount: number
  maxConcurrent: number
  loading: boolean
  testing: boolean
  scanning: boolean
  saving: boolean
}>()

const emit = defineEmits<{
  (e: 'test'): void
  (e: 'scan-dry'): void
  (e: 'scan-now'): void
  (e: 'save'): void
}>()
</script>

<template>
  <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
    <div class="flex items-start gap-3 min-w-0">
      <div class="w-10 h-10 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
        <CloudDownload :size="20" />
      </div>
      <div class="min-w-0">
        <div class="flex items-center gap-2 flex-wrap">
          <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ $t('settings.relay.title') }}</h3>
          <span
            class="v2-pill text-[11px] font-semibold"
            :class="enabled ? 'text-emerald-400 border-emerald-500/35 bg-emerald-500/10' : 'text-[var(--v2-ink-muted)]'"
          >
            {{ enabled ? $t('settings.relay.statusEnabled') : $t('settings.relay.statusDisabled') }}
          </span>
          <span
            v-if="dryRun"
            class="v2-pill text-[11px] font-semibold text-amber-400 border-amber-500/35 bg-amber-500/10"
          >
            Dry-Run
          </span>
          <span class="v2-pill text-[11px] font-mono">
            {{ $t('settings.relay.activeSlots') }}: {{ activeCount }}/{{ maxConcurrent }}
          </span>
        </div>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-1 leading-relaxed">
          {{ $t('settings.relay.subtitle') }}
        </p>
      </div>
    </div>

    <div class="flex items-center gap-2 flex-wrap w-full sm:w-auto shrink-0">
      <button type="button" class="v2-btn v2-btn-sm" :disabled="testing || loading" @click="emit('test')">
        <Wifi :size="13" :class="{ 'animate-pulse': testing }" />
        <span>{{ testing ? $t('settings.relay.testing') : $t('settings.relay.testBtn') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="scanning || loading" @click="emit('scan-dry')">
        <Search :size="13" :class="{ 'animate-spin': scanning }" />
        <span>{{ $t('settings.relay.scanDryRunBtn') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-sm" :disabled="scanning || loading" @click="emit('scan-now')">
        <Play :size="13" />
        <span>{{ $t('settings.relay.scanNowBtn') }}</span>
      </button>
      <button type="button" class="v2-btn v2-btn-primary v2-btn-sm" :disabled="saving || loading" @click="emit('save')">
        <Check :size="13" />
        <span>{{ saving ? $t('settings.relay.saving') : $t('settings.relay.saveBtn') }}</span>
      </button>
    </div>
  </div>
</template>
