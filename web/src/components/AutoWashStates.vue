<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertCircle, RefreshCw } from 'lucide-vue-next'

defineProps<{
  variant: 'error' | 'skeleton' | 'empty'
  message?: string
  loading?: boolean
  testId?: string
}>()

const emit = defineEmits<{
  (e: 'retry'): void
}>()

const { t } = useI18n()
</script>

<template>
  <div
    v-if="variant === 'error'"
    class="p-3 rounded-lg bg-red-500/10 border border-red-500/25 text-red-400 text-xs flex flex-wrap items-center justify-between gap-2"
  >
    <div class="flex items-center gap-2 min-w-0">
      <AlertCircle :size="14" class="shrink-0" />
      <span class="break-words">{{ message }}</span>
    </div>
    <button
      type="button"
      :data-testid="testId"
      class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15"
      :disabled="loading"
      @click="emit('retry')"
    >
      <RefreshCw :size="12" :class="{ 'animate-spin': loading }" />
      <span>{{ t('settings.washTab.retry') }}</span>
    </button>
  </div>

  <div
    v-else-if="variant === 'skeleton'"
    data-testid="auto-wash-skeleton"
    class="grid grid-cols-1 md:grid-cols-2 gap-3.5"
  >
    <div v-for="i in 2" :key="i" class="v2-panel-muted p-4 space-y-2.5 animate-pulse">
      <div class="h-4 w-32 rounded bg-[var(--v2-surface-2)]"></div>
      <div class="h-3 w-52 max-w-full rounded bg-[var(--v2-surface-2)]"></div>
    </div>
  </div>

  <div
    v-else
    class="v2-panel-muted p-6 text-center text-xs text-[var(--v2-ink-muted)]"
  >
    {{ message || t('settings.washTab.auditEmpty') }}
  </div>
</template>
