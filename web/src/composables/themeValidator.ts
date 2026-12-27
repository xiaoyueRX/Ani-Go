import i18n from '../i18n'
import {
  BUILTIN_THEMES,
  buildDarkTokens,
  buildLightTokens,
  type ThemeBgPattern,
  type ThemeChrome,
  type ThemeColorStyle,
  type ThemeColorTokens,
  type ThemeName,
  type ThemeValidationResult,
} from './themePresets'

const BUILTIN_IDS = new Set(BUILTIN_THEMES.map(t => t.id))
const ID_RE = /^[a-z0-9][a-z0-9_-]{1,47}$/
const HEX_COLOR_RE = /^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/
const FUNC_COLOR_RE = /^(?:rgb|rgba|hsl|hsla|oklch)\(\s*[0-9a-zA-Z.%+\-\s,/]+\)$/
const UNIT_RE = /^\d+(?:\.\d+)?(?:px|rem)$/
const PATTERNS = new Set<ThemeBgPattern>(['glow', 'dots', 'grid', 'aurora', 'none'])

export function isSafeColor(val: unknown): val is string {
  if (typeof val !== 'string') return false
  const s = val.trim()
  if (!s || s.length > 80) return false
  if (/[;{}<>\\]|url\(|expression|var\(/i.test(s)) return false
  return HEX_COLOR_RE.test(s) || FUNC_COLOR_RE.test(s)
}

function isSafeUnit(val: unknown): val is string {
  if (typeof val !== 'string') return false
  return UNIT_RE.test(val.trim())
}

function cleanText(val: unknown, fallback: string, maxLen = 64): string {
  if (typeof val !== 'string') return fallback
  const trimmed = val.trim()
  return trimmed ? trimmed.slice(0, maxLen) : fallback
}

export function validateThemePack(raw: unknown): ThemeValidationResult {
  const t = i18n.global.t
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return { ok: false, error: t('themeStudio.errors.mustBeObject') }
  }
  const obj = raw as Record<string, unknown>
  if (obj.schema !== 'anigo-theme-v1') {
    return { ok: false, error: t('themeStudio.errors.unsupportedSchema') }
  }
  if (typeof obj.id !== 'string' || !ID_RE.test(obj.id)) {
    return { ok: false, error: t('themeStudio.errors.invalidPackId') }
  }
  if (BUILTIN_IDS.has(obj.id)) {
    return { ok: false, error: t('themeStudio.errors.conflictBuiltinId', { id: obj.id }) }
  }
  if (typeof obj.name !== 'string' || !obj.name.trim()) {
    return { ok: false, error: t('themeStudio.errors.missingName') }
  }

  const rawChrome = (obj.chrome && typeof obj.chrome === 'object' && !Array.isArray(obj.chrome))
    ? (obj.chrome as Record<string, unknown>)
    : {}
  const defChrome = BUILTIN_THEMES[0].chrome
  const bgPattern = typeof rawChrome.bgPattern === 'string' && PATTERNS.has(rawChrome.bgPattern as ThemeBgPattern)
    ? (rawChrome.bgPattern as ThemeBgPattern)
    : defChrome.bgPattern

  const chrome: ThemeChrome = {
    radiusPanel: isSafeUnit(rawChrome.radiusPanel) ? rawChrome.radiusPanel.trim() : defChrome.radiusPanel,
    radiusMuted: isSafeUnit(rawChrome.radiusMuted) ? rawChrome.radiusMuted.trim() : defChrome.radiusMuted,
    radiusBtn: isSafeUnit(rawChrome.radiusBtn) ? rawChrome.radiusBtn.trim() : defChrome.radiusBtn,
    radiusBtnSm: isSafeUnit(rawChrome.radiusBtnSm) ? rawChrome.radiusBtnSm.trim() : defChrome.radiusBtnSm,
    radiusInput: isSafeUnit(rawChrome.radiusInput) ? rawChrome.radiusInput.trim() : defChrome.radiusInput,
    dockRadius: isSafeUnit(rawChrome.dockRadius) ? rawChrome.dockRadius.trim() : defChrome.dockRadius,
    blur: isSafeUnit(rawChrome.blur) ? rawChrome.blur.trim() : defChrome.blur,
    bgPattern,
  }

  if (!Array.isArray(obj.styles) || obj.styles.length === 0) {
    return { ok: false, error: t('themeStudio.errors.stylesRequired') }
  }
  if (obj.styles.length > 12) {
    return { ok: false, error: t('themeStudio.errors.stylesMaxLimit') }
  }

  const seenStyleIds = new Set<string>()
  const normalizedStyles: ThemeColorStyle[] = []
  for (let i = 0; i < obj.styles.length; i++) {
    const item = obj.styles[i]
    if (!item || typeof item !== 'object' || Array.isArray(item)) {
      return { ok: false, error: t('themeStudio.errors.invalidStyleFormat', { index: i + 1 }) }
    }
    const st = item as Record<string, unknown>
    if (typeof st.id !== 'string' || !ID_RE.test(st.id)) {
      return { ok: false, error: t('themeStudio.errors.invalidStyleId', { index: i + 1, id: String(st.id || '') }) }
    }
    if (seenStyleIds.has(st.id)) {
      return { ok: false, error: t('themeStudio.errors.duplicateStyleId', { id: st.id }) }
    }
    seenStyleIds.add(st.id)

    if (typeof st.name !== 'string' || !st.name.trim()) {
      return { ok: false, error: t('themeStudio.errors.missingStyleName', { id: st.id }) }
    }
    const mode: ThemeName = st.mode === 'anigo-light' ? 'anigo-light' : 'anigo-dark'
    if (!st.colors || typeof st.colors !== 'object' || Array.isArray(st.colors)) {
      return { ok: false, error: t('themeStudio.errors.missingStyleColors', { name: String(st.name) }) }
    }
    const c = st.colors as Record<string, unknown>
    for (const reqKey of ['bg', 'surface', 'ink', 'accent'] as const) {
      if (!isSafeColor(c[reqKey])) {
        return { ok: false, error: t('themeStudio.errors.invalidColorValue', { name: String(st.name), key: reqKey }) }
      }
    }

    const opt = (k: keyof ThemeColorTokens) => (isSafeColor(c[k]) ? String(c[k]).trim() : undefined)
    const builder = mode === 'anigo-light' ? buildLightTokens : buildDarkTokens
    const colors = builder({
      bg: String(c.bg).trim(),
      surface: String(c.surface).trim(),
      ink: String(c.ink).trim(),
      accent: String(c.accent).trim(),
      surface2: opt('surface2'),
      surface3: opt('surface3'),
      inkMuted: opt('inkMuted'),
      inkSubtle: opt('inkSubtle'),
      accentHover: opt('accentHover'),
      accentInk: opt('accentInk'),
      emerald: opt('emerald'),
      info: opt('info'),
      success: opt('success'),
      warning: opt('warning'),
      error: opt('error'),
      border: opt('border'),
      borderStrong: opt('borderStrong'),
      dockBg: opt('dockBg'),
      glow: opt('glow'),
    })

    normalizedStyles.push({
      id: st.id,
      name: cleanText(st.name, st.id, 40),
      mode,
      colors,
    })
  }

  return {
    ok: true,
    pack: {
      schema: 'anigo-theme-v1',
      id: obj.id,
      name: cleanText(obj.name, obj.id, 48),
      description: cleanText(obj.description, t('themeStudio.defaultThirdPartyDesc'), 140),
      author: cleanText(obj.author, 'Community', 48),
      version: cleanText(obj.version, '1.0.0', 24),
      builtin: false,
      chrome,
      styles: normalizedStyles,
    },
  }
}
