import { computed, ref, type Ref } from 'vue'
import request from '../utils/request'

export interface SubscriptionActionTarget {
  id: number
  enabled: boolean
  cover_url?: string
}

export interface SubscriptionItem extends SubscriptionActionTarget {
  title_cn: string
  title_en: string
  title_jp: string
  year: number
  season: number
  bangumi_id: string
  subgroup_name: string
  cover_url: string
  anime_type: string
  total_episodes: number
  current_episodes: number
  stalled_episodes: number
  completed: boolean
  created_at: string
  updated_at: string
  deleted_at?: string
}

export function proxySubscriptionImage(url: string | undefined): string {
  if (!url) return ''
  if (url.startsWith('/api/') || url.startsWith('data:') || url.includes('api/proxy/image')) return url
  let target = url
  if (url.startsWith('//')) target = 'https:' + url
  return `/api/proxy/image?url=${encodeURIComponent(target)}`
}

export interface CoverHealResult {
  checked: number
  healed: number
  failed: number
  remaining: number
  timed_out?: boolean
}

export interface CoverHealStatus {
  total_subscriptions: number
  missing_count: number
  mikan_count: number
  total_needs_heal: number
  degraded?: boolean
}

export interface UseSubscriptionsActionsOptions<T extends SubscriptionActionTarget> {
  subs: Ref<T[]>
  error: Ref<string>
  t: (key: string, params?: Record<string, unknown>) => string
  fetchSubscriptions: () => Promise<void>
  fetchDeletedSubscriptions: () => Promise<void>
}

export function needsCoverHealLocal(url: string | undefined): boolean {
  const u = (url || '').trim().toLowerCase()
  if (!u) return true
  return u.includes('mikanime.tv') || u.includes('mikanani.')
}

const FALLBACK_COVER_SVG =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='88' height='128' viewBox='0 0 88 128'%3E%3Crect x='28' y='52' width='32' height='24' rx='4' fill='none' stroke='%2371717a' stroke-width='2' stroke-opacity='0.7'/%3E%3Ccircle cx='38' cy='60' r='2.5' fill='%2371717a' fill-opacity='0.7'/%3E%3Cpath d='M30 73l10-9 8 7 4-4 6 6' fill='none' stroke='%2371717a' stroke-width='2' stroke-opacity='0.7' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E"

export function listCoverFailed(event: Event) {
  const img = event.currentTarget as HTMLImageElement
  if (!img || img.src.startsWith('data:')) return
  img.src = FALLBACK_COVER_SVG
}

export function useSubscriptionsActions<T extends SubscriptionActionTarget>({
  subs,
  error,
  t,
  fetchSubscriptions,
  fetchDeletedSubscriptions,
}: UseSubscriptionsActionsOptions<T>) {
  const mergingCollections = ref(false)
  const healingCovers = ref(false)
  const coverHealResult = ref<CoverHealResult | null>(null)
  const coverHealStatus = ref<CoverHealStatus | null>(null)
  const coverHealStatusDegraded = ref(false)

  const missingCoverCount = computed(() => {
    if (coverHealStatus.value) return coverHealStatus.value.total_needs_heal
    return subs.value.filter(sub => needsCoverHealLocal(sub.cover_url)).length
  })

  async function fetchCoverHealStatus() {
    try {
      const { data } = await request.get<CoverHealStatus>('/subscriptions/heal-covers/status')
      if (data && typeof data.total_needs_heal === 'number') {
        coverHealStatusDegraded.value = false
        coverHealStatus.value = {
          total_subscriptions: Number(data.total_subscriptions ?? 0),
          missing_count: Number(data.missing_count ?? 0),
          mikan_count: Number(data.mikan_count ?? 0),
          total_needs_heal: Number(data.total_needs_heal ?? 0),
          degraded: false,
        }
      }
    } catch {
      coverHealStatusDegraded.value = true
      let missing = 0
      let mikan = 0
      for (const sub of subs.value) {
        const u = (sub.cover_url || '').trim().toLowerCase()
        if (!u) missing++
        else if (u.includes('mikanime.tv') || u.includes('mikanani.')) mikan++
      }
      coverHealStatus.value = {
        total_subscriptions: subs.value.length,
        missing_count: missing,
        mikan_count: mikan,
        total_needs_heal: missing + mikan,
        degraded: true,
      }
    }
  }

  async function restoreSubscription(ids: number[]) {
    if (ids.length === 0) return
    try {
      await request.post('/subscriptions/batch-restore', { ids })
      window.showToast(t('subs.recycle.restoreSuccess', { count: ids.length }), 'success')
      await Promise.all([fetchSubscriptions(), fetchDeletedSubscriptions()])
    } catch (e: any) {
      window.showToast(e.response?.data?.error || t('subs.error.op'), 'error')
    }
  }

  async function toggleEnabled(sub: T) {
    try {
      await request.put(`/subscriptions/${sub.id}`, { enabled: !sub.enabled })
      sub.enabled = !sub.enabled
    } catch (e: any) {
      error.value = e.response?.data?.error || t('subs.error.op')
      window.showToast(error.value, 'error')
    }
  }

  async function triggerSupplement(sub: any) {
    try {
      await request.post(`/subscriptions/${sub.id}/trigger-supplement`)
      window.showToast(t('subs.supplementTriggered'))
    } catch (e: any) {
      error.value = e.response?.data?.error || t('subs.error.supplement')
      window.showToast(error.value, 'error')
    }
  }

  async function triggerSupplementAll() {
    try {
      const { data } = await request.post('/subscriptions/supplement-all')
      window.showToast(data.message || t('subs.supplementAllTriggered'), 'success')
    } catch (e: any) {
      error.value = e.response?.data?.error || t('subs.error.supplementAll')
      window.showToast(error.value, 'error')
    }
  }

  async function triggerHealCovers() {
    if (healingCovers.value) return
    healingCovers.value = true
    coverHealResult.value = null
    try {
      const { data } = await request.post('/subscriptions/heal-covers')
      const checked = Number(data?.checked ?? 0)
      const healed = Number(data?.healed ?? 0)
      const failed = Number(data?.failed ?? 0)
      const remaining = Number(data?.remaining ?? 0)
      const timedOut = data?.timed_out === true
      coverHealResult.value = timedOut
        ? { checked, healed, failed, remaining, timed_out: true }
        : { checked, healed, failed, remaining }
      const timedOutSuffix = timedOut ? t('subs.healCovers.timedOutWarning') : ''
      if (healed > 0 && failed > 0) {
        window.showToast(t('subs.healCovers.partial', { checked, healed, failed, remaining }) + timedOutSuffix, 'info')
      } else if (healed > 0) {
        window.showToast(t('subs.healCovers.done', { checked, healed, remaining }) + timedOutSuffix, timedOut ? 'info' : 'success')
      } else if (failed > 0) {
        window.showToast(t('subs.healCovers.allFailed', { checked, healed, failed, remaining }) + timedOutSuffix, 'error')
      } else {
        window.showToast(t('subs.healCovers.noChanges', { checked, remaining }) + timedOutSuffix, 'info')
      }
      if (healed > 0) await fetchSubscriptions()
      await fetchCoverHealStatus()
    } catch (e: any) {
      window.showToast(e.response?.data?.error || t('subs.healCovers.error'), 'error')
    } finally {
      healingCovers.value = false
    }
  }

  async function triggerMergeCollections() {
    mergingCollections.value = true
    try {
      const { data } = await request.post('/subscriptions/merge-collections', { apply: true })
      const count = data?.data?.total_applied ?? 0
      if (count > 0) {
        window.showToast(t('subs.mergeCollectionsSuccess', { count }), 'success')
        await fetchSubscriptions()
      } else {
        window.showToast(data?.message || t('subs.mergeCollectionsNoChanges'), 'info')
      }
    } catch (e: any) {
      window.showToast(e.response?.data?.error || t('subs.error.op'), 'error')
    } finally {
      mergingCollections.value = false
    }
  }

  return {
    mergingCollections,
    healingCovers,
    coverHealResult,
    coverHealStatus,
    coverHealStatusDegraded,
    missingCoverCount,
    needsCoverHealLocal,
    fetchCoverHealStatus,
    toggleEnabled,
    restoreSubscription,
    triggerSupplement,
    triggerSupplementAll,
    triggerHealCovers,
    triggerMergeCollections,
    listCoverFailed,
  }
}
