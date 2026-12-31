<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-vue-next'
import type { WeightDimensionKey, WeightedRule } from '../composables/useAutoWash'

defineProps<{
  subgroupWeights: WeightedRule[]
  weightTabs: Array<{ key: WeightDimensionKey; label: string }>
  activeWeightTab: WeightDimensionKey
  activeWeightRules: WeightedRule[]
  formatAliases: (aliases?: string[]) => string
}>()

defineEmits<{
  (e: 'add-subgroup'): void
  (e: 'move-subgroup', idx: number, delta: -1 | 1): void
  (e: 'remove-subgroup', idx: number): void
  (e: 'update:activeWeightTab', key: WeightDimensionKey): void
  (e: 'add-dimension-rule'): void
  (e: 'remove-dimension-rule', idx: number): void
  (e: 'update-aliases', target: 'subgroup' | 'dimension', idx: number, raw: string): void
}>()

const { t } = useI18n()
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-5">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
      <div>
        <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('settings.washTab.subgroupTitle') }}</h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('settings.washTab.subgroupDesc') }}</p>
      </div>
      <button type="button" class="v2-btn v2-btn-sm shrink-0" @click="$emit('add-subgroup')">
        <Plus :size="13" />
        <span>{{ t('settings.washTab.addRule') }}</span>
      </button>
    </div>

    <div v-if="subgroupWeights.length === 0" class="v2-panel-muted p-4 text-center text-xs text-[var(--v2-ink-muted)]">
      <slot name="rules-empty">{{ t('settings.washTab.rulesEmpty') }}</slot>
    </div>
    <div v-else class="space-y-2">
      <div
        v-for="(rule, idx) in subgroupWeights"
        :key="`sg-${idx}`"
        class="v2-panel-muted p-3 grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center"
      >
        <div class="md:col-span-1 flex items-center justify-between md:justify-start gap-1">
          <div class="flex items-center gap-1">
            <span class="font-mono text-xs font-bold text-[var(--v2-accent)] w-5">#{{ idx + 1 }}</span>
            <button type="button" class="v2-btn v2-btn-ghost p-1" :aria-label="t('settings.washTab.moveUp')" :disabled="idx === 0" @click="$emit('move-subgroup', idx, -1)">
              <ArrowUp :size="13" />
            </button>
            <button type="button" class="v2-btn v2-btn-ghost p-1" :aria-label="t('settings.washTab.moveDown')" :disabled="idx === subgroupWeights.length - 1" @click="$emit('move-subgroup', idx, 1)">
              <ArrowDown :size="13" />
            </button>
          </div>
          <button type="button" class="md:hidden v2-btn v2-btn-ghost p-1.5 text-red-400" :aria-label="t('common.delete')" @click="$emit('remove-subgroup', idx)">
            <Trash2 :size="14" />
          </button>
        </div>
        <div class="md:col-span-3 space-y-1">
          <label :for="`sg-name-${idx}`" class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.ruleNameLabel') }}</label>
          <input :id="`sg-name-${idx}`" v-model="rule.name" type="text" :aria-label="t('settings.washTab.ruleNameLabel')" class="v2-input text-xs" :placeholder="t('settings.washTab.ruleNamePlaceholder')" />
        </div>
        <div class="md:col-span-5 space-y-1">
          <label :for="`sg-aliases-${idx}`" class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.aliasesLabel') }}</label>
          <input
            :id="`sg-aliases-${idx}`"
            :value="formatAliases(rule.aliases)"
            type="text"
            :aria-label="t('settings.washTab.aliasesLabel')"
            class="v2-input text-xs font-mono"
            :placeholder="t('settings.washTab.aliasesPlaceholder')"
            @input="$emit('update-aliases', 'subgroup', idx, ($event.target as HTMLInputElement).value)"
          />
        </div>
        <div class="md:col-span-2 space-y-1">
          <label :for="`sg-score-${idx}`" class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.scoreLabel') }}</label>
          <input :id="`sg-score-${idx}`" v-model.number="rule.score" type="number" :aria-label="t('settings.washTab.scoreLabel')" class="v2-input text-xs font-mono" :placeholder="t('settings.washTab.scorePlaceholder')" />
        </div>
        <div class="hidden md:flex md:col-span-1 justify-end">
          <button type="button" class="v2-btn v2-btn-ghost p-1.5 text-red-400" :aria-label="t('common.delete')" @click="$emit('remove-subgroup', idx)">
            <Trash2 :size="14" />
          </button>
        </div>
      </div>
    </div>

    <div class="pt-3 border-t border-[var(--v2-border)] space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="tab in weightTabs"
            :key="tab.key"
            type="button"
            class="v2-btn v2-btn-sm"
            :class="activeWeightTab === tab.key ? 'v2-btn-primary' : 'v2-btn-ghost'"
            @click="$emit('update:activeWeightTab', tab.key)"
          >
            {{ tab.label }}
          </button>
        </div>
        <button type="button" class="v2-btn v2-btn-sm" @click="$emit('add-dimension-rule')">
          <Plus :size="13" />
          <span>{{ t('settings.washTab.addRule') }}</span>
        </button>
      </div>

      <div v-if="activeWeightRules.length === 0" class="v2-panel-muted p-4 text-center text-xs text-[var(--v2-ink-muted)]">
        <slot name="rules-empty">{{ t('settings.washTab.rulesEmpty') }}</slot>
      </div>
      <div v-else class="space-y-2">
        <div
          v-for="(rule, idx) in activeWeightRules"
          :key="`${activeWeightTab}-${idx}`"
          class="v2-panel-muted p-3 grid grid-cols-1 md:grid-cols-12 gap-2.5 items-center"
        >
          <div class="md:col-span-3 space-y-1">
            <label :for="`dim-name-${activeWeightTab}-${idx}`" class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.ruleNameLabel') }}</label>
            <input :id="`dim-name-${activeWeightTab}-${idx}`" v-model="rule.name" type="text" :aria-label="t('settings.washTab.ruleNameLabel')" class="v2-input text-xs" :placeholder="t('settings.washTab.ruleNamePlaceholder')" />
          </div>
          <div class="md:col-span-6 space-y-1">
            <label :for="`dim-aliases-${activeWeightTab}-${idx}`" class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.aliasesLabel') }}</label>
            <input
              :id="`dim-aliases-${activeWeightTab}-${idx}`"
              :value="formatAliases(rule.aliases)"
              type="text"
              :aria-label="t('settings.washTab.aliasesLabel')"
              class="v2-input text-xs font-mono"
              :placeholder="t('settings.washTab.aliasesPlaceholder')"
              @input="$emit('update-aliases', 'dimension', idx, ($event.target as HTMLInputElement).value)"
            />
          </div>
          <div class="md:col-span-2 space-y-1">
            <label :for="`dim-score-${activeWeightTab}-${idx}`" class="md:hidden block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('settings.washTab.scoreLabel') }}</label>
            <input :id="`dim-score-${activeWeightTab}-${idx}`" v-model.number="rule.score" type="number" :aria-label="t('settings.washTab.scoreLabel')" class="v2-input text-xs font-mono" />
          </div>
          <div class="md:col-span-1 flex justify-end">
            <button type="button" class="v2-btn v2-btn-ghost p-1.5 text-red-400" :aria-label="t('common.delete')" @click="$emit('remove-dimension-rule', idx)">
              <Trash2 :size="14" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
