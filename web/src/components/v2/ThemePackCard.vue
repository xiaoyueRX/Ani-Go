<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Check, Download, Moon, Sun, Trash2 } from 'lucide-vue-next'
import type { ThemePack } from '../../composables/useTheme'

defineProps<{
  pack: ThemePack
  activePackId: string
  activeStyleId: string
  activeStyleColors: ThemePack['styles'][number]['colors']
}>()

const emit = defineEmits<{
  (e: 'select-style', packId: string, styleId: string): void
  (e: 'export', pack: ThemePack): void
  (e: 'remove', pack: ThemePack): void
}>()

const { t } = useI18n()
</script>

<template>
  <div
    class="v2-panel-muted p-4 sm:p-5 space-y-4 border transition-colors"
    :class="activePackId === pack.id ? 'border-[var(--v2-accent)]/60' : 'border-[var(--v2-border)]'"
  >
    <div class="flex flex-col sm:flex-row sm:items-start justify-between gap-3">
      <div class="space-y-1 min-w-0">
        <div class="flex items-center gap-2 flex-wrap">
          <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ pack.name }}</h4>
          <span
            class="text-[10px] font-semibold px-2 py-0.5 rounded-full"
            :class="pack.builtin ? 'bg-[var(--v2-accent)]/15 text-[var(--v2-accent)]' : 'bg-emerald-500/15 text-emerald-400'"
          >
            {{ pack.builtin ? t('themePanel.officialBadge') : t('themePanel.thirdPartyBadge') }}
          </span>
          <span class="v2-pill font-mono text-[10px]">v{{ pack.version }}</span>
          <span class="text-[11px] text-[var(--v2-ink-subtle)]">by {{ pack.author }}</span>
        </div>
        <p class="text-xs text-[var(--v2-ink-muted)]">{{ pack.description }}</p>
      </div>

      <div class="flex items-center gap-1.5 shrink-0 flex-wrap">
        <button type="button" class="v2-btn v2-btn-sm" @click="emit('export', pack)">
          <Download :size="13" />
          <span>{{ t('themePanel.exportJson') }}</span>
        </button>
        <button
          v-if="!pack.builtin"
          type="button"
          class="v2-btn v2-btn-sm text-red-400 hover:border-red-500/40"
          @click="emit('remove', pack)"
        >
          <Trash2 :size="13" />
          <span>{{ t('themePanel.deleteBtn') }}</span>
        </button>
      </div>
    </div>

    <div class="grid lg:grid-cols-12 gap-4 items-center">
      <!-- 微缩实时预览框 -->
      <div
        class="lg:col-span-5 p-3 border"
        :style="{
          backgroundColor: activeStyleColors.bg,
          borderColor: activeStyleColors.borderStrong,
          borderRadius: pack.chrome.radiusPanel,
        }"
      >
        <div class="flex items-center justify-between gap-2 mb-2.5">
          <div class="flex items-center gap-1.5">
            <span class="w-2.5 h-2.5 rounded-full" :style="{ backgroundColor: activeStyleColors.accent }"></span>
            <span
              class="h-3 w-20 inline-block"
              :style="{
                backgroundColor: activeStyleColors.surface2,
                borderRadius: pack.chrome.dockRadius,
                border: `1px solid ${activeStyleColors.border}`,
              }"
            ></span>
          </div>
          <span
            class="inline-block h-4 w-12"
            aria-hidden="true"
            :style="{
              backgroundColor: activeStyleColors.accent,
              borderRadius: pack.chrome.radiusBtnSm,
            }"
          ></span>
        </div>
        <div class="grid grid-cols-3 gap-2">
          <div
            v-for="idx in 3"
            :key="idx"
            class="h-10 p-1.5 border flex flex-col justify-between"
            :style="{
              backgroundColor: activeStyleColors.surface,
              borderColor: idx === 1 ? activeStyleColors.accent : activeStyleColors.border,
              borderRadius: pack.chrome.radiusMuted,
            }"
          >
            <span class="block h-1.5 w-8 rounded-full" :style="{ backgroundColor: activeStyleColors.ink, opacity: 0.75 }"></span>
            <span class="block h-1 w-full rounded-full" :style="{ backgroundColor: idx === 1 ? activeStyleColors.accent : activeStyleColors.surface3 }"></span>
          </div>
        </div>
      </div>

      <!-- 多色彩风格开关网格 -->
      <div class="lg:col-span-7 grid grid-cols-1 sm:grid-cols-2 gap-2">
        <button
          v-for="st in pack.styles"
          :key="st.id"
          type="button"
          class="p-2.5 rounded-xl border text-left flex items-center justify-between gap-2 transition-all cursor-pointer min-w-0"
          :class="activePackId === pack.id && activeStyleId === st.id
            ? 'bg-[var(--v2-surface)] border-[var(--v2-accent)] ring-2 ring-[var(--v2-accent)]/20'
            : 'bg-[var(--v2-surface)]/70 border-[var(--v2-border)] hover:border-[var(--v2-border-strong)]'"
          @click="emit('select-style', pack.id, st.id)"
        >
          <div class="flex items-center gap-2.5 min-w-0">
            <div class="flex items-center -space-x-1 shrink-0">
              <span class="w-4 h-4 rounded-full border border-white/25" :style="{ backgroundColor: st.colors.bg }"></span>
              <span class="w-4 h-4 rounded-full border border-white/25" :style="{ backgroundColor: st.colors.accent }"></span>
            </div>
            <div class="min-w-0">
              <div class="text-xs font-semibold text-[var(--v2-ink)] truncate">{{ st.name }}</div>
              <div class="text-[10px] text-[var(--v2-ink-subtle)] flex items-center gap-1">
                <Sun v-if="st.mode === 'anigo-light'" :size="10" />
                <Moon v-else :size="10" />
                <span>{{ st.mode === 'anigo-light' ? t('themePanel.lightMode') : t('themePanel.darkMode') }}</span>
              </div>
            </div>
          </div>
          <Check
            v-if="activePackId === pack.id && activeStyleId === st.id"
            :size="14"
            class="text-[var(--v2-accent)] shrink-0"
          />
        </button>
      </div>
    </div>
  </div>
</template>
