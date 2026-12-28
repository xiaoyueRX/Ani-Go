<script setup lang="ts">
import { SlidersHorizontal } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()

const washEnabledMode = defineModel<'inherit' | 'enabled' | 'disabled'>('washEnabledMode', { required: true })
const washDryRunMode = defineModel<'inherit' | 'on' | 'off'>('washDryRunMode', { required: true })
const washMinScoreDelta = defineModel<string>('washMinScoreDelta', { required: true })
const washCleanupPolicy = defineModel<'inherit' | 'delayed' | 'immediate'>('washCleanupPolicy', { required: true })
const washCleanupDelayHours = defineModel<string>('washCleanupDelayHours', { required: true })
const washSubgroupOrder = defineModel<string>('washSubgroupOrder', { required: true })
</script>

<template>
  <div class="v2-panel-muted p-4 space-y-3" data-testid="subscription-wash-override-form">
    <div class="flex items-center gap-2">
      <SlidersHorizontal :size="15" class="text-[var(--v2-accent)] shrink-0" />
      <p class="text-xs font-bold text-[var(--v2-ink)]">{{ t('edit.label.washOverrideTitle') }}</p>
    </div>
    <p class="text-[11px] text-[var(--v2-ink-muted)]">{{ t('edit.label.washOverrideDesc') }}</p>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      <div class="space-y-1">
        <label class="block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.washEnabled') }}</label>
        <select v-model="washEnabledMode" class="v2-input text-xs cursor-pointer">
          <option value="inherit">{{ t('edit.label.washInherit') }}</option>
          <option value="enabled">{{ t('edit.label.washForceOn') }}</option>
          <option value="disabled">{{ t('edit.label.washForceOff') }}</option>
        </select>
      </div>

      <div class="space-y-1">
        <label class="block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.washDryRun') }}</label>
        <select v-model="washDryRunMode" class="v2-input text-xs cursor-pointer">
          <option value="inherit">{{ t('edit.label.washInherit') }}</option>
          <option value="on">{{ t('edit.label.washForceOn') }}</option>
          <option value="off">{{ t('edit.label.washForceOff') }}</option>
        </select>
      </div>

      <div class="space-y-1">
        <label class="block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.washCleanupPolicy') }}</label>
        <select v-model="washCleanupPolicy" class="v2-input text-xs cursor-pointer">
          <option value="inherit">{{ t('edit.label.washInherit') }}</option>
          <option value="delayed">{{ t('settings.washTab.policyDelayed') }}</option>
          <option value="immediate">{{ t('settings.washTab.policyImmediate') }}</option>
        </select>
      </div>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <div class="space-y-1">
        <label class="block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.washMinDelta') }}</label>
        <input v-model="washMinScoreDelta" type="number" min="0" class="v2-input font-mono text-xs" :placeholder="t('edit.label.washInheritPlaceholder')" />
      </div>
      <div class="space-y-1">
        <label class="block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.washDelayHours') }}</label>
        <input v-model="washCleanupDelayHours" type="number" min="1" class="v2-input font-mono text-xs" :placeholder="t('edit.label.washInheritPlaceholder')" />
      </div>
    </div>

    <div class="space-y-1">
      <label class="block text-[11px] font-semibold text-[var(--v2-ink-muted)]">{{ t('edit.label.washSubgroupOrder') }}</label>
      <input v-model="washSubgroupOrder" type="text" class="v2-input text-xs" :placeholder="t('edit.label.washSubgroupOrderPlaceholder')" />
    </div>
  </div>
</template>
