<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Check, FileCode2, Sparkles, Upload } from 'lucide-vue-next'

defineProps<{
  modelValue: string
  importError: string
  importSuccess: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'upload-file', file: File): void
  (e: 'fill-template'): void
  (e: 'import-apply'): void
}>()

const { t } = useI18n()
const fileInputRef = ref<HTMLInputElement | null>(null)

function triggerFileImport() {
  fileInputRef.value?.click()
}

function onFileSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''
  emit('upload-file', file)
}
</script>

<template>
  <div class="v2-panel p-5 sm:p-6 space-y-4">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-[var(--v2-border)] pb-4">
      <div>
        <h3 class="text-sm font-bold flex items-center gap-2 text-[var(--v2-ink)]">
          <Sparkles :size="16" class="text-[var(--v2-accent)]" />
          <span>{{ t('themePanel.importerTitle') }}</span>
        </h3>
        <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">
          {{ t('themePanel.importerDesc') }}
        </p>
      </div>

      <div class="flex items-center gap-2 shrink-0 flex-wrap">
        <input ref="fileInputRef" type="file" accept=".json,application/json" class="hidden" @change="onFileSelected" />
        <button type="button" class="v2-btn v2-btn-sm" @click="triggerFileImport">
          <Upload :size="13" />
          <span>{{ t('themePanel.uploadJson') }}</span>
        </button>
        <button type="button" class="v2-btn v2-btn-sm" @click="emit('fill-template')">
          <FileCode2 :size="13" />
          <span>{{ t('themePanel.fillTemplate') }}</span>
        </button>
      </div>
    </div>

    <textarea
      :value="modelValue"
      rows="9"
      spellcheck="false"
      :placeholder="t('themePanel.placeholder')"
      class="w-full rounded-xl p-3.5 font-mono text-xs bg-[var(--v2-surface-2)] border border-[var(--v2-border-strong)] text-[var(--v2-ink)] focus:outline-none focus:border-[var(--v2-accent)] leading-relaxed"
      @input="emit('update:modelValue', ($event.target as HTMLTextAreaElement).value)"
    ></textarea>

    <div v-if="importError" class="v2-panel-muted border border-red-500/35 bg-red-500/10 text-red-400 p-3 flex items-center gap-2 text-xs">
      <AlertTriangle :size="15" class="shrink-0" />
      <span>{{ importError }}</span>
    </div>

    <div v-if="importSuccess" class="v2-panel-muted border border-emerald-500/35 bg-emerald-500/10 text-emerald-400 p-3 flex items-center gap-2 text-xs">
      <Check :size="15" class="shrink-0" />
      <span>{{ importSuccess }}</span>
    </div>

    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pt-1">
      <p class="text-[11px] text-[var(--v2-ink-subtle)]">
        {{ t('themePanel.securityNote') }}
      </p>
      <button type="button" class="v2-btn v2-btn-primary shrink-0" @click="emit('import-apply')">
        <Sparkles :size="14" />
        <span>{{ t('themePanel.importAndApply') }}</span>
      </button>
    </div>
  </div>
</template>
