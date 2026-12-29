<script setup lang="ts">
import { ChevronDown, AlertCircle } from 'lucide-vue-next'

defineProps<{
  filterJson: string
  excludedKeywords: string
  allowedSubgroups: string
  error: string
}>()

const emit = defineEmits<{
  'update:filterJson': [value: string]
  'update:excludedKeywords': [value: string]
  'update:allowedSubgroups': [value: string]
  'apply': []
}>()
</script>

<template>
  <details class="pt-2 border-t border-[var(--v2-border)] text-xs">
    <summary class="cursor-pointer font-semibold text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] flex items-center gap-1.5 select-none min-h-[34px]">
      <ChevronDown :size="14" />
      <span>{{ $t('ruleEditor.advancedToggle') }}</span>
    </summary>
    <div role="dialog" aria-modal="true" :aria-label="$t('ruleEditor.advancedToggle')" class="mt-3 space-y-3">
      <div class="space-y-1">
        <label for="rule-raw-filter-json" class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">filter_json</label>
        <textarea
          id="rule-raw-filter-json"
          :value="filterJson"
          class="v2-input font-mono text-xs h-20 w-full min-w-0"
          placeholder='{"resolution":"1080p","include_keywords":["CHS"]}'
          @input="emit('update:filterJson', ($event.target as HTMLTextAreaElement).value); emit('apply')"
        ></textarea>
      </div>
      <div class="space-y-1">
        <label for="rule-raw-excluded-keywords" class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">excluded_keywords</label>
        <textarea
          id="rule-raw-excluded-keywords"
          :value="excludedKeywords"
          class="v2-input font-mono text-xs h-16 w-full min-w-0"
          placeholder='["720p","RAW"]'
          @input="emit('update:excludedKeywords', ($event.target as HTMLTextAreaElement).value); emit('apply')"
        ></textarea>
      </div>
      <div class="space-y-1">
        <label for="rule-raw-allowed-subgroups" class="text-[11px] font-mono text-[var(--v2-ink-subtle)]">allowed_subgroups</label>
        <textarea
          id="rule-raw-allowed-subgroups"
          :value="allowedSubgroups"
          class="v2-input font-mono text-xs h-16 w-full min-w-0"
          placeholder='["LoliHouse","ANi"]'
          @input="emit('update:allowedSubgroups', ($event.target as HTMLTextAreaElement).value); emit('apply')"
        ></textarea>
      </div>
      <p v-if="error" class="text-xs text-red-400 flex items-center gap-1.5 break-all">
        <AlertCircle :size="13" class="shrink-0" />
        <span>{{ error }}</span>
      </p>
    </div>
  </details>
</template>
