<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Edit3, Pause, Play, RefreshCw, Trash2 } from 'lucide-vue-next'
import type { Subscription } from '../../composables/useSubscriptionDetailActions'

defineProps<{
  sub: Subscription
  coverBackdropSrc: string
  supplementing: boolean
  progress: number | null
  activeRuleBadges: { kind: string; value: string }[]
}>()

const emit = defineEmits<{
  (e: 'edit'): void
  (e: 'supplement'): void
  (e: 'toggle-enabled'): void
  (e: 'delete'): void
}>()

const { t } = useI18n({ useScope: 'global' })
</script>

<template>
  <section class="relative v2-panel overflow-hidden">
    <div class="absolute inset-x-0 top-0 h-52 z-0 overflow-hidden pointer-events-none">
      <img v-if="coverBackdropSrc" :src="coverBackdropSrc" class="w-full h-full object-cover blur-3xl opacity-15 scale-125" />
      <div class="absolute inset-0 bg-gradient-to-b from-transparent to-[var(--v2-surface)]"></div>
    </div>

    <div class="p-5 sm:p-7 relative z-10 flex flex-col lg:flex-row gap-6 lg:gap-8">
      <slot name="cover" />

      <div class="flex-1 min-w-0 space-y-5">
        <div class="space-y-2">
          <div class="flex flex-wrap items-center gap-2">
            <span v-if="sub.anime_type && sub.anime_type !== t('detail.type.unknown')" class="v2-pill text-xs border-[var(--v2-accent)]/30 text-[var(--v2-accent)]">
              {{ sub.anime_type }}
            </span>
            <span v-if="sub.completed" class="v2-pill text-[10px] border-emerald-500/35 bg-emerald-500/12 text-emerald-400">
              {{ t('detail.status.finished') }}
            </span>
            <span v-if="!sub.enabled" class="v2-pill text-[10px] border-[var(--v2-warning)]/35 bg-[var(--v2-warning)]/12 text-[var(--v2-warning)]">
              {{ t('detail.status.paused') }}
            </span>
          </div>

          <div class="space-y-1">
            <h1 class="text-2xl sm:text-3xl font-bold tracking-tight text-[var(--v2-ink)] leading-snug">{{ sub.title_cn }}</h1>
            <p v-if="sub.title_jp" class="text-sm text-[var(--v2-ink-muted)]">{{ sub.title_jp }}</p>
            <p v-if="sub.title_en" class="text-xs text-[var(--v2-ink-subtle)]">{{ sub.title_en }}</p>
          </div>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-3 gap-3 p-4 v2-panel-muted">
          <div>
            <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.stats.releaseYear') }}</p>
            <p class="text-base font-semibold font-mono tabular-nums mt-0.5">{{ sub.year || 'N/A' }}</p>
          </div>
          <div>
            <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.stats.season') }}</p>
            <p class="text-base font-semibold font-mono tabular-nums mt-0.5">{{ sub.season || '1' }}</p>
          </div>
          <div class="col-span-2 sm:col-span-1">
            <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.stats.metadata') }}</p>
            <p class="text-base font-semibold mt-0.5 truncate">{{ sub.metadata_provider?.trim() || t('detail.stats.metadataNotRecorded') }}</p>
          </div>
        </div>

        <div class="space-y-2">
          <div class="flex items-end justify-between">
            <div>
              <p class="text-xs text-[var(--v2-ink-muted)]">{{ t('detail.progress.title') }}</p>
              <p class="text-xl font-bold font-mono tabular-nums mt-0.5">
                {{ sub.current_episodes }}
                <span class="text-[var(--v2-ink-subtle)] mx-0.5">/</span>
                {{ sub.total_episodes || '?' }}
              </p>
            </div>
            <div v-if="progress !== null" class="text-right">
              <p class="text-lg font-bold font-mono tabular-nums text-[var(--v2-accent)]">{{ Math.round(progress) }}%</p>
            </div>
          </div>
          <div v-if="progress !== null" class="h-2 w-full bg-[var(--v2-surface-3)] rounded-full overflow-hidden">
            <div class="h-full rounded-full bg-[var(--v2-accent)] transition-all duration-500" :style="{ width: `${progress}%` }"></div>
          </div>
        </div>

        <div class="grid grid-cols-2 sm:flex sm:flex-wrap gap-2 sm:gap-2.5 pt-1">
          <button type="button" class="v2-btn v2-btn-primary w-full sm:w-auto min-w-0 min-h-[38px] justify-center px-2.5 sm:px-5 text-xs sm:text-sm leading-tight text-center" @click="emit('edit')">
            <Edit3 :size="15" class="shrink-0" />
            <span class="truncate">{{ t('detail.actions.modify') }}</span>
          </button>
          <button
            type="button"
            class="v2-btn w-full sm:w-auto min-w-0 min-h-[38px] justify-center px-2.5 sm:px-4 text-xs sm:text-sm leading-tight text-center"
            :disabled="supplementing"
            @click="emit('supplement')"
          >
            <RefreshCw :size="15" class="shrink-0" :class="{ 'animate-spin': supplementing }" />
            <span class="truncate">{{ supplementing ? t('detail.actions.supplementing') : t('detail.actions.supplement') }}</span>
          </button>
          <button
            type="button"
            class="v2-btn w-full sm:w-auto min-w-0 min-h-[38px] justify-center px-2.5 sm:px-4 text-xs sm:text-sm leading-tight text-center"
            :class="sub.enabled ? 'border-amber-500/35 text-amber-400 hover:bg-amber-500/10' : 'border-emerald-500/35 text-emerald-400 hover:bg-emerald-500/10'"
            @click="emit('toggle-enabled')"
          >
            <component :is="sub.enabled ? Pause : Play" :size="15" class="shrink-0" />
            <span class="truncate">{{ sub.enabled ? t('detail.actions.suspend') : t('detail.actions.resume') }}</span>
          </button>
          <button
            type="button"
            class="v2-btn w-full sm:w-auto min-w-0 min-h-[38px] justify-center px-2.5 sm:px-4 text-xs sm:text-sm leading-tight text-center border-red-500/35 text-red-400 hover:bg-red-500/10"
            @click="emit('delete')"
          >
            <Trash2 :size="15" class="shrink-0" />
            <span class="truncate">{{ t('detail.actions.delete') }}</span>
          </button>
        </div>

        <div v-if="sub.description" class="pt-3 border-t border-[var(--v2-border)] space-y-1.5">
          <h3 class="text-xs font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)]">{{ t('detail.synopsis') }}</h3>
          <p class="text-xs sm:text-sm text-[var(--v2-ink-muted)] leading-relaxed">{{ sub.description }}</p>
        </div>

        <div class="flex flex-wrap items-center gap-2 pt-1">
          <span class="text-xs font-semibold text-[var(--v2-ink-subtle)]">{{ t('detail.stats.subgroup') }}:</span>
          <span v-if="sub.subgroup_name" class="v2-pill text-xs text-[var(--v2-ink)]">{{ sub.subgroup_name }}</span>
          <span v-else class="v2-pill text-xs">{{ t('card.generic') }}</span>
        </div>

        <div v-if="activeRuleBadges.length > 0" class="flex flex-wrap items-center gap-1.5 pt-2 border-t border-[var(--v2-border)]">
          <span class="text-[11px] font-semibold text-[var(--v2-ink-subtle)] mr-1">{{ t('detail.rulesSummary') }}:</span>
          <span
            v-for="badge in activeRuleBadges"
            :key="badge.kind"
            class="v2-pill text-[11px] max-w-full sm:max-w-xs truncate"
            :title="`${t('detail.ruleKinds.' + badge.kind)}: ${badge.value}`"
          >
            {{ t('detail.ruleKinds.' + badge.kind) }}: <span class="font-mono">{{ badge.value }}</span>
          </span>
        </div>
      </div>
    </div>
  </section>
</template>
