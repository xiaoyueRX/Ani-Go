<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Palette, Trash2 } from 'lucide-vue-next'
import request from '../../utils/request'
import { useTheme, THIRD_PARTY_THEME_TEMPLATE, type ThemePack } from '../../composables/useTheme'
import ThemePackCard from './ThemePackCard.vue'
import ThemeJsonImporter from './ThemeJsonImporter.vue'

const { t } = useI18n()
const {
  allThemes, activePack, activeStyle, activePackId, activeStyleId,
  selectTheme, importCustomTheme, removeCustomTheme, exportThemeJson, getServerSettingsPayload,
} = useTheme()

const jsonInput = ref('')
const importError = ref('')
const importSuccess = ref('')
const pendingRemovePack = ref<ThemePack | null>(null)

function handleThemePanelKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && pendingRemovePack.value) pendingRemovePack.value = null
}
onMounted(() => { window.addEventListener?.('keydown', handleThemePanelKeydown) })
onUnmounted(() => { window.removeEventListener?.('keydown', handleThemePanelKeydown) })

async function persistThemesToServer() {
  if (!localStorage.getItem('token')) return
  try {
    await request.put('/settings', { settings: getServerSettingsPayload() })
  } catch { /* ignore transient error */ }
}

function pickThemeStyle(packId: string, styleId: string) {
  selectTheme(packId, styleId)
  void persistThemesToServer()
  window.showToast?.(t('themePanel.appliedToast', { pack: activePack.value.name, style: activeStyle.value.name }), 'success')
}

function previewColorsFor(pack: ThemePack) {
  return pack.id === activePackId.value ? activeStyle.value.colors : pack.styles[0].colors
}

function fillTemplateJson() {
  importError.value = ''
  importSuccess.value = ''
  jsonInput.value = JSON.stringify(THIRD_PARTY_THEME_TEMPLATE, null, 2)
}

function handleImportJson(autoApply = true) {
  importError.value = ''
  importSuccess.value = ''
  const trimmed = jsonInput.value.trim()
  if (!trimmed) {
    importError.value = t('themePanel.emptyJsonError')
    return
  }
  const result = importCustomTheme(trimmed)
  if (!result.ok) {
    importError.value = result.error
    return
  }
  if (autoApply) selectTheme(result.pack.id, result.pack.styles[0].id)
  void persistThemesToServer()
  importSuccess.value = t('themePanel.importSuccess', { name: result.pack.name, count: result.pack.styles.length })
  window.showToast?.(importSuccess.value, 'success')
}

function onUploadFile(file: File) {
  const reader = new FileReader()
  reader.onload = () => {
    jsonInput.value = String(reader.result || '')
    handleImportJson(true)
  }
  reader.onerror = () => { importError.value = t('themePanel.readFileError') }
  reader.readAsText(file, 'utf-8')
}

function handleExport(pack: ThemePack) {
  const text = exportThemeJson(pack.id)
  if (!text) return
  const blob = new Blob([text], { type: 'application/json;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `anigo-theme-${pack.id}.json`
  a.click()
  URL.revokeObjectURL(url)
  window.showToast?.(t('themePanel.exportSuccess', { file: `anigo-theme-${pack.id}.json` }), 'success')
}

function handleRemove(pack: ThemePack) { pendingRemovePack.value = pack }
function cancelRemove() { pendingRemovePack.value = null }
function confirmRemove() {
  const pack = pendingRemovePack.value
  if (!pack) return
  removeCustomTheme(pack.id)
  void persistThemesToServer()
  window.showToast?.(t('themePanel.removedToast', { name: pack.name }), 'info')
  pendingRemovePack.value = null
}
</script>

<template>
  <div class="space-y-5">
    <div class="v2-panel p-5 sm:p-6 space-y-5">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-b border-[var(--v2-border)] pb-4">
        <div>
          <h3 class="text-sm font-bold flex items-center gap-2 text-[var(--v2-ink)]">
            <Palette :size="16" class="text-[var(--v2-accent)]" />
            <span>{{ t('themePanel.title') }}</span>
          </h3>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ t('themePanel.subtitle') }}</p>
        </div>
        <div class="v2-pill text-xs font-medium">
          <span>{{ t('themePanel.activeLabel') }}</span>
          <strong class="text-[var(--v2-accent)]">{{ activePack.name }}</strong>
          <span>/</span>
          <span>{{ activeStyle.name }}</span>
        </div>
      </div>

      <div class="grid gap-4">
        <ThemePackCard
          v-for="pack in allThemes"
          :key="pack.id"
          :pack="pack"
          :active-pack-id="activePackId"
          :active-style-id="activeStyleId"
          :active-style-colors="previewColorsFor(pack)"
          @select-style="pickThemeStyle"
          @export="handleExport"
          @remove="handleRemove"
        />
      </div>
    </div>

    <ThemeJsonImporter
      v-model="jsonInput"
      :import-error="importError"
      :import-success="importSuccess"
      @upload-file="onUploadFile"
      @fill-template="fillTemplateJson"
      @import-apply="handleImportJson(true)"
    />

    <div v-if="pendingRemovePack" class="fixed inset-0 z-[120] flex items-center justify-center p-4 bg-black/70 backdrop-blur-sm" @click.self="cancelRemove">
      <div class="v2-panel w-full max-w-md p-6 space-y-4 shadow-2xl border border-[var(--v2-border-strong)]">
        <div class="flex items-start gap-3">
          <div class="w-10 h-10 rounded-xl bg-red-500/15 text-red-400 flex items-center justify-center shrink-0">
            <AlertTriangle :size="18" />
          </div>
          <div class="space-y-1">
            <h4 class="text-sm font-bold text-[var(--v2-ink)]">{{ t('themePanel.removeConfirmTitle') }}</h4>
            <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">
              {{ t('themePanel.removeConfirmDesc', { name: pendingRemovePack.name }) }}
            </p>
          </div>
        </div>
        <div class="flex items-center justify-end gap-2 pt-2">
          <button type="button" class="v2-btn v2-btn-ghost v2-btn-sm" @click="cancelRemove">{{ t('themePanel.removeCancelBtn') }}</button>
          <button type="button" class="v2-btn v2-btn-sm bg-red-500/15 text-red-400 border-red-500/35 hover:bg-red-500/25" @click="confirmRemove">
            <Trash2 :size="13" />
            <span>{{ t('themePanel.removeConfirmBtn') }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
