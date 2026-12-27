import { ref } from 'vue'
import request from '../utils/request'

export interface ScheduleCoverItem {
  title: string
  source: string
  bangumi_id: string
  cover_url: string
}

export interface ScheduleCoverDay<T extends ScheduleCoverItem = ScheduleCoverItem> {
  items: T[]
}

export function useScheduleCovers<T extends ScheduleCoverItem = ScheduleCoverItem>() {
  const hdCoverMap = ref<Record<string, string>>({})
  const hdCoverTried = new Set<string>()

  function proxyImage(url: string | undefined): string {
    if (!url) return ''
    if (url.includes('api/proxy/image')) return url
    let target = url
    if (url.startsWith('//')) target = 'https:' + url
    return `/api/proxy/image?url=${encodeURIComponent(target)}`
  }

  function coverCacheKey(item: ScheduleCoverItem): string {
    return `${item.source || ''}|${item.bangumi_id || ''}|${item.title}`
  }

  function getItemCover(item: ScheduleCoverItem): string {
    const key = coverCacheKey(item)
    const url = hdCoverMap.value[key] || item.cover_url
    return proxyImage(url)
  }

  async function resolveHDCover(item: ScheduleCoverItem): Promise<string> {
    if (!item?.title) return ''
    const key = coverCacheKey(item)
    if (hdCoverTried.has(key)) return ''
    hdCoverTried.add(key)
    try {
      const params: Record<string, string> = { title: item.title }
      if (item.source === 'BGM.tv' && item.bangumi_id) {
        params.bgm_id = item.bangumi_id
      }
      const { data } = await request.get('/schedule/hd-cover', { params, timeout: 12000 })
      const cover = String(data?.cover_url || '').trim()
      if (cover) {
        hdCoverMap.value = { ...hdCoverMap.value, [key]: cover }
        return cover
      }
    } catch {
      hdCoverTried.delete(key)
    }
    return ''
  }

  async function handleCoverError(item: ScheduleCoverItem, e: Event) {
    const img = e.target as HTMLImageElement | null
    if (!img) return
    const key = coverCacheKey(item)
    if (!hdCoverTried.has(key)) {
      const fallback = await resolveHDCover(item)
      if (fallback) {
        img.style.opacity = '1'
        return
      }
    }
    img.style.opacity = '0'
  }

  async function hydrateMissingCovers(days: ScheduleCoverDay<T>[]) {
    const missing: T[] = []
    for (const day of days) {
      for (const item of day.items || []) {
        const key = coverCacheKey(item)
        if (!item.cover_url && !hdCoverMap.value[key] && !hdCoverTried.has(key)) {
          missing.push(item)
        }
      }
    }
    const concurrency = 4
    let idx = 0
    const workers = Array.from({ length: Math.min(concurrency, missing.length) }, async () => {
      while (idx < missing.length) {
        const current = missing[idx++]
        if (current) await resolveHDCover(current)
      }
    })
    await Promise.all(workers)
  }

  return {
    hdCoverMap,
    proxyImage,
    coverCacheKey,
    getItemCover,
    resolveHDCover,
    handleCoverError,
    hydrateMissingCovers,
  }
}
