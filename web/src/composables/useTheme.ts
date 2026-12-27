import { computed, ref } from 'vue'
import i18n from '../i18n'
import {
  BUILTIN_THEMES,
  CUSTOM_THEMES_STORAGE_KEY,
  DEFAULT_DARK_STYLE_ID,
  DEFAULT_LIGHT_STYLE_ID,
  DEFAULT_PACK_ID,
  THEME_PACK_STORAGE_KEY,
  THEME_STORAGE_KEY,
  THEME_STYLE_STORAGE_KEY,
  THEME_VARS_STORAGE_KEY,
  type ThemeBgPattern,
  type ThemeColorStyle,
  type ThemeColorTokens,
  type ThemeName,
  type ThemePack,
  type ThemeValidationResult,
} from './themePresets'
import { validateThemePack } from './themeValidator'

export * from './themePresets'
export * from './themeValidator'

export function normalizeTheme(raw: unknown): ThemeName {
  return raw === 'anigo-light' ? 'anigo-light' : 'anigo-dark'
}

export function readStoredTheme(): ThemeName {
  if (typeof localStorage === 'undefined') return 'anigo-dark'
  try {
    return normalizeTheme(localStorage.getItem(THEME_STORAGE_KEY))
  } catch {
    return 'anigo-dark'
  }
}

function readStoredCustomThemes(): ThemePack[] {
  if (typeof localStorage === 'undefined') return []
  try {
    const raw = localStorage.getItem(CUSTOM_THEMES_STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    const out: ThemePack[] = []
    for (const item of parsed) {
      const res = validateThemePack(item)
      if (res.ok) out.push(res.pack)
    }
    return out
  } catch {
    return []
  }
}

function saveStoredCustomThemes(list: ThemePack[]) {
  if (typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(CUSTOM_THEMES_STORAGE_KEY, JSON.stringify(list))
  } catch {}
}

function buildBackgroundStyles(pattern: ThemeBgPattern, colors: ThemeColorTokens) {
  const glowColor = colors.glow || colors.accent
  if (pattern === 'dots') {
    return {
      bgImage: `radial-gradient(color-mix(in srgb, ${colors.ink} 12%, transparent) 1px, transparent 1px)`,
      bgSize: '22px 22px',
      bgRepeat: 'repeat',
    }
  }
  if (pattern === 'grid') {
    return {
      bgImage: `linear-gradient(to right, color-mix(in srgb, ${colors.ink} 6%, transparent) 1px, transparent 1px), linear-gradient(to bottom, color-mix(in srgb, ${colors.ink} 6%, transparent) 1px, transparent 1px)`,
      bgSize: '32px 32px',
      bgRepeat: 'repeat',
    }
  }
  if (pattern === 'aurora') {
    return {
      bgImage: `radial-gradient(ellipse 65% 42% at 15% -5%, color-mix(in srgb, ${glowColor} 22%, transparent), transparent), radial-gradient(ellipse 55% 40% at 88% 8%, color-mix(in srgb, ${colors.emerald} 14%, transparent), transparent)`,
      bgSize: 'auto',
      bgRepeat: 'no-repeat',
    }
  }
  if (pattern === 'none') {
    return {
      bgImage: 'none',
      bgSize: 'auto',
      bgRepeat: 'no-repeat',
    }
  }
  return {
    bgImage: `radial-gradient(ellipse 70% 34% at 50% -10%, color-mix(in srgb, ${glowColor} 14%, transparent), transparent)`,
    bgSize: 'auto',
    bgRepeat: 'no-repeat',
  }
}

export function buildCssVarMap(pack: ThemePack, style: ThemeColorStyle): Record<string, string> {
  const c = style.colors
  const bg = buildBackgroundStyles(pack.chrome.bgPattern, c)
  const isLight = style.mode === 'anigo-light'
  return {
    '--v2-bg': c.bg,
    '--v2-surface': c.surface,
    '--v2-surface-2': c.surface2,
    '--v2-surface-3': c.surface3,
    '--v2-ink': c.ink,
    '--v2-ink-muted': c.inkMuted,
    '--v2-ink-subtle': c.inkSubtle,
    '--v2-accent': c.accent,
    '--v2-accent-hover': c.accentHover,
    '--v2-accent-ink': c.accentInk,
    '--v2-emerald': c.emerald,
    '--v2-info': c.info,
    '--v2-success': c.success,
    '--v2-warning': c.warning,
    '--v2-error': c.error,
    '--v2-neutral': isLight ? '#27272a' : '#232329',
    '--v2-neutral-ink': isLight ? '#f4f4f5' : '#e4e4e7',
    '--v2-border': c.border,
    '--v2-border-strong': c.borderStrong,
    '--v2-dock-bg': c.dockBg,
    '--v2-radius-panel': pack.chrome.radiusPanel,
    '--v2-radius-muted': pack.chrome.radiusMuted,
    '--v2-radius-btn': pack.chrome.radiusBtn,
    '--v2-radius-btn-sm': pack.chrome.radiusBtnSm,
    '--v2-radius-input': pack.chrome.radiusInput,
    '--v2-dock-radius': pack.chrome.dockRadius,
    '--v2-blur': pack.chrome.blur,
    '--v2-bg-image': bg.bgImage,
    '--v2-bg-size': bg.bgSize,
    '--v2-bg-repeat': bg.bgRepeat,
  }
}

function findPackAndStyle(packs: ThemePack[], packId?: string | null, styleId?: string | null): { pack: ThemePack; style: ThemeColorStyle } {
  const pack = packs.find(p => p.id === packId) || packs[0]
  const style = pack.styles.find(s => s.id === styleId) || pack.styles[0]
  return { pack, style }
}

const customThemesRef = ref<ThemePack[]>(readStoredCustomThemes())
const allThemesRef = computed<ThemePack[]>(() => [...BUILTIN_THEMES, ...customThemesRef.value])

function readInitialPackAndStyle(): { packId: string; styleId: string; mode: ThemeName } {
  if (typeof localStorage === 'undefined') {
    return { packId: DEFAULT_PACK_ID, styleId: DEFAULT_DARK_STYLE_ID, mode: 'anigo-dark' }
  }
  try {
    const rawPack = localStorage.getItem(THEME_PACK_STORAGE_KEY)
    const rawStyle = localStorage.getItem(THEME_STYLE_STORAGE_KEY)
    const rawMode = localStorage.getItem(THEME_STORAGE_KEY)
    if (!rawPack && !rawStyle) {
      const mode = normalizeTheme(rawMode)
      return {
        packId: DEFAULT_PACK_ID,
        styleId: mode === 'anigo-light' ? DEFAULT_LIGHT_STYLE_ID : DEFAULT_DARK_STYLE_ID,
        mode,
      }
    }
    const { pack, style } = findPackAndStyle(allThemesRef.value, rawPack, rawStyle)
    return { packId: pack.id, styleId: style.id, mode: style.mode }
  } catch {
    return { packId: DEFAULT_PACK_ID, styleId: DEFAULT_DARK_STYLE_ID, mode: 'anigo-dark' }
  }
}

const initialSelection = readInitialPackAndStyle()
const currentPackId = ref<string>(initialSelection.packId)
const currentStyleId = ref<string>(initialSelection.styleId)
const currentTheme = ref<ThemeName>(initialSelection.mode)

export function applyThemePack(pack: ThemePack, style: ThemeColorStyle) {
  const varMap = buildCssVarMap(pack, style)
  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root?.setAttribute('data-theme', style.mode)
    root?.setAttribute('data-theme-pack', pack.id)
    root?.setAttribute('data-theme-style', style.id)
    if (root && 'style' in root && root.style?.setProperty) {
      for (const [k, v] of Object.entries(varMap)) {
        root.style.setProperty(k, v)
      }
    }
    const meta = document.querySelector?.('meta[name="theme-color"]')
    if (meta) {
      meta.setAttribute('content', style.colors.bg)
    }
  }
  if (typeof localStorage !== 'undefined') {
    try {
      localStorage.setItem(THEME_STORAGE_KEY, style.mode)
      localStorage.setItem(THEME_PACK_STORAGE_KEY, pack.id)
      localStorage.setItem(THEME_STYLE_STORAGE_KEY, style.id)
      localStorage.setItem(THEME_VARS_STORAGE_KEY, JSON.stringify(varMap))
    } catch {
      // 忽略受限环境写入失败，保持内存主题状态
    }
  }
  if (typeof window !== 'undefined' && typeof CustomEvent !== 'undefined') {
    window.dispatchEvent?.(new CustomEvent('anigo-theme-changed', {
      detail: { mode: style.mode, packId: pack.id, styleId: style.id },
    }))
  }
}

export function applyTheme(next: ThemeName) {
  const { pack, style } = findPackAndStyle(
    allThemesRef.value,
    DEFAULT_PACK_ID,
    next === 'anigo-light' ? DEFAULT_LIGHT_STYLE_ID : DEFAULT_DARK_STYLE_ID,
  )
  currentPackId.value = pack.id
  currentStyleId.value = style.id
  currentTheme.value = style.mode
  applyThemePack(pack, style)
}

export function useTheme() {
  const activeSelection = computed(() => findPackAndStyle(allThemesRef.value, currentPackId.value, currentStyleId.value))
  const activePack = computed(() => activeSelection.value.pack)
  const activeStyle = computed(() => activeSelection.value.style)
  const isDark = computed(() => currentTheme.value === 'anigo-dark')

  function selectTheme(packId: string, styleId?: string) {
    const { pack, style } = findPackAndStyle(allThemesRef.value, packId, styleId)
    currentPackId.value = pack.id
    currentStyleId.value = style.id
    currentTheme.value = style.mode
    applyThemePack(pack, style)
    return { pack, style }
  }

  function selectStyle(styleId: string) {
    return selectTheme(currentPackId.value, styleId)
  }

  function setTheme(next: ThemeName) {
    const normalized = normalizeTheme(next)
    const pack = activePack.value
    const matching = pack.styles.find(s => s.mode === normalized)
    if (matching) {
      return selectTheme(pack.id, matching.id).style.mode
    }
    return selectTheme(
      DEFAULT_PACK_ID,
      normalized === 'anigo-light' ? DEFAULT_LIGHT_STYLE_ID : DEFAULT_DARK_STYLE_ID,
    ).style.mode
  }

  function syncTheme() {
    customThemesRef.value = readStoredCustomThemes()
    const restored = readInitialPackAndStyle()
    return selectTheme(restored.packId, restored.styleId).style.mode
  }

  function toggleTheme() {
    return setTheme(currentTheme.value === 'anigo-dark' ? 'anigo-light' : 'anigo-dark')
  }

  function importCustomTheme(rawInput: string | unknown): ThemeValidationResult {
    let parsed: unknown = rawInput
    if (typeof rawInput === 'string') {
      try {
        parsed = JSON.parse(rawInput)
      } catch {
        return { ok: false, error: i18n.global.t('themeStudio.errors.invalidJsonSyntax') }
      }
    }
    const validation = validateThemePack(parsed)
    if (!validation.ok) return validation

    const idx = customThemesRef.value.findIndex(t => t.id === validation.pack.id)
    const nextList = [...customThemesRef.value]
    if (idx >= 0) nextList[idx] = validation.pack
    else nextList.push(validation.pack)
    customThemesRef.value = nextList
    saveStoredCustomThemes(nextList)
    return validation
  }

  function removeCustomTheme(packId: string) {
    const nextList = customThemesRef.value.filter(t => t.id !== packId)
    customThemesRef.value = nextList
    saveStoredCustomThemes(nextList)
    if (currentPackId.value === packId) {
      selectTheme(DEFAULT_PACK_ID, DEFAULT_DARK_STYLE_ID)
    }
  }

  function exportThemeJson(packId: string): string {
    const found = allThemesRef.value.find(t => t.id === packId)
    if (!found) return ''
    const { builtin: _builtin, ...clean } = found
    return JSON.stringify(clean, null, 2)
  }

  function getServerSettingsPayload(): Record<string, string> {
    return {
      UI_THEME_PACK: currentPackId.value,
      UI_THEME_STYLE: currentStyleId.value,
      UI_CUSTOM_THEMES: JSON.stringify(customThemesRef.value.map(({ builtin: _b, ...rest }) => rest)),
    }
  }

  function hydrateFromServerSettings(settings: Record<string, string> | undefined | null) {
    if (!settings || typeof settings !== 'object') return
    if (typeof settings.UI_CUSTOM_THEMES === 'string' && settings.UI_CUSTOM_THEMES.trim()) {
      try {
        const parsed = JSON.parse(settings.UI_CUSTOM_THEMES)
        if (Array.isArray(parsed)) {
          const merged = new Map<string, ThemePack>()
          for (const existing of customThemesRef.value) merged.set(existing.id, existing)
          for (const raw of parsed) {
            const res = validateThemePack(raw)
            if (res.ok) merged.set(res.pack.id, res.pack)
          }
          customThemesRef.value = Array.from(merged.values())
          saveStoredCustomThemes(customThemesRef.value)
        }
      } catch {}
    }

    const srvPack = settings.UI_THEME_PACK?.trim()
    const srvStyle = settings.UI_THEME_STYLE?.trim()
    if (srvPack && allThemesRef.value.some(p => p.id === srvPack)) {
      selectTheme(srvPack, srvStyle)
    }
  }

  return {
    theme: currentTheme,
    isDark,
    setTheme,
    syncTheme,
    toggleTheme,
    allThemes: allThemesRef,
    builtinThemes: BUILTIN_THEMES,
    customThemes: customThemesRef,
    activePack,
    activeStyle,
    activePackId: currentPackId,
    activeStyleId: currentStyleId,
    selectTheme,
    selectStyle,
    importCustomTheme,
    removeCustomTheme,
    exportThemeJson,
    hydrateFromServerSettings,
    getServerSettingsPayload,
  }
}
