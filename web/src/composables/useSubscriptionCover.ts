import { computed, ref, watch } from 'vue'

export interface SubscriptionCoverTarget {
  id: number
  title_cn: string
  title_en: string
  title_jp: string
  cover_url: string
}

const FALLBACK_COVER_SVG =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='300' height='450' viewBox='0 0 300 450'%3E%3Crect x='118' y='198' width='64' height='48' rx='8' fill='none' stroke='%2371717a' stroke-width='4' stroke-opacity='0.7'/%3E%3Ccircle cx='138' cy='214' r='5' fill='%2371717a' fill-opacity='0.7'/%3E%3Cpath d='M122 240l20-18 16 14 8-8 12 12' fill='none' stroke='%2371717a' stroke-width='4' stroke-opacity='0.7' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E"

export function proxySubscriptionImage(url: string | undefined): string {
  if (!url) return ''
  if (url.includes('api/proxy/image')) return url

  let target = url
  if (url.startsWith('//')) {
    target = 'https:' + url
  }

  const origin = typeof window !== 'undefined' && window.location?.origin ? window.location.origin : ''
  return `${origin}/api/proxy/image?url=${encodeURIComponent(target)}`
}

export function useSubscriptionCover(getSub: () => SubscriptionCoverTarget) {
  const fallbackCoverUrl = ref('')
  const fallbackTried = ref(false)
  const isImageLoaded = ref(false)

  const coverSrc = computed(() => proxySubscriptionImage(fallbackCoverUrl.value || getSub().cover_url))

  async function resolveFallbackCover(): Promise<boolean> {
    if (fallbackTried.value || typeof fetch === 'undefined') return false
    const sub = getSub()
    const title = (sub.title_cn || sub.title_jp || sub.title_en || '').trim()
    if (!title) return false
    fallbackTried.value = true
    try {
      const resp = await fetch(`/api/schedule/hd-cover?title=${encodeURIComponent(title)}`, {
        credentials: 'same-origin',
      })
      if (!resp.ok) return false
      const data = await resp.json()
      if (data?.cover_url && data.cover_url !== sub.cover_url) {
        fallbackCoverUrl.value = data.cover_url
        return true
      }
    } catch {
      // ignore fallback network errors
    }
    return false
  }

  watch(() => getSub().id, () => {
    fallbackCoverUrl.value = ''
    fallbackTried.value = false
  })

  watch(() => getSub().cover_url, (val) => {
    if (!val && !fallbackTried.value) {
      void resolveFallbackCover()
    }
  }, { immediate: true })

  watch(coverSrc, () => {
    isImageLoaded.value = false
  })

  // Stale images removed by v-if may still emit load or error events.
  function coverLoaded(event: Event) {
    if ((event.currentTarget as HTMLImageElement).isConnected) {
      isImageLoaded.value = true
    }
  }

  function coverFailed(event: Event) {
    const target = event.currentTarget as HTMLImageElement
    if (!target.isConnected || target.src.startsWith('data:')) return
    target.src = FALLBACK_COVER_SVG
    if (!fallbackTried.value && typeof window !== 'undefined' && window.location?.origin) {
      void resolveFallbackCover()
    }
  }

  return {
    coverSrc,
    isImageLoaded,
    coverLoaded,
    coverFailed,
  }
}
