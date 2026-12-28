import { onUnmounted, ref, watch, type Ref } from 'vue'
import request from '../utils/request'
import { parseRuleState, serializeRuleState, dedupeTags } from '../utils/subscriptionRules'

export interface RSSPreviewItem {
  title: string
  parsed_title?: string
  season?: number
  episode?: number
  subgroup?: string
  resolution?: string
  is_batch?: boolean
  is_special?: boolean
  pub_date?: string
  size?: string
}

export interface RSSPreviewResponse {
  success: boolean
  feed?: { title?: string; url?: string }
  total?: number
  items?: RSSPreviewItem[]
}

export interface OrganizePreviewResult {
  final_path?: string
  template?: string
}

export interface SubscriptionFormPreviewRefs {
  titleCN: Ref<string>
  season: Ref<number>
  animeType: Ref<string>
  subgroupName: Ref<string>
  rssUrl: Ref<string>
  filterJson: Ref<string>
  excludedKeywords: Ref<string>
  allowedSubgroups: Ref<string>
  t: (key: string) => string
}

export function isValidHttpUrl(raw: string): boolean {
  const s = raw.trim()
  if (!s) return true
  try {
    const u = new URL(s)
    return (u.protocol === 'http:' || u.protocol === 'https:') && !!u.host
  } catch {
    return false
  }
}

export function useSubscriptionFormPreviews(refs: SubscriptionFormPreviewRefs) {
  const {
    titleCN,
    season,
    animeType,
    subgroupName,
    rssUrl,
    filterJson,
    excludedKeywords,
    allowedSubgroups,
    t,
  } = refs

  const rssSubgroups = ref<string[]>([])
  const rssPreviewing = ref(false)
  const rssPreviewError = ref('')
  const rssPreview = ref<RSSPreviewResponse | null>(null)

  const organizePreview = ref<OrganizePreviewResult | null>(null)
  const organizePreviewLoading = ref(false)

  let organizeTimer: ReturnType<typeof setTimeout> | null = null
  let organizeController: AbortController | null = null
  let rssController: AbortController | null = null

  async function handlePreviewRSS() {
    const target = rssUrl.value.trim()
    if (!target) {
      rssPreviewError.value = t('form.rss.emptyUrl')
      return
    }
    if (!isValidHttpUrl(target)) {
      rssPreviewError.value = t('form.rss.invalidUrl')
      return
    }

    rssController?.abort()
    rssController = new AbortController()
    rssPreviewing.value = true
    rssPreviewError.value = ''
    rssPreview.value = null

    try {
      const { data } = await request.post<RSSPreviewResponse>(
        '/rss/preview',
        { url: target },
        { timeout: 18000, signal: rssController.signal },
      )
      rssPreview.value = data
      const items = Array.isArray(data.items) ? data.items : []
      const parsedGroups = dedupeTags(items.map(i => i.subgroup || '').filter(Boolean))
      rssSubgroups.value = parsedGroups

      const firstTitle =
        items.find(i => i.parsed_title?.trim())?.parsed_title?.trim() ||
        data.feed?.title?.trim() ||
        ''
      if (!titleCN.value.trim() && firstTitle) {
        titleCN.value = firstTitle
      }
      const validSeasons = items
        .map(i => i.season)
        .filter((s): s is number => typeof s === 'number' && s >= 1)
      if (validSeasons.length > 0 && season.value === 1) {
        season.value = validSeasons[0]
      }
      if (!subgroupName.value.trim() && parsedGroups.length === 1) {
        subgroupName.value = parsedGroups[0]
      }
      const resolutions = dedupeTags(items.map(i => i.resolution || '').filter(Boolean))
      const currentState = parseRuleState(filterJson.value, excludedKeywords.value, allowedSubgroups.value)
      if (!currentState.resolution && resolutions.length === 1) {
        currentState.resolution = resolutions[0]
        const out = serializeRuleState(currentState)
        filterJson.value = out.filter_json
      }
    } catch (e: any) {
      if (e?.name === 'CanceledError' || e?.code === 'ERR_CANCELED') return
      rssPreviewError.value = e?.response?.data?.error || t('form.rss.previewFailed')
    } finally {
      rssPreviewing.value = false
    }
  }

  async function fetchOrganizePreview() {
    const title = titleCN.value.trim()
    if (!title) {
      organizePreview.value = null
      return
    }
    organizeController?.abort()
    organizeController = new AbortController()
    organizePreviewLoading.value = true
    const rule = parseRuleState(filterJson.value, excludedKeywords.value, allowedSubgroups.value)
    const group = subgroupName.value.trim() || rule.allowedSubgroups[0] || 'SubGroup'
    const resTag = rule.resolution || '1080p'
    const epSeason = Number.isFinite(season.value) && season.value >= 0 ? Math.floor(season.value) : 1
    const sampleFile = `[${group}] ${title} - 01 [${resTag}].mkv`

    try {
      const { data } = await request.post<{ code?: number; data?: OrganizePreviewResult }>(
        '/organize/preview',
        {
          file_path: sampleFile,
          anime: { title_cn: title, season: epSeason, type: animeType.value || 'TV' },
          episode: { season: epSeason, number: 1, group_name: group },
        },
        { signal: organizeController.signal },
      )
      if (data?.data?.final_path) {
        organizePreview.value = {
          final_path: data.data.final_path,
          template: data.data.template,
        }
      } else {
        organizePreview.value = null
      }
    } catch {
      organizePreview.value = null
    } finally {
      organizePreviewLoading.value = false
    }
  }

  function scheduleOrganizePreview() {
    if (organizeTimer) clearTimeout(organizeTimer)
    if (!titleCN.value.trim()) {
      organizePreview.value = null
      return
    }
    organizeTimer = setTimeout(() => {
      void fetchOrganizePreview()
    }, 450)
  }

  function cleanupPreviews() {
    if (organizeTimer) {
      clearTimeout(organizeTimer)
      organizeTimer = null
    }
    organizeController?.abort()
    organizeController = null
    rssController?.abort()
    rssController = null
  }

  watch([titleCN, season, animeType, subgroupName, filterJson], scheduleOrganizePreview)
  onUnmounted(cleanupPreviews)

  return {
    rssSubgroups,
    rssPreviewing,
    rssPreviewError,
    rssPreview,
    organizePreview,
    organizePreviewLoading,
    handlePreviewRSS,
    scheduleOrganizePreview,
    cleanupPreviews,
  }
}
