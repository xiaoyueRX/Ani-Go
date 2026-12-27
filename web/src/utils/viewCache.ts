// 视图级 SWR (Stale-While-Revalidate) 本地缓存工具：
// 按当前登录会话隔离，避免切换页面或重新打开时重复展示全屏骨架屏，
// 并配合后端 ETag / If-None-Match (304 Not Modified) 实现增量检测。

export interface CachedEntry<T> {
  data: T
  etag?: string
  updatedAt: number
}

const STORAGE_PREFIX = 'anigo_vcache:'
const memoryCache = new Map<string, CachedEntry<any>>()

function sessionScope(): string {
  try {
    const token = typeof localStorage !== 'undefined' ? localStorage.getItem('token') : ''
    if (!token) return 'guest'
    // 仅取轻量指纹作为命名空间隔离，绝不落盘原始令牌
    let h = 2166136261
    for (let i = 0; i < token.length; i++) {
      h ^= token.charCodeAt(i)
      h = Math.imul(h, 16777619)
    }
    return 'u_' + (h >>> 0).toString(36)
  } catch {
    return 'guest'
  }
}

function fullKey(key: string): string {
  return `${STORAGE_PREFIX}${sessionScope()}:${key}`
}

export function getViewCache<T>(key: string, maxAgeMs = 24 * 60 * 60 * 1000): CachedEntry<T> | null {
  if (typeof sessionStorage === 'undefined') return null
  const fk = fullKey(key)
  const now = Date.now()

  const mem = memoryCache.get(fk)
  if (mem) {
    if (now - mem.updatedAt <= maxAgeMs) return mem as CachedEntry<T>
    memoryCache.delete(fk)
  }

  try {
    const raw = sessionStorage.getItem(fk)
    if (!raw) return null
    const parsed = JSON.parse(raw) as CachedEntry<T>
    if (!parsed || typeof parsed.updatedAt !== 'number' || now - parsed.updatedAt > maxAgeMs) {
      sessionStorage.removeItem(fk)
      return null
    }
    memoryCache.set(fk, parsed)
    return parsed
  } catch {
    return null
  }
}

export function setViewCache<T>(key: string, data: T, etag?: string): void {
  if (typeof sessionStorage === 'undefined') return
  const fk = fullKey(key)
  const entry: CachedEntry<T> = {
    data,
    etag: etag ? String(etag).trim() : undefined,
    updatedAt: Date.now(),
  }
  memoryCache.set(fk, entry)
  try {
    sessionStorage.setItem(fk, JSON.stringify(entry))
  } catch {
    // 存储配额满或无痕环境时静默降级到内存缓存
  }
}

export function extractETag(headers: any): string | undefined {
  if (!headers) return undefined
  const val = typeof headers.get === 'function' ? headers.get('etag') : (headers.etag ?? headers.ETag)
  return typeof val === 'string' && val.trim() ? val.trim() : undefined
}
