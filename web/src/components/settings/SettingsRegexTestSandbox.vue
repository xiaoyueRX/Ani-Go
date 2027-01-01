<script setup lang="ts">
import { RefreshCw, Play } from 'lucide-vue-next'
defineProps<{ ctx: any }>()
</script>

<template>
  <!-- 正则实时沙盒测试 -->
  <div class="v2-panel p-5 sm:p-6 space-y-4" data-testid="regex-test-sandbox">
    <div>
      <h4 class="text-sm font-bold text-[var(--v2-ink)] flex items-center gap-2">
        <Play :size="15" class="text-[var(--v2-accent)]" />
        <span>{{ $t('settings.customRegexTab.testTitle') }}</span>
      </h4>
      <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.customRegexTab.testDesc') }}</p>
    </div>

    <div
      v-if="ctx.hasUnsavedRegexChanges"
      data-testid="regex-unsaved-warning"
      class="rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-300"
    >
      {{ $t('settings.p10.regexUnsavedHint') }}
    </div>

    <div class="flex flex-col sm:flex-row gap-2.5">
      <input
        type="text"
        v-model="ctx.regexTestTitle"
        data-testid="regex-test-input"
        :placeholder="$t('settings.customRegexTab.testInputPlaceholder')"
        class="v2-input font-mono text-xs flex-1"
        @keydown.enter="ctx.runRegexTest"
      />
      <button
        type="button"
        data-testid="regex-test-btn"
        class="v2-btn v2-btn-primary shrink-0"
        @click="ctx.runRegexTest"
        :disabled="ctx.regexTesting || !ctx.regexTestTitle.trim()"
      >
        <RefreshCw v-if="ctx.regexTesting" :size="14" class="animate-spin" />
        <Play v-else :size="14" />
        <span>{{ ctx.regexTesting ? $t('settings.customRegexTab.testing') : $t('settings.customRegexTab.testBtn') }}</span>
      </button>
    </div>

    <div
      v-if="ctx.regexTestStale && !ctx.regexTestResult && ctx.regexTestTitle?.trim()"
      data-testid="regex-test-stale-hint"
      class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-300"
    >
      {{ $t('settings.customRegexTab.testStaleHint') }}
    </div>

    <div v-if="ctx.regexTestResult" data-testid="regex-test-result" class="v2-panel-muted p-4 space-y-3">
      <div class="flex items-center justify-between border-b border-[var(--v2-border)] pb-2 text-xs">
        <span class="font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.customRegexTab.parseResult') }}</span>
        <span class="v2-pill text-[10px]">{{ $t('settings.p4.parsed') }}</span>
      </div>
      <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5 text-xs">
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)] col-span-2">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.animeTitle') }}</div>
          <div class="font-bold truncate mt-0.5" :title="ctx.regexTestResult.title">{{ ctx.regexTestResult.title || '-' }}</div>
        </div>
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.subgroup') }}</div>
          <div class="font-bold truncate mt-0.5">{{ ctx.regexTestResult.subgroup || $t('settings.p4.unrecognized') }}</div>
        </div>
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.resolution') }}</div>
          <div class="font-bold text-[var(--v2-accent)] mt-0.5">{{ ctx.regexTestResult.resolution || $t('settings.p4.unknown') }}</div>
        </div>
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.season') }}</div>
          <div class="font-bold font-mono text-emerald-400 mt-0.5">S{{ ctx.regexTestResult.season }}</div>
        </div>
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.episode') }}</div>
          <div class="font-bold font-mono text-[var(--v2-accent)] mt-0.5">E{{ ctx.regexTestResult.episode }}</div>
        </div>
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.isBatch') }}</div>
          <div class="font-semibold mt-0.5" :class="ctx.regexTestResult.is_batch ? 'text-amber-400' : 'text-[var(--v2-ink-muted)]'">
            {{ ctx.regexTestResult.is_batch ? $t('settings.p4.batchLabel') : $t('settings.p4.singleLabel') }}
          </div>
        </div>
        <div class="p-3 rounded-lg bg-[var(--v2-surface)] border border-[var(--v2-border)]">
          <div class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('settings.customRegexTab.isSpecial') }}</div>
          <div class="font-semibold mt-0.5" :class="ctx.regexTestResult.is_special ? 'text-[var(--v2-accent)]' : 'text-[var(--v2-ink-muted)]'">
            {{ ctx.regexTestResult.is_special ? $t('settings.p4.specialLabel') : $t('settings.p4.regularLabel') }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
