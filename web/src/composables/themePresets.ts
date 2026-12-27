export type ThemeName = 'anigo-dark' | 'anigo-light'
export type ThemeBgPattern = 'glow' | 'dots' | 'grid' | 'aurora' | 'none'

export interface ThemeChrome {
  radiusPanel: string
  radiusMuted: string
  radiusBtn: string
  radiusBtnSm: string
  radiusInput: string
  dockRadius: string
  blur: string
  bgPattern: ThemeBgPattern
}

export interface ThemeColorTokens {
  bg: string
  surface: string
  surface2: string
  surface3: string
  ink: string
  inkMuted: string
  inkSubtle: string
  accent: string
  accentHover: string
  accentInk: string
  emerald: string
  info: string
  success: string
  warning: string
  error: string
  border: string
  borderStrong: string
  dockBg: string
  glow?: string
}

export interface ThemeColorStyle {
  id: string
  name: string
  nameKey?: string
  mode: ThemeName
  colors: ThemeColorTokens
}

export interface ThemePack {
  schema: 'anigo-theme-v1'
  id: string
  name: string
  nameKey?: string
  description: string
  descKey?: string
  author: string
  version: string
  builtin?: boolean
  chrome: ThemeChrome
  styles: ThemeColorStyle[]
}

export type ThemeValidationResult =
  | { ok: true; pack: ThemePack }
  | { ok: false; error: string }

export const THEME_STORAGE_KEY = 'ani-go-theme'
export const THEME_PACK_STORAGE_KEY = 'ani-go-theme-pack'
export const THEME_STYLE_STORAGE_KEY = 'ani-go-theme-style'
export const CUSTOM_THEMES_STORAGE_KEY = 'ani-go-custom-themes'
export const THEME_VARS_STORAGE_KEY = 'ani-go-theme-vars'

export const DEFAULT_PACK_ID = 'cinema'
export const DEFAULT_DARK_STYLE_ID = 'obsidian-vermilion'
export const DEFAULT_LIGHT_STYLE_ID = 'warm-paper'

export const THEME_COLORS: Record<ThemeName, string> = {
  'anigo-dark': '#09090b',
  'anigo-light': '#f5f3ee',
}

export function buildDarkTokens(overrides: Partial<ThemeColorTokens> & Pick<ThemeColorTokens, 'bg' | 'surface' | 'ink' | 'accent'>): ThemeColorTokens {
  const { bg, surface, ink, accent } = overrides
  return {
    bg,
    surface,
    surface2: overrides.surface2 || `color-mix(in srgb, ${surface} 86%, ${ink})`,
    surface3: overrides.surface3 || `color-mix(in srgb, ${surface} 74%, ${ink})`,
    ink,
    inkMuted: overrides.inkMuted || '#a1a1aa',
    inkSubtle: overrides.inkSubtle || '#71717a',
    accent,
    accentHover: overrides.accentHover || `color-mix(in srgb, ${accent} 82%, #ffffff)`,
    accentInk: overrides.accentInk || '#ffffff',
    emerald: overrides.emerald || '#10b981',
    info: overrides.info || '#0ea5e9',
    success: overrides.success || '#22c55e',
    warning: overrides.warning || '#f59e0b',
    error: overrides.error || '#ef4444',
    border: overrides.border || 'rgba(255, 255, 255, 0.08)',
    borderStrong: overrides.borderStrong || 'rgba(255, 255, 255, 0.16)',
    dockBg: overrides.dockBg || `color-mix(in srgb, ${surface} 84%, transparent)`,
    glow: overrides.glow || accent,
  }
}

export function buildLightTokens(overrides: Partial<ThemeColorTokens> & Pick<ThemeColorTokens, 'bg' | 'surface' | 'ink' | 'accent'>): ThemeColorTokens {
  const { bg, surface, ink, accent } = overrides
  return {
    bg,
    surface,
    surface2: overrides.surface2 || `color-mix(in srgb, ${bg} 82%, ${surface})`,
    surface3: overrides.surface3 || `color-mix(in srgb, ${bg} 92%, ${ink})`,
    ink,
    inkMuted: overrides.inkMuted || '#52525b',
    inkSubtle: overrides.inkSubtle || '#71717a',
    accent,
    accentHover: overrides.accentHover || `color-mix(in srgb, ${accent} 85%, #000000)`,
    accentInk: overrides.accentInk || '#ffffff',
    emerald: overrides.emerald || '#059669',
    info: overrides.info || '#0284c7',
    success: overrides.success || '#16a34a',
    warning: overrides.warning || '#d97706',
    error: overrides.error || '#dc2626',
    border: overrides.border || 'rgba(20, 20, 23, 0.09)',
    borderStrong: overrides.borderStrong || 'rgba(20, 20, 23, 0.18)',
    dockBg: overrides.dockBg || `color-mix(in srgb, ${surface} 86%, transparent)`,
    glow: overrides.glow || accent,
  }
}

export const BUILTIN_THEMES: ThemePack[] = [
  {
    schema: 'anigo-theme-v1',
    id: 'cinema',
    name: 'Editorial Screening Room',
    nameKey: 'themeStudio.packs.cinemaName',
    description: 'High-contrast cinema poster shelf with floating pill dock and theater top-glow',
    descKey: 'themeStudio.packs.cinemaDesc',
    author: 'Ani-Go Official',
    version: '2.0.0',
    builtin: true,
    chrome: {
      radiusPanel: '0.875rem',
      radiusMuted: '0.75rem',
      radiusBtn: '0.625rem',
      radiusBtnSm: '0.5rem',
      radiusInput: '0.625rem',
      dockRadius: '9999px',
      blur: '20px',
      bgPattern: 'glow',
    },
    styles: [
      {
        id: 'obsidian-vermilion',
        name: 'Obsidian Vermilion',
        nameKey: 'themeStudio.styles.obsidianVermilion',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#09090b',
          surface: '#121215',
          surface2: '#18181c',
          surface3: '#222228',
          ink: '#f4f4f6',
          accent: '#ff5c28',
          accentHover: '#ff7448',
          dockBg: 'rgba(18, 18, 21, 0.84)',
        }),
      },
      {
        id: 'midnight-sakura',
        name: 'Midnight Sakura',
        nameKey: 'themeStudio.styles.midnightSakura',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#0c0a12',
          surface: '#151221',
          surface2: '#1d192d',
          surface3: '#27223b',
          ink: '#f5f2fa',
          accent: '#f472b6',
          accentHover: '#f9a8d4',
          emerald: '#34d399',
          glow: '#ec4899',
        }),
      },
      {
        id: 'abyss-cyan',
        name: 'Abyss Cyan',
        nameKey: 'themeStudio.styles.deepCyan',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#060d14',
          surface: '#0d1824',
          surface2: '#132232',
          surface3: '#1b2f45',
          ink: '#edf6fc',
          accent: '#22d3ee',
          accentHover: '#67e8f9',
          accentInk: '#06131c',
          glow: '#06b6d4',
        }),
      },
      {
        id: 'warm-paper',
        name: 'Warm Paper',
        nameKey: 'themeStudio.styles.warmPaper',
        mode: 'anigo-light',
        colors: buildLightTokens({
          bg: '#f5f3ee',
          surface: '#ffffff',
          surface2: '#eae6de',
          surface3: '#dfd9cd',
          ink: '#141417',
          accent: '#e04414',
          accentHover: '#c9380b',
          dockBg: 'rgba(255, 255, 255, 0.86)',
        }),
      },
    ],
  },
  {
    schema: 'anigo-theme-v1',
    id: 'studio-grid',
    name: 'Precision Console',
    nameKey: 'themeStudio.packs.studioGridName',
    description: 'Crisp angular geometry and micro-dot canvas built for NAS power-user dashboards',
    descKey: 'themeStudio.packs.studioGridDesc',
    author: 'Ani-Go Official',
    version: '2.0.0',
    builtin: true,
    chrome: {
      radiusPanel: '0.375rem',
      radiusMuted: '0.3125rem',
      radiusBtn: '0.3125rem',
      radiusBtnSm: '0.25rem',
      radiusInput: '0.3125rem',
      dockRadius: '0.5rem',
      blur: '8px',
      bgPattern: 'dots',
    },
    styles: [
      {
        id: 'carbon-amber',
        name: 'Carbon Amber',
        nameKey: 'themeStudio.styles.carbonAmber',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#0a0b0d',
          surface: '#131519',
          surface2: '#1a1d23',
          surface3: '#242932',
          ink: '#f1f3f5',
          accent: '#f59e0b',
          accentHover: '#fbbf24',
          accentInk: '#14110a',
        }),
      },
      {
        id: 'slate-indigo',
        name: 'Slate Indigo',
        nameKey: 'themeStudio.styles.slateIndigo',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#0b0f19',
          surface: '#131a2a',
          surface2: '#1a2338',
          surface3: '#24304c',
          ink: '#eef2ff',
          accent: '#6366f1',
          accentHover: '#818cf8',
        }),
      },
      {
        id: 'forest-matrix',
        name: 'Forest Emerald',
        nameKey: 'themeStudio.styles.forestEmerald',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#07100c',
          surface: '#0e1c16',
          surface2: '#15271f',
          surface3: '#1e352b',
          ink: '#ecfdf5',
          accent: '#10b981',
          accentHover: '#34d399',
          accentInk: '#051b12',
        }),
      },
      {
        id: 'blueprint-light',
        name: 'Blueprint Light',
        nameKey: 'themeStudio.styles.blueprintLight',
        mode: 'anigo-light',
        colors: buildLightTokens({
          bg: '#f1f5f9',
          surface: '#ffffff',
          surface2: '#e2e8f0',
          surface3: '#cbd5e1',
          ink: '#0f172a',
          accent: '#2563eb',
          accentHover: '#1d4ed8',
        }),
      },
    ],
  },
  {
    schema: 'anigo-theme-v1',
    id: 'acrylic-pop',
    name: 'Neon Acrylic',
    nameKey: 'themeStudio.packs.acrylicNeonName',
    description: 'Translucent frosted glass, generous rounded cards, and dual-tone aurora glow',
    descKey: 'themeStudio.packs.acrylicNeonDesc',
    author: 'Ani-Go Official',
    version: '2.0.0',
    builtin: true,
    chrome: {
      radiusPanel: '1.25rem',
      radiusMuted: '1rem',
      radiusBtn: '9999px',
      radiusBtnSm: '9999px',
      radiusInput: '0.875rem',
      dockRadius: '9999px',
      blur: '28px',
      bgPattern: 'aurora',
    },
    styles: [
      {
        id: 'violet-neon',
        name: 'Nebula Violet',
        nameKey: 'themeStudio.styles.nebulaViolet',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#0c0918',
          surface: '#161229',
          surface2: '#201b38',
          surface3: '#2b2449',
          ink: '#f5f3ff',
          accent: '#a855f7',
          accentHover: '#c084fc',
          emerald: '#2dd4bf',
          glow: '#9333ea',
        }),
      },
      {
        id: 'sunset-coral',
        name: 'Sunset Coral',
        nameKey: 'themeStudio.styles.sunsetCoral',
        mode: 'anigo-dark',
        colors: buildDarkTokens({
          bg: '#140c10',
          surface: '#21151b',
          surface2: '#2c1c24',
          surface3: '#3a252f',
          ink: '#fff1f2',
          accent: '#fb7185',
          accentHover: '#fda4af',
          accentInk: '#1d0b10',
          emerald: '#fbbf24',
          glow: '#f43f5e',
        }),
      },
      {
        id: 'matcha-mint',
        name: 'Matcha Mint',
        nameKey: 'themeStudio.styles.matchaMint',
        mode: 'anigo-light',
        colors: buildLightTokens({
          bg: '#eef6f1',
          surface: '#ffffff',
          surface2: '#dff0e6',
          surface3: '#cbe4d6',
          ink: '#0f2419',
          accent: '#0d9488',
          accentHover: '#0f766e',
          emerald: '#16a34a',
          glow: '#14b8a6',
        }),
      },
      {
        id: 'sakura-milk',
        name: 'Sakura Cream',
        nameKey: 'themeStudio.styles.sakuraCream',
        mode: 'anigo-light',
        colors: buildLightTokens({
          bg: '#fdf4f7',
          surface: '#ffffff',
          surface2: '#fbe8ef',
          surface3: '#f6d6e3',
          ink: '#2a121e',
          accent: '#ec4899',
          accentHover: '#db2777',
          emerald: '#10b981',
          glow: '#f472b6',
        }),
      },
    ],
  },
]

export const THIRD_PARTY_THEME_TEMPLATE: ThemePack = {
  schema: 'anigo-theme-v1',
  id: 'neo-tokyo-custom',
  name: 'Neo Tokyo Custom (Sample)',
  description: 'Sample 3rd-party theme pack with 3 color styles, custom radii, and grid canvas',
  author: 'Community Author',
  version: '1.0.0',
  chrome: {
    radiusPanel: '0.75rem',
    radiusMuted: '0.625rem',
    radiusBtn: '0.5rem',
    radiusBtnSm: '0.375rem',
    radiusInput: '0.5rem',
    dockRadius: '0.875rem',
    blur: '16px',
    bgPattern: 'grid',
  },
  styles: [
    {
      id: 'night-city-gold',
      name: 'Night City Gold',
      mode: 'anigo-dark',
      colors: buildDarkTokens({
        bg: '#090a0f',
        surface: '#12151f',
        surface2: '#191d2b',
        surface3: '#22283a',
        ink: '#f4f6fb',
        accent: '#eab308',
        accentHover: '#facc15',
        accentInk: '#141105',
        glow: '#eab308',
      }),
    },
    {
      id: 'neon-magenta',
      name: 'Neon Magenta',
      mode: 'anigo-dark',
      colors: buildDarkTokens({
        bg: '#0d0814',
        surface: '#181124',
        surface2: '#211832',
        surface3: '#2d2144',
        ink: '#faf5ff',
        accent: '#e879f9',
        accentHover: '#f0abfc',
        accentInk: '#1c0922',
        glow: '#d946ef',
      }),
    },
    {
      id: 'silver-daylight',
      name: 'Silver Daylight',
      mode: 'anigo-light',
      colors: buildLightTokens({
        bg: '#eff3f8',
        surface: '#ffffff',
        surface2: '#e1e8f0',
        surface3: '#cfd9e6',
        ink: '#101827',
        accent: '#0284c7',
        accentHover: '#0369a1',
        glow: '#38bdf8',
      }),
    },
  ],
}
