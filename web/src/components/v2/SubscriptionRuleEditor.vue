<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus } from 'lucide-vue-next'
import RuleKeywordTagSection from './RuleKeywordTagSection.vue'
import RuleRawJsonDrawer from './RuleRawJsonDrawer.vue'
import { useSubscriptionRuleState } from '../../composables/useSubscriptionRuleState'
import {
  RESOLUTION_OPTIONS,
  PRESET_INCLUDE_TAGS,
  PRESET_EXCLUDE_TAGS,
  COMMON_SUBGROUPS,
  dedupeTags,
} from '../../utils/subscriptionRules'

const props = defineProps<{
  filterJson?: string
  excludedKeywords?: string
  allowedSubgroups?: string
  subgroupSuggestions?: string[]
}>()

const emit = defineEmits<{
  'update:filterJson': [value: string]
  'update:excludedKeywords': [value: string]
  'update:allowedSubgroups': [value: string]
}>()

const { t } = useI18n()

const {
  ruleState,
  rawFilterJson,
  rawExcludedJson,
  rawSubgroupsJson,
  jsonError,
  includeInput,
  excludeInput,
  subgroupInput,
  setResolution,
  addTag,
  removeTag,
  togglePreset,
  isSelected,
  applyRawJsonEdit,
} = useSubscriptionRuleState(props, emit, t)

const subgroupPool = computed(() =>
  dedupeTags([...(props.subgroupSuggestions || []), ...COMMON_SUBGROUPS, ...ruleState.value.allowedSubgroups])
)
</script>

<template>
  <div class="v2-panel-muted p-4 space-y-4">
    <!-- 画质优选 -->
    <div class="space-y-2">
      <div class="flex flex-wrap items-center justify-between gap-1 text-xs">
        <span class="font-semibold text-[var(--v2-ink)]">{{ $t('ruleEditor.resolutionLabel') }}</span>
        <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('ruleEditor.resolutionHint') }}</span>
      </div>
      <div class="flex flex-wrap gap-2">
        <button
          v-for="res in RESOLUTION_OPTIONS"
          :key="res || 'any'"
          type="button"
          @click="setResolution(res)"
          class="min-h-[34px] px-3 rounded-full text-xs font-semibold border transition-colors cursor-pointer"
          :class="ruleState.resolution === res
            ? 'bg-[var(--v2-accent)] text-[var(--v2-accent-ink)] border-[var(--v2-accent)]'
            : 'bg-[var(--v2-surface)] text-[var(--v2-ink-muted)] border-[var(--v2-border)] hover:text-[var(--v2-ink)]'"
        >
          {{ res === '' ? $t('ruleEditor.resolutionAny') : (res === '2160p' ? '4K (2160p)' : res) }}
        </button>
      </div>
    </div>

    <RuleKeywordTagSection
      :label="$t('ruleEditor.includeLabel')"
      :hint="$t('ruleEditor.includeHint')"
      :placeholder="$t('ruleEditor.includePlaceholder')"
      :tags="ruleState.includeKeywords"
      v-model:input="includeInput"
      :presets="PRESET_INCLUDE_TAGS"
      tone="emerald"
      prefix="+"
      @add="addTag('include', $event)"
      @remove="removeTag('include', $event)"
      @toggle-preset="togglePreset('include', $event)"
    />

    <RuleKeywordTagSection
      :label="$t('ruleEditor.excludeLabel')"
      :hint="$t('ruleEditor.excludeHint')"
      :placeholder="$t('ruleEditor.excludePlaceholder')"
      :tags="ruleState.excludeKeywords"
      v-model:input="excludeInput"
      :presets="PRESET_EXCLUDE_TAGS"
      tone="red"
      prefix="-"
      @add="addTag('exclude', $event)"
      @remove="removeTag('exclude', $event)"
      @toggle-preset="togglePreset('exclude', $event)"
    />

    <!-- 允许字幕组多选 -->
    <div class="space-y-2 pt-2 border-t border-[var(--v2-border)]">
      <div class="flex flex-wrap items-center justify-between gap-1 text-xs">
        <span class="font-semibold text-[var(--v2-ink)]">{{ $t('ruleEditor.subgroupsLabel') }}</span>
        <span class="text-[11px] text-[var(--v2-ink-subtle)]">{{ $t('ruleEditor.subgroupsHint') }}</span>
      </div>
      <div class="flex flex-wrap gap-2">
        <button
          v-for="grp in subgroupPool"
          :key="grp"
          type="button"
          @click="togglePreset('subgroup', grp)"
          class="min-h-[34px] px-2.5 rounded-lg text-xs font-medium border transition-colors cursor-pointer"
          :class="isSelected(ruleState.allowedSubgroups, grp)
            ? 'bg-[var(--v2-accent)]/15 border-[var(--v2-accent)] text-[var(--v2-accent)] font-semibold'
            : 'bg-[var(--v2-surface)] border-[var(--v2-border)] text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)]'"
        >
          {{ grp }}
        </button>
      </div>
      <div class="flex gap-2">
        <input
          v-model="subgroupInput"
          type="text"
          class="v2-input h-9 text-xs flex-1 min-w-0"
          :placeholder="$t('ruleEditor.subgroupsPlaceholder')"
          @keydown.enter.prevent="addTag('subgroup', subgroupInput)"
        />
        <button type="button" class="v2-btn v2-btn-sm shrink-0 min-h-[34px]" :disabled="!subgroupInput.trim()" @click="addTag('subgroup', subgroupInput)">
          <Plus :size="13" />
          <span>{{ $t('ruleEditor.subgroupsAddBtn') }}</span>
        </button>
      </div>
    </div>

    <RuleRawJsonDrawer
      v-model:filter-json="rawFilterJson"
      v-model:excluded-keywords="rawExcludedJson"
      v-model:allowed-subgroups="rawSubgroupsJson"
      :error="jsonError"
      @apply="applyRawJsonEdit"
    />
  </div>
</template>
