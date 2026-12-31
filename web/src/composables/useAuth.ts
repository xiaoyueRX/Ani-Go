import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'

export type AuthStatus = 'unknown' | 'authenticated' | 'unauthenticated' | 'unavailable'

const isAuthenticated = ref(false)
const token = ref<string | null>(null)
const isLoading = ref(true)
const authStatus = ref<AuthStatus>('unknown')
const authError = ref('')

let initialization: { token: string | null; promise: Promise<void> } | null = null

function getToken(): string | null {
  token.value = localStorage.getItem('token')
  return token.value
}

function setToken(newToken: string | null) {
  token.value = newToken
  if (newToken) {
    localStorage.setItem('token', newToken)
    isAuthenticated.value = true
    authStatus.value = 'authenticated'
    authError.value = ''
  } else {
    localStorage.removeItem('token')
    localStorage.removeItem('username')
    isAuthenticated.value = false
    authStatus.value = 'unauthenticated'
  }
}

async function checkAuth(): Promise<boolean> {
  const t = getToken()
  if (!t) {
    isAuthenticated.value = false
    authStatus.value = 'unauthenticated'
    authError.value = ''
    isLoading.value = false
    return false
  }

  isLoading.value = true
  try {
    // 验证 token 有效性
    const response = await fetch('/api/me', {
      headers: {
        'Authorization': `Bearer ${t}`,
        'Content-Type': 'application/json'
      }
    })

    if (getToken() !== t) return false
    if (response.ok) {
      isAuthenticated.value = true
      authStatus.value = 'authenticated'
      authError.value = ''
      return true
    } else if (response.status === 401) {
      // 明确鉴权失败：清理失效 Token，要求重新登录
      setToken(null)
      authError.value = 'auth.sessionExpired'
      isLoading.value = false
      return false
    }
    // 非 401 错误（如 5xx）：标记服务暂不可用，保留 Token 供重试，避免进入含糊的半登录态
    isAuthenticated.value = false
    authStatus.value = 'unavailable'
    authError.value = response.status >= 500 ? 'auth.serviceUnavailable' : 'auth.verifyFailed'
    return false
  } catch {
    if (getToken() !== t) return false
    // 网络异常：明确标记为服务不可用，供用户重试校验或重新登录
    isAuthenticated.value = false
    authStatus.value = 'unavailable'
    authError.value = 'auth.networkUnavailable'
    return false
  } finally {
    if (getToken() === t) isLoading.value = false
  }
}

async function initAuth(): Promise<void> {
  const current = getToken()
  if (initialization?.token === current) return initialization.promise
  const active = { token: current, promise: checkAuth().then(() => {}) }
  initialization = active
  try {
    await active.promise
  } finally {
    if (initialization === active) initialization = null
  }
}

function logout(router?: ReturnType<typeof useRouter> | null) {
  setToken(null)
  authError.value = ''
  if (router && typeof router.push === 'function') {
    void router.push('/login')
    return
  }
  if (typeof window !== 'undefined' && window.location) {
    window.location.replace('/login')
  }
}

// 兜底模式：隐私模式/离线模式/token过期时仍可浏览公开数据
const isOfflineMode = computed(() => !isAuthenticated.value && !isLoading.value)

export function useAuth() {
  let router: ReturnType<typeof useRouter> | null = null
  try {
    router = useRouter()
  } catch {
    router = null
  }
  return {
    isAuthenticated: computed(() => isAuthenticated.value),
    isLoading: computed(() => isLoading.value),
    isOfflineMode,
    authStatus: computed(() => authStatus.value),
    authError: computed(() => authError.value),
    token: computed(() => token.value),
    initAuth,
    checkAuth,
    setToken,
    logout: () => logout(router),
    getToken
  }
}
