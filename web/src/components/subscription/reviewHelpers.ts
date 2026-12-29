import type { ReviewRow } from './SubscriptionReviewRowCard.vue'

export interface ReviewRelease {
  title: string
  source: string
  bangumi_id?: string
  cover_url?: string
}

export interface ParsedRelease {
  title: string
  season: number
  catalog_season?: number
  episode: number
  subgroup: string
  resolution: string
  is_batch: boolean
  is_special: boolean
}

export function reviewRowKey(row: ReviewRow): string {
  const item = row.items[0]
  if (item?.bangumi_id) return JSON.stringify(['source', item.source, item.bangumi_id])
  return JSON.stringify(['title', row.title.trim().toLowerCase(), row.season])
}

export function buildReviewRow(index: number, item: ReviewRelease, parsed: ParsedRelease | null): ReviewRow {
  const candidate = typeof parsed?.title === 'string' ? parsed.title.trim() : ''
  const recognized = Boolean(parsed && (parsed.episode > 0 || parsed.is_batch || parsed.is_special) && candidate !== item.title.trim())
  const season = item.bangumi_id ? parsed?.catalog_season : parsed?.season
  return {
    id: index,
    items: [item],
    title: item.bangumi_id ? item.title : recognized ? candidate : '',
    season: typeof season === 'number' && Number.isSafeInteger(season) && season > 0 ? season : item.bangumi_id ? '' : 1,
    subgroup: !item.bangumi_id && typeof parsed?.subgroup === 'string' ? parsed.subgroup : '',
    resolution: !item.bangumi_id && typeof parsed?.resolution === 'string' ? parsed.resolution : '',
    rss: '',
    error: '',
  }
}

export function buildSubscriptionPayload(row: ReviewRow) {
  const item = row.items[0]!
  return {
    title_cn: row.title.trim(),
    season: row.season === '' ? undefined : row.season,
    bangumi_id: item.source === 'Mikan' ? undefined : item.bangumi_id || undefined,
    mikan_id: item.source === 'Mikan' ? item.bangumi_id || undefined : undefined,
    cover_url: item.cover_url || undefined,
    rss_url: row.rss.trim() || undefined,
    subgroup_name: row.subgroup.trim() || undefined,
    filter_json: JSON.stringify({ resolution: row.resolution.trim() || undefined }),
  }
}
