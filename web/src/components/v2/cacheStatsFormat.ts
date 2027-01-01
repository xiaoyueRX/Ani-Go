export interface CacheLayerStats {
  hits: number
  misses: number
  not_modified: number
  errors: number
  stale_hits?: number
  hit_rate: number
  disk_bytes: number
  entry_count: number
  l1_hits?: number
  l1_misses?: number
  l1_hit_rate?: number
  db_hits?: number
  db_misses?: number
  db_hit_rate?: number
  mem_entries?: number
  db_entries?: number
}

export interface SourceHealthStats {
  animetosho_cooldown_active: boolean
  animetosho_cooldown_remaining_sec: number
  animetosho_cooldown_skipped: number
  acgrip_cooldown_active?: boolean
  acgrip_cooldown_remaining_sec?: number
  acgrip_cooldown_skipped?: number
  bgm_auth_cooldown_active?: boolean
  bgm_auth_cooldown_remaining_sec?: number
  bgm_auth_cooldown_skipped?: number
  qb_list_cooldown_active?: boolean
  qb_list_cooldown_remaining_sec?: number
  qb_list_cooldown_skipped?: number
  qb_session_rebuild_count?: number
}

export interface SystemCacheStatsResponse {
  image_proxy: CacheLayerStats
  schedule: CacheLayerStats
  parser: CacheLayerStats
  mikan_source?: CacheLayerStats
  source_health?: SourceHealthStats
  uptime_seconds?: number
  disk_total_bytes: number
  updated_at: string
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let idx = 0
  let val = bytes
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
}

export function formatUptime(seconds?: number): string {
  if (typeof seconds !== 'number' || !Number.isFinite(seconds) || seconds < 0) return ''
  const total = Math.floor(seconds)
  const days = Math.floor(total / 86400)
  const hours = Math.floor((total % 86400) / 3600)
  const mins = Math.floor((total % 3600) / 60)
  const secs = total % 60
  if (days > 0) return `${days}d ${hours}h ${mins}m`
  if (hours > 0) return `${hours}h ${mins}m`
  if (mins > 0) return `${mins}m ${secs}s`
  return `${secs}s`
}

export function isLowHitRate(layer: CacheLayerStats): boolean {
  return layer.hits + layer.misses >= 20 && layer.hit_rate < 35
}

export function progressBarClass(layer: CacheLayerStats): string {
  if (isLowHitRate(layer)) return 'bg-red-500/80'
  if (layer.hit_rate >= 70) return 'bg-emerald-500'
  if (layer.hit_rate >= 35) return 'bg-amber-500'
  return 'bg-[var(--v2-accent)]'
}
