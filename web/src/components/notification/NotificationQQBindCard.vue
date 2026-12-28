<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { CheckCircle2, QrCode, XCircle } from 'lucide-vue-next'

defineProps<{ ctx: any }>()
const { t } = useI18n()
</script>

<template>
  <div class="rounded-xl border border-sky-500/30 bg-sky-500/8 p-3.5 space-y-3">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="space-y-0.5 min-w-0">
        <div class="text-xs font-bold text-[var(--v2-ink)] flex items-center gap-1.5">
          <QrCode :size="14" class="text-sky-400 shrink-0" />
          <span>{{ t('notifyCenter.qqBind.title') }}</span>
        </div>
        <p class="text-[11px] text-[var(--v2-ink-muted)]">
          {{ t('notifyCenter.qqBind.hint') }}
        </p>
      </div>
      <button
        type="button"
        class="v2-btn v2-btn-primary v2-btn-sm shrink-0"
        :disabled="ctx.qqBindPhase === 'loading'"
        @click="ctx.startQQBind"
      >
        <QrCode :size="13" />
        <span>
          {{
            ctx.qqBindPhase === 'loading'
              ? t('notifyCenter.qqBind.generating')
              : (ctx.qqBindQrImage || ctx.qqBindPhase === 'expired' || ctx.qqBindPhase === 'error'
                ? t('notifyCenter.qqBind.refreshQr')
                : t('notifyCenter.qqBind.startBtn'))
          }}
        </span>
      </button>
    </div>

    <div
      v-if="ctx.qqBindQrImage && (ctx.qqBindPhase === 'waiting' || ctx.qqBindPhase === 'scanned')"
      class="flex flex-col sm:flex-row items-center gap-4 rounded-lg border border-[var(--v2-border)] bg-[var(--v2-surface)] p-3"
    >
      <img
        :src="ctx.qqBindQrImage"
        :alt="t('notifyCenter.qqBind.title')"
        class="w-40 h-40 rounded-lg bg-white p-1.5 shrink-0 shadow-sm"
      />
      <div class="space-y-1.5 text-center sm:text-left">
        <div
          class="inline-flex items-center gap-1.5 text-xs font-semibold px-2.5 py-1 rounded-full"
          :class="ctx.qqBindPhase === 'scanned'
            ? 'bg-emerald-500/15 text-emerald-400'
            : 'bg-sky-500/15 text-sky-400'"
        >
          <span>
            {{ ctx.qqBindPhase === 'scanned' ? t('notifyCenter.qqBind.scanned') : t('notifyCenter.qqBind.waiting') }}
          </span>
        </div>
        <p class="text-[11px] text-[var(--v2-ink-muted)] leading-relaxed">
          {{ t('notifyCenter.qqBind.scanTip') }}
        </p>
      </div>
    </div>

    <div
      v-else-if="ctx.qqBindPhase === 'bound'"
      class="rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-400 px-3 py-2 text-xs flex items-center gap-2"
    >
      <CheckCircle2 :size="14" class="shrink-0" />
      <span>{{ ctx.qqBindMessage || t('notifyCenter.qqBind.boundSuccess') }}</span>
    </div>

    <div
      v-else-if="ctx.qqBindPhase === 'expired' || ctx.qqBindPhase === 'error'"
      class="rounded-lg border border-amber-500/30 bg-amber-500/10 text-amber-300 px-3 py-2 text-xs flex items-center gap-2"
    >
      <XCircle :size="14" class="shrink-0" />
      <span>{{ ctx.qqBindMessage }}</span>
    </div>
  </div>
</template>
