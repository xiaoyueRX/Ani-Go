import { ref } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Search, FolderCheck, Sparkles } from 'lucide-vue-next'
import request from '../utils/request'
import { loginDestination } from '../utils/loginRedirect'
import { setAppLocale } from '../i18n'
import { useAuth } from './useAuth'

export const loginHighlights = [
  { icon: Search, titleKey: 'loginP6.h1Title', descKey: 'loginP6.h1Desc' },
  { icon: FolderCheck, titleKey: 'loginP6.h2Title', descKey: 'loginP6.h2Desc' },
  { icon: Sparkles, titleKey: 'loginP6.h3Title', descKey: 'loginP6.h3Desc' },
]

export function useLoginForm() {
  const router = useRouter()
  const route = useRoute()
  const { t, locale } = useI18n()
  const { setToken } = useAuth()

  const username = ref(localStorage.getItem('remembered_username') || '')
  const password = ref('')
  const remember = ref(!!username.value)
  const error = ref('')
  const loading = ref(false)

  function toggleLanguage() {
    void setAppLocale(locale.value === 'zh' ? 'en' : 'zh')
  }

  async function handleLogin() {
    if (loading.value) return
    if (!username.value || !password.value) {
      error.value = t('login.errorEmpty')
      return
    }
    loading.value = true
    error.value = ''
    try {
      const { data } = await request.post('/login', {
        username: username.value,
        password: password.value,
      })
      if (!data?.token) {
        error.value = t('login.errorFailed')
        return
      }
      setToken(data.token)
      if (remember.value) {
        localStorage.setItem('remembered_username', username.value)
      } else {
        localStorage.removeItem('remembered_username')
      }
      await router.replace(loginDestination(router, route.query.redirect))
    } catch (e: any) {
      error.value = e.response?.data?.error || t('login.errorFailed')
    } finally {
      loading.value = false
    }
  }

  return {
    locale,
    username,
    password,
    remember,
    error,
    loading,
    highlights: loginHighlights,
    toggleLanguage,
    handleLogin,
  }
}
