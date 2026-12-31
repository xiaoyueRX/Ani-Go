<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Sparkles, X, Download, ExternalLink } from 'lucide-vue-next'

defineProps<{
  latestVersion: string
  updating: boolean
  updateProgress: { message: string; progress: number }
  canSelfUpdate: boolean
}>()

const emit = defineEmits<{
  (e: 'dismiss'): void
  (e: 'trigger-update'): void
}>()

const { t } = useI18n()
</script>

<template>
  <!-- 新版本提示浮窗（挂载在共享堆叠容器内，避免 375px 下与 Toast 重叠） -->
  <div class="pointer-events-auto v2-panel border border-[var(--v2-accent)]/35 shadow-2xl p-4 flex flex-col gap-3 w-[calc(100vw-2rem)] max-w-[calc(100vw-2rem-env(safe-area-inset-left,0px)-env(safe-area-inset-right,0px))] sm:w-auto sm:min-w-[280px] sm:max-w-sm">
    <div class="flex items-start justify-between gap-3">
      <div class="flex items-center gap-2.5 min-w-0">
        <div class="w-9 h-9 rounded-lg bg-[var(--v2-accent)]/15 text-[var(--v2-accent)] flex items-center justify-center shrink-0">
          <Sparkles :size="18" />
        </div>
        <div class="min-w-0">
          <div class="flex items-center gap-1.5 flex-wrap">
            <span class="text-[11px] font-semibold text-[var(--v2-accent)]">{{ t('nav.updateCard.badge') }}</span>
            <span class="v2-pill font-mono text-[10px] max-w-[120px] truncate">{{ latestVersion }}</span>
          </div>
          <h4 class="text-sm font-semibold mt-0.5 text-[var(--v2-ink)]">{{ t('nav.updateCard.title') }}</h4>
        </div>
      </div>
      <button type="button" @click="emit('dismiss')" class="p-1 rounded-md text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] shrink-0" :aria-label="t('nav.updateCard.close')">
        <X :size="15" />
      </button>
    </div>

    <div v-if="updating" class="v2-panel-muted p-2.5 space-y-1.5">
      <div class="flex items-center justify-between text-xs font-medium gap-2">
        <span class="text-[var(--v2-accent)] truncate">{{ updateProgress.message }}</span>
        <span class="font-mono text-[var(--v2-accent)] tabular-nums shrink-0">{{ updateProgress.progress }}%</span>
      </div>
      <div class="h-1.5 w-full bg-[var(--v2-surface-3)] rounded-full overflow-hidden">
        <div class="h-full bg-[var(--v2-accent)] transition-all" :style="{ width: `${updateProgress.progress}%` }"></div>
      </div>
    </div>

    <div v-else class="text-xs text-[var(--v2-ink-muted)] leading-relaxed break-words">
      <span v-if="canSelfUpdate">{{ t('nav.updateCard.selfUpdateHint') }}</span>
      <span v-else>
        {{ t('nav.updateCard.dockerHintPrefix') }}
        <code>docker compose pull ani-go</code>
        {{ t('nav.updateCard.dockerHintMid') }}
        <code>docker compose up -d ani-go</code>
        {{ t('nav.updateCard.dockerHintSuffix') }}
      </span>
    </div>

    <div class="flex items-center gap-2">
      <button
        v-if="canSelfUpdate"
        type="button"
        @click="emit('trigger-update')"
        :disabled="updating"
        class="v2-btn v2-btn-primary v2-btn-sm flex-1"
      >
        <Download :size="14" />
        <span>{{ updating ? t('nav.updateCard.updating') : t('nav.updateCard.updateNow') }}</span>
      </button>
      <a
        href="https://github.com/xiaoyueRX/Ani-Go/releases"
        target="_blank"
        rel="noopener noreferrer"
        class="v2-btn v2-btn-ghost v2-btn-sm text-xs"
      >
        <span>{{ t('nav.updateCard.releaseNotes') }}</span>
        <ExternalLink :size="12" />
      </a>
    </div>
  </div>
</template>
