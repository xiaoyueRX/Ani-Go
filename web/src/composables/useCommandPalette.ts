import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Calendar, LayoutGrid, Search, Download, Settings,
  Sun, Moon, Languages, Plus, Palette,
} from 'lucide-vue-next'
import { useTheme } from './useTheme'
import { setAppLocale } from '../i18n'

export function useCommandPalette(openGetter: () => boolean, onClose: () => void) {
  const router = useRouter()
  const { t, locale } = useI18n()
  const { isDark, toggleTheme } = useTheme()

  const keyword = ref('')

  watch(openGetter, (val) => {
    if (val) keyword.value = ''
  })

  function go(path: string) {
    router.push(path)
    onClose()
  }

  const actions = computed(() => {
    const q = keyword.value.trim().toLowerCase()
    const base = [
      { id: 'subscriptions', label: t('nav.subscriptions'), group: t('commandPalette.groupNav'), icon: LayoutGrid, run: () => go('/subscriptions') },
      { id: 'schedule', label: t('nav.schedule'), group: t('commandPalette.groupNav'), icon: Calendar, run: () => go('/schedule') },
      { id: 'search', label: t('nav.search'), group: t('commandPalette.groupNav'), icon: Search, run: () => go('/search') },
      { id: 'downloads', label: t('nav.downloads'), group: t('commandPalette.groupNav'), icon: Download, run: () => go('/downloads') },
      { id: 'settings', label: t('nav.settings'), group: t('commandPalette.groupNav'), icon: Settings, run: () => go('/settings') },
      { id: 'new-sub', label: t('commandPalette.newSub'), group: t('commandPalette.groupQuick'), icon: Plus, run: () => go('/subscriptions/new') },
      {
        id: 'theme-studio',
        label: t('commandPalette.themeStudio'),
        group: t('commandPalette.groupAppearance'),
        icon: Palette,
        run: () => {
          window.dispatchEvent?.(new CustomEvent('anigo-open-theme-studio'))
          onClose()
        },
      },
      {
        id: 'theme',
        label: isDark.value ? t('nav.themeLight') : t('nav.themeDark'),
        group: t('commandPalette.groupAppearance'),
        icon: isDark.value ? Sun : Moon,
        run: () => { toggleTheme(); onClose() },
      },
      {
        id: 'lang',
        label: t('commandPalette.switchLang'),
        group: t('commandPalette.groupAppearance'),
        icon: Languages,
        run: () => {
          const next = locale.value === 'zh' ? 'en' : 'zh'
          void setAppLocale(next)
          onClose()
        },
      },
    ]
    if (!q) return base
    return base.filter(item => item.label.toLowerCase().includes(q) || item.id.includes(q))
  })

  function submitSearch() {
    const q = keyword.value.trim()
    if (q) {
      router.push({ path: '/search', query: { q } })
      onClose()
      return
    }
    actions.value[0]?.run()
  }

  return {
    keyword,
    actions,
    submitSearch,
  }
}
