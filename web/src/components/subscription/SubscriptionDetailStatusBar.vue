<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ChevronLeft, RefreshCw, AlertTriangle } from 'lucide-vue-next'

defineProps<{
  loading: boolean
  actionError: string
  error: string
}>()

const emit = defineEmits<{
  (e: 'back'): void
  (e: 'refresh'): void
}>()

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <div class="flex items-center justify-between gap-3">
    <button type="button" class="v2-btn v2-btn-sm" @click="emit('back')">
      <ChevronLeft :size="15" />
      <span>{{ t('detail.back') }}</span>
    </button>
    <div class="flex items-center gap-2">
      <button type="button" class="v2-btn v2-btn-sm px-2.5" :aria-label="t('common.refresh')" @click="emit('refresh')" :disabled="loading">
        <RefreshCw :size="15" :class="{ 'animate-spin': loading }" />
      </button>
    </div>
  </div>

  <div v-if="actionError" role="alert" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 px-4 py-3 text-xs font-medium break-words">
    {{ actionError }}
  </div>

  <div v-if="error" role="alert" class="max-w-3xl mx-auto">
    <div class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 p-4 flex flex-wrap items-start gap-3">
      <AlertTriangle :size="19" class="shrink-0 mt-0.5" />
      <div class="flex-1 min-w-0">
        <h3 class="font-bold text-sm">{{ t('detail.error.load') }}</h3>
        <p class="text-xs opacity-85 mt-0.5 break-words">{{ error }}</p>
      </div>
      <button type="button" class="v2-btn v2-btn-sm shrink-0 border-red-500/35 text-red-300 hover:bg-red-500/15" @click="emit('refresh')">
        <RefreshCw :size="13" />
        <span>{{ t('common.refresh') }}</span>
      </button>
    </div>
  </div>
</template>
