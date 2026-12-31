<script setup lang="ts">
import { computed } from 'vue'
import { Check, Download, Trash2 } from 'lucide-vue-next'
import type { ThemePack } from '../../composables/useTheme'

const props = defineProps<{
  pack: ThemePack
  activePackId: string
  activeStyleId: string
  activeStyleColors?: ThemePack['styles'][number]['colors']
  showActions?: boolean
}>()

const emit = defineEmits<{
  (e: 'select-style', packId: string, styleId: string): void
  (e: 'export', pack: ThemePack): void
  (e: 'remove', pack: ThemePack): void
}>()

const isActivePack = computed(() => props.activePackId === props.pack.id)

const previewColors = computed(() => {
  if (props.activeStyleColors) return props.activeStyleColors
  if (isActivePack.value) {
    const matched = props.pack.styles.find((s) => s.id === props.activeStyleId)
    if (matched) return matched.colors
  }
  return props.pack.styles[0].colors
})
</script>

<template>
  <div
    class="v2-panel-muted p-4 space-y-3 border transition-colors"
    :class="isActivePack ? 'border-[var(--v2-accent)]/55' : 'border-[var(--v2-border)]'"
  >
    <!-- 主题标题与来源 -->
    <div class="flex items-start justify-between gap-2">
      <div class="min-w-0">
        <div class="flex items-center gap-2 flex-wrap">
          <h3 class="text-xs font-bold text-[var(--v2-ink)]">
            {{ pack.nameKey ? $t(pack.nameKey) : pack.name }}
          </h3>
          <span
            class="text-[10px] font-semibold px-1.5 py-0.5 rounded"
            :class="pack.builtin ? 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)]' : 'bg-emerald-500/15 text-emerald-400'"
          >
            {{ pack.builtin ? $t('themeStudio.badgeOfficial') : $t('themeStudio.badgeThirdParty') }}
          </span>
        </div>
        <p class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5 leading-snug">
          {{ pack.descKey ? $t(pack.descKey) : pack.description }}
        </p>
      </div>
      <div class="flex items-center gap-1.5 shrink-0">
        <span class="text-[10px] font-mono text-[var(--v2-ink-subtle)]">
          {{ pack.styles.length }} {{ $t('themeStudio.stylesUnit') }}
        </span>
        <button
          v-if="!pack.builtin && showActions !== false"
          type="button"
          class="v2-btn v2-btn-sm px-1.5 py-1 text-[10px]"
          :title="$t('themePanel.exportJson')"
          :aria-label="$t('themePanel.exportJson')"
          @click="emit('export', pack)"
        >
          <Download :size="12" />
        </button>
        <button
          v-if="!pack.builtin && showActions !== false"
          type="button"
          class="v2-btn v2-btn-sm px-1.5 py-1 text-[10px] text-red-400 hover:bg-red-500/12 border-red-500/30"
          :title="$t('themePanel.deleteBtn')"
          :aria-label="$t('themePanel.deleteBtn')"
          @click="emit('remove', pack)"
        >
          <Trash2 :size="12" />
        </button>
      </div>
    </div>

    <!-- 微缩 UI 结构预览条（直接展示圆角、质感与配色） -->
    <div
      class="p-2.5 border transition-all overflow-hidden"
      :style="{
        backgroundColor: previewColors.bg,
        borderColor: previewColors.borderStrong,
        borderRadius: pack.chrome.radiusPanel,
      }"
    >
      <div class="flex items-center justify-between gap-2 mb-2">
        <div class="flex items-center gap-1.5">
          <span class="w-2 h-2 rounded-full" :style="{ backgroundColor: previewColors.accent }"></span>
          <span
            class="h-2.5 w-16 inline-block"
            :style="{
              backgroundColor: previewColors.surface2,
              borderRadius: pack.chrome.dockRadius,
              border: `1px solid ${previewColors.border}`,
            }"
          ></span>
        </div>
        <span
          class="px-2 py-0.5 text-[9px] font-bold"
          :style="{
            backgroundColor: previewColors.accent,
            color: previewColors.accentInk,
            borderRadius: pack.chrome.radiusBtnSm,
          }"
        >
          Aa
        </span>
      </div>
      <div class="grid grid-cols-2 sm:grid-cols-4 gap-1.5 min-w-0">
        <div
          v-for="n in 4"
          :key="n"
          class="h-7 min-w-0 border"
          :style="{
            backgroundColor: previewColors.surface,
            borderColor: n === 1 ? previewColors.accent : previewColors.border,
            borderRadius: pack.chrome.radiusMuted,
          }"
        ></div>
      </div>
    </div>

    <!-- 色彩风格胶囊选择器 -->
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-1.5 min-w-0">
      <button
        v-for="styleItem in pack.styles"
        :key="styleItem.id"
        type="button"
        @click="emit('select-style', pack.id, styleItem.id)"
        class="px-2.5 py-2 rounded-lg border text-left flex items-center justify-between gap-2 min-w-0 transition-all cursor-pointer"
        :class="isActivePack && activeStyleId === styleItem.id
          ? 'bg-[var(--v2-surface)] border-[var(--v2-accent)] shadow-xs'
          : 'bg-[var(--v2-surface)]/60 border-[var(--v2-border)] hover:border-[var(--v2-border-strong)]'"
      >
        <div class="flex items-center gap-2 min-w-0">
          <span class="flex items-center -space-x-1 shrink-0">
            <span class="w-3.5 h-3.5 rounded-full border border-white/25" :style="{ backgroundColor: styleItem.colors.bg }"></span>
            <span class="w-3.5 h-3.5 rounded-full border border-white/25" :style="{ backgroundColor: styleItem.colors.accent }"></span>
          </span>
          <span class="text-[11px] font-semibold text-[var(--v2-ink)] truncate">
            {{ styleItem.nameKey ? $t(styleItem.nameKey) : styleItem.name }}
          </span>
        </div>
        <Check v-if="isActivePack && activeStyleId === styleItem.id" :size="12" class="text-[var(--v2-accent)] shrink-0" />
        <span v-else class="text-[9px] text-[var(--v2-ink-subtle)] shrink-0">
          {{ styleItem.mode === 'anigo-light' ? $t('themeStudio.modeLightTag') : $t('themeStudio.modeDarkTag') }}
        </span>
      </button>
    </div>
  </div>
</template>
