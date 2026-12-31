<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Loader2, Sparkles, Upload, X } from 'lucide-vue-next'

const props = defineProps<{ ctx: any }>()
const dialogRef = ref<HTMLElement | null>(null)

watch(() => props.ctx.showPluginModal, async open => {
  if (open) { await nextTick(); dialogRef.value?.focus() }
})

function handleEscapeKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.ctx.showPluginModal && !props.ctx.pluginSaving) {
    props.ctx.showPluginModal = false
  }
}

onMounted(() => { window.addEventListener?.('keydown', handleEscapeKey) })
onBeforeUnmount(() => { window.removeEventListener?.('keydown', handleEscapeKey) })
</script>

<template>
  <div
    v-if="ctx.showPluginModal"
    class="fixed inset-0 z-[100] flex items-center justify-center p-4 bg-black/60 backdrop-blur-xs"
    @click.self="!ctx.pluginSaving && (ctx.showPluginModal = false)"
  >
    <fieldset :disabled="ctx.pluginSaving"
      ref="dialogRef"
      role="dialog"
      aria-modal="true"
      tabindex="-1"
      class="v2-panel w-full max-w-2xl max-h-[90dvh] overflow-y-auto overscroll-contain p-5 sm:p-6 space-y-5 shadow-2xl border border-[var(--v2-border-strong)] focus:outline-none"
    >
      <div class="flex items-center justify-between gap-3">
        <div>
          <h3 class="text-base font-bold flex items-center gap-2 text-[var(--v2-ink)]">
            <Sparkles class="text-[var(--v2-accent)]" :size="18" />
            <span>{{ $t('settings.plugins.modalTitle') }}</span>
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.plugins.modalDesc') }}</p>
        </div>
        <button type="button" @click="ctx.showPluginModal = false" :aria-label="$t('settings.plugins.cancel')" class="v2-btn v2-btn-ghost v2-btn-sm px-2">
          <X :size="16" />
        </button>
      </div>

      <div class="app-segmented w-full grid grid-cols-2">
        <button
          type="button"
          class="app-segmented-btn justify-center"
          :data-active="ctx.pluginModalTab === 'webhook'"
          @click="ctx.pluginModalTab = 'webhook'"
        >
          {{ $t('settings.plugins.tabWebhook') }}
        </button>
        <button
          type="button"
          class="app-segmented-btn justify-center"
          :data-active="ctx.pluginModalTab === 'json'"
          @click="ctx.pluginModalTab = 'json'"
        >
          {{ $t('settings.plugins.tabJson') }}
        </button>
      </div>

      <div v-if="ctx.pluginModalTab === 'webhook'" class="space-y-3.5">
        <div class="space-y-1">
          <label for="plugin-import-name" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.nameLabel') }}</label>
          <input id="plugin-import-name" v-model="ctx.pluginForm.name" type="text" :aria-label="$t('settings.plugins.nameLabel')" :placeholder="$t('settings.plugins.namePlaceholder')" class="v2-input text-xs" />
        </div>
        <div class="space-y-1">
          <label for="plugin-import-url" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.urlLabel') }}</label>
          <input id="plugin-import-url" v-model="ctx.pluginForm.url" type="url" :aria-label="$t('settings.plugins.urlLabel')" :placeholder="$t('settings.plugins.urlPlaceholder')" class="v2-input font-mono text-xs" />
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="space-y-1">
            <label for="plugin-import-secret" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.secretLabel') }}</label>
            <input id="plugin-import-secret" v-model="ctx.pluginForm.secret" type="password" :aria-label="$t('settings.plugins.secretLabel')" :placeholder="$t('settings.plugins.secretPlaceholder')" class="v2-input font-mono text-xs" />
          </div>
          <div class="space-y-1">
            <label for="plugin-import-desc" class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.descLabel') }}</label>
            <input id="plugin-import-desc" v-model="ctx.pluginForm.description" type="text" :aria-label="$t('settings.plugins.descLabel')" :placeholder="$t('settings.plugins.descPlaceholder')" class="v2-input text-xs" />
          </div>
        </div>
        <div class="space-y-1.5">
          <label class="block text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.eventsLabel') }}</label>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 v2-panel-muted p-3">
            <label v-for="ev in ctx.availablePluginEvents" :key="ev.id" class="flex items-center gap-2 cursor-pointer text-xs">
              <input type="checkbox" :value="ev.id" v-model="ctx.pluginForm.events" class="w-4 h-4 rounded border border-[var(--v2-border)] accent-[var(--v2-accent)] cursor-pointer" />
              <span>{{ $t('settings.plugins.events.' + ev.label) }} ({{ ev.id }})</span>
            </label>
          </div>
        </div>
      </div>

      <div v-else class="space-y-3">
        <div class="flex items-center justify-between gap-2">
          <label for="plugin-import-json" class="text-xs font-semibold text-[var(--v2-ink-muted)]">{{ $t('settings.plugins.jsonLabel') }}</label>
          <label class="v2-btn v2-btn-sm cursor-pointer">
            <Upload :size="12" />
            <span>{{ $t('settings.plugins.selectFile') }}</span>
            <input type="file" accept=".json,application/json" :aria-label="$t('settings.plugins.selectFile')" class="hidden" @change="ctx.handlePluginFileImport" />
          </label>
        </div>
        <textarea
          id="plugin-import-json"
          :disabled="ctx.pluginFileReading"
          v-model="ctx.pluginJsonText"
          rows="9"
          :aria-label="$t('settings.plugins.jsonLabel')"
          class="v2-input font-mono text-xs leading-relaxed"
          :placeholder="$t('settings.plugins.jsonPlaceholder')"
        ></textarea>
      </div>

      <p v-if="ctx.pluginJsonError" class="text-xs text-red-400 bg-red-500/10 border border-red-500/25 p-3 rounded-lg">{{ ctx.pluginJsonError }}</p>

      <div class="flex items-center justify-end gap-2 pt-2 border-t border-[var(--v2-border)]">
        <button type="button" @click="ctx.showPluginModal = false" class="v2-btn v2-btn-ghost">{{ $t('settings.plugins.cancel') }}</button>
        <button type="button" @click="ctx.submitPluginForm" :disabled="ctx.pluginSaving || ctx.pluginFileReading" class="v2-btn v2-btn-primary">
          <Loader2 v-if="ctx.pluginSaving" :size="13" class="animate-spin" />
          <span v-else>{{ $t('settings.plugins.confirmImport') }}</span>
        </button>
      </div>
    </fieldset>
  </div>
</template>
