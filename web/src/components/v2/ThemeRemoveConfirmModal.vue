<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Trash2 } from 'lucide-vue-next'
import type { ThemePack } from '../../composables/useTheme'

defineProps<{
  pack: ThemePack | null
}>()

const emit = defineEmits<{
  (e: 'cancel'): void
  (e: 'confirm'): void
}>()

const { t } = useI18n()
</script>

<template>
  <div
    v-if="pack"
    role="dialog"
    aria-modal="true"
    class="fixed inset-0 z-[120] flex items-center justify-center p-4 bg-black/70 backdrop-blur-sm"
    @click.self="emit('cancel')"
  >
    <div class="v2-panel w-full max-w-md p-6 space-y-4 shadow-2xl border border-[var(--v2-border-strong)]">
      <div class="flex items-start gap-3">
        <div class="w-10 h-10 rounded-xl bg-red-500/15 text-red-400 flex items-center justify-center shrink-0">
          <AlertTriangle :size="18" />
        </div>
        <div class="space-y-1">
          <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('themePanel.removeConfirmTitle') }}</h4>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
            {{ t('themePanel.removeConfirmDesc', { name: pack.name }) }}
          </p>
        </div>
      </div>
      <div class="flex items-center justify-end gap-2 pt-2">
        <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="emit('cancel')">
          {{ t('themePanel.removeCancelBtn') }}
        </button>
        <button
          type="button"
          class="v2-btn v2-btn-sm bg-red-500/15 text-red-400 border-red-500/35 hover:bg-red-500/25"
          @click="emit('confirm')"
        >
          <Trash2 :size="13" />
          <span>{{ t('themePanel.removeConfirmBtn') }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
