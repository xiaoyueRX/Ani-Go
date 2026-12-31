import axios from 'axios'

declare module 'axios' {
  interface AxiosRequestConfig {
    confirmedSession?: string | null
  }
}

const request = axios.create({
  baseURL: '/api',
  timeout: 60000
})

request.interceptors.request.use(config => {
  const token = localStorage.getItem('token')
  if (config.confirmedSession !== undefined && config.confirmedSession !== token) {
    throw new axios.CanceledError('The confirmation session changed.')
  }
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

let redirectingToLogin = false

function readAuthHeader(headers: any): string {
  if (!headers) return ''
  if (typeof headers.get === 'function') {
    const v = headers.get('Authorization') ?? headers.get('authorization')
    return typeof v === 'string' ? v : ''
  }
  const v = headers.Authorization ?? headers.authorization
  return typeof v === 'string' ? v : ''
}

request.interceptors.response.use(
  response => response,
  error => {
    if (error.response?.status === 401) {
      const current = localStorage.getItem('token')
      const reqAuth = readAuthHeader(error.config?.headers)
      if (!current || reqAuth === `Bearer ${current}`) {
        localStorage.removeItem('token')
        localStorage.removeItem('username')
        const { pathname, search, hash } = window.location
        if (pathname === '/login') {
          redirectingToLogin = false
        } else if (!redirectingToLogin) {
          redirectingToLogin = true
          window.location.replace('/login?redirect=' + encodeURIComponent(pathname + search + hash))
        }
      }
    }
    return Promise.reject(error)
  }
)

export default request
