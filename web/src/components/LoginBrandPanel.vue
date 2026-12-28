<script setup lang="ts">
import type { Component } from 'vue'

export interface LoginHighlightItem {
  icon: Component
  titleKey: string
  descKey: string
}

defineProps<{
  highlights: LoginHighlightItem[]
  locale: string
}>()
</script>

<template>
  <!-- 左侧编辑部放映厅品牌展示区（桌面端） -->
  <section class="hidden lg:flex lg:col-span-7 flex-col justify-between p-12 xl:p-16 relative border-r border-[var(--v2-border)] overflow-hidden">
    <div
      class="pointer-events-none absolute inset-0"
      style="background: radial-gradient(ellipse 85% 65% at 15% 15%, color-mix(in srgb, var(--v2-accent) 18%, transparent), transparent 65%), radial-gradient(circle at 85% 85%, color-mix(in srgb, var(--v2-emerald) 10%, transparent), transparent 55%);"
      aria-hidden="true"
    />
    <div
      class="pointer-events-none absolute inset-0 opacity-[0.06]"
      style="background-image: linear-gradient(to right, currentColor 1px, transparent 1px), linear-gradient(to bottom, currentColor 1px, transparent 1px); background-size: 48px 48px;"
      aria-hidden="true"
    />

    <!-- 顶部徽标与运行态标识 -->
    <div class="relative z-10 flex items-center justify-between">
      <div class="flex items-center gap-3">
        <img
          src="/logo.png"
          alt="Ani-Go Logo"
          class="w-10 h-10 rounded-xl object-cover border border-[var(--v2-border-strong)] shadow-md"
        />
        <div>
          <div class="text-base font-bold tracking-tight">Ani-Go</div>
          <div class="text-[11px] font-mono uppercase tracking-widest text-[var(--v2-ink-subtle)]">Editorial Cinema Workbench</div>
        </div>
      </div>
      <span class="v2-pill font-mono text-[11px]">
        <span class="w-1.5 h-1.5 rounded-full bg-emerald-500"></span>
        {{ $t('loginP6.engineReady') }}
      </span>
    </div>

    <!-- 中部主宣言与 3 张特性卡 -->
    <div class="relative z-10 max-w-2xl space-y-8 my-auto py-8">
      <div class="space-y-4">
        <div class="inline-flex items-center gap-2 px-3 py-1 rounded-full bg-[var(--v2-accent)]/12 border border-[var(--v2-accent)]/25 text-[var(--v2-accent)] text-xs font-semibold">
          <span>{{ $t('loginP6.badge') }}</span>
        </div>
        <h1 class="text-4xl xl:text-5xl font-extrabold tracking-tight leading-[1.12]">
          {{ $t('loginP6.heroTitle') }}
        </h1>
        <p class="text-base text-[var(--v2-ink-muted)] leading-relaxed max-w-xl">
          {{ $t('loginP6.heroDesc') }}
        </p>
      </div>

      <div class="grid gap-3.5">
        <div
          v-for="item in highlights"
          :key="item.titleKey"
          class="v2-panel p-4 flex items-start gap-3.5 backdrop-blur-md bg-[var(--v2-surface)]/80"
        >
          <div class="w-9 h-9 rounded-xl bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] flex items-center justify-center shrink-0 border border-[var(--v2-accent)]/20">
            <component :is="item.icon" :size="17" />
          </div>
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-[var(--v2-ink)]">
              {{ $t(item.titleKey) }}
            </h2>
            <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5 leading-relaxed">
              {{ $t(item.descKey) }}
            </p>
          </div>
        </div>
      </div>
    </div>

    <!-- 底部链接 -->
    <div class="relative z-10 flex items-center justify-between text-xs text-[var(--v2-ink-subtle)]">
      <span>Ani-Go &copy; 2026</span>
      <div class="flex items-center gap-5">
        <a href="https://github.com/xiaoyueRX/Ani-Go" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-ink)] transition-colors">GitHub</a>
        <a :href="locale === 'zh' ? 'https://github.com/xiaoyueRX/Ani-Go/blob/HEAD/docs/05_DEPLOYMENT.md' : 'https://github.com/xiaoyueRX/Ani-Go/blob/HEAD/docs/05_DEPLOYMENT_EN.md'" target="_blank" rel="noopener noreferrer" class="hover:text-[var(--v2-ink)] transition-colors">Documentation</a>
      </div>
    </div>
  </section>
</template>
