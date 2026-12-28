export type PipelineStatus = 'downloading' | 'pending_import' | 'imported' | 'unlinked'
export type DownloadSortKey = 'active' | 'speed' | 'progress' | 'size'

export interface DownloadTask {
  hash: string
  name: string
  save_path: string
  status: string
  display_status: string
  can_pause: boolean
  can_resume: boolean
  complete: boolean
  progress: number
  speed_down: number
  speed_up?: number
  size: number
  done: number
  uploaded?: number
  ratio?: number
  seeding_time?: number
  subscription_id?: number
  anime_title?: string
  cover_url?: string
  episode_number?: number
  release_group?: string
  resolution?: string
  pipeline_status?: PipelineStatus | string
}

export interface DownloadAnimeGroup {
  key: string
  subscriptionId: number | null
  animeTitle: string
  coverUrl: string
  isUnlinked: boolean
  tasks: DownloadTask[]
  totalSize: number
  totalSpeedDown: number
  totalSpeedUp: number
  activeCount: number
  errorCount: number
  importedCount: number
  pendingImportCount: number
  defaultExpanded: boolean
}

export function formatSize(bytes: number): string {
  if (!bytes || !Number.isFinite(bytes) || bytes <= 0) return '0 B'
  if (bytes > 1e9) return (bytes / 1e9).toFixed(2) + ' GB'
  if (bytes > 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  return (bytes / 1e3).toFixed(0) + ' KB'
}

export function formatSpeed(bytesPerSec: number): string {
  if (!bytesPerSec || !Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return '0 B/s'
  if (bytesPerSec > 1e6) return (bytesPerSec / 1e6).toFixed(1) + ' MB/s'
  return (bytesPerSec / 1e3).toFixed(0) + ' KB/s'
}

export function formatDuration(seconds?: number): string {
  if (!seconds || !Number.isFinite(seconds) || seconds <= 0) return '0s'
  const total = Math.floor(seconds)
  const d = Math.floor(total / 86400)
  const h = Math.floor((total % 86400) / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  if (d > 0) return `${d}d ${h}h`
  if (h > 0) return `${h}h ${m}m`
  if (m > 0) return `${m}m ${s}s`
  return `${s}s`
}

export function calcPercent(task: Pick<DownloadTask, 'complete' | 'progress' | 'size' | 'done'>): number {
  if (task.complete) return 100
  const fraction = Number.isFinite(task.progress)
    ? task.progress
    : (task.size > 0 ? task.done / task.size : 0)
  return Math.min(99, Math.max(0, Math.round(fraction * 100)))
}

export function formatEpisodeLabel(ep?: number): string {
  if (ep === undefined || ep === null || !Number.isFinite(ep) || ep <= 0) return ''
  if (Number.isInteger(ep)) return `EP${String(ep).padStart(2, '0')}`
  return `EP${ep}`
}

export function formatHumanTaskTitle(task: Pick<DownloadTask, 'name' | 'episode_number' | 'release_group' | 'resolution'>): string {
  const parts: string[] = []
  const ep = formatEpisodeLabel(task.episode_number)
  if (ep) parts.push(ep)
  if (task.release_group && task.release_group.trim()) parts.push(task.release_group.trim())
  if (task.resolution && task.resolution.trim()) parts.push(task.resolution.trim())
  return parts.length > 0 ? parts.join(' · ') : task.name
}

export function formatEta(task: Pick<DownloadTask, 'complete' | 'speed_down' | 'size' | 'done'>): string {
  if (task.complete || !task.speed_down || task.speed_down <= 0) return ''
  const remain = (task.size || 0) - (task.done || 0)
  if (!Number.isFinite(remain) || remain <= 0) return ''
  return formatDuration(remain / task.speed_down)
}

export function proxyCoverUrl(url?: string): string {
  const trimmed = (url || '').trim()
  if (!trimmed) return ''
  if (trimmed.startsWith('/api/') || trimmed.startsWith('data:image/') || trimmed.includes('api/proxy/image')) {
    return trimmed
  }
  const target = trimmed.startsWith('//') ? 'https:' + trimmed : trimmed
  return `/api/proxy/image?url=${encodeURIComponent(target)}`
}

export function taskActivityPriority(task: DownloadTask): number {
  if (task.display_status === 'error') return 5
  if (task.display_status === 'downloading') return 4
  if (task.display_status === 'checking' || task.display_status === 'queued') return 3
  if (task.pipeline_status === 'pending_import') return 2
  if (task.display_status === 'paused') return 1
  return 0
}

export function sortDownloadTasks(tasks: DownloadTask[], sortBy: DownloadSortKey): DownloadTask[] {
  const list = [...tasks]
  list.sort((a, b) => {
    if (sortBy === 'speed') {
      const diff = (b.speed_down || 0) - (a.speed_down || 0)
      if (diff !== 0) return diff
      return (b.speed_up || 0) - (a.speed_up || 0)
    }
    if (sortBy === 'progress') {
      const diff = calcPercent(b) - calcPercent(a)
      if (diff !== 0) return diff
    }
    if (sortBy === 'size') {
      const diff = (b.size || 0) - (a.size || 0)
      if (diff !== 0) return diff
    }
    const prioDiff = taskActivityPriority(b) - taskActivityPriority(a)
    if (prioDiff !== 0) return prioDiff
    const speedDiff = (b.speed_down || 0) - (a.speed_down || 0)
    if (speedDiff !== 0) return speedDiff
    return (b.episode_number || 0) - (a.episode_number || 0)
  })
  return list
}

export function groupDownloadsByAnime(tasks: DownloadTask[], sortBy: DownloadSortKey): DownloadAnimeGroup[] {
  const map = new Map<string, DownloadAnimeGroup>()
  for (const task of tasks) {
    const subId = task.subscription_id && task.subscription_id > 0 ? task.subscription_id : null
    const title = (task.anime_title || '').trim()
    const isUnlinked = !subId && !title
    const key = subId ? `sub:${subId}` : (title ? `title:${title}` : 'unlinked')

    let group = map.get(key)
    if (!group) {
      group = {
        key,
        subscriptionId: subId,
        animeTitle: title,
        coverUrl: (task.cover_url || '').trim(),
        isUnlinked,
        tasks: [],
        totalSize: 0,
        totalSpeedDown: 0,
        totalSpeedUp: 0,
        activeCount: 0,
        errorCount: 0,
        importedCount: 0,
        pendingImportCount: 0,
        defaultExpanded: false,
      }
      map.set(key, group)
    }
    if (!group.coverUrl && task.cover_url) group.coverUrl = task.cover_url.trim()
    group.tasks.push(task)
    group.totalSize += task.size || 0
    group.totalSpeedDown += task.speed_down || 0
    group.totalSpeedUp += task.speed_up || 0
    if (task.display_status === 'error') group.errorCount++
    if (task.display_status === 'downloading' || task.display_status === 'checking' || task.display_status === 'queued') {
      group.activeCount++
    }
    if (task.pipeline_status === 'imported') group.importedCount++
    if (task.pipeline_status === 'pending_import') group.pendingImportCount++
  }

  const groups = Array.from(map.values()).map(g => {
    g.tasks = sortDownloadTasks(g.tasks, sortBy)
    const pureSeedingImported = !g.isUnlinked && g.activeCount === 0 && g.errorCount === 0 && g.pendingImportCount === 0 && g.importedCount === g.tasks.length && g.tasks.every(t => t.complete)
    g.defaultExpanded = !pureSeedingImported
    return g
  })

  groups.sort((a, b) => {
    if (a.isUnlinked !== b.isUnlinked) return a.isUnlinked ? 1 : -1
    const aHot = a.errorCount > 0 || a.activeCount > 0 ? 1 : 0
    const bHot = b.errorCount > 0 || b.activeCount > 0 ? 1 : 0
    if (aHot !== bHot) return bHot - aHot
    if (sortBy === 'speed') {
      const diff = b.totalSpeedDown - a.totalSpeedDown
      if (diff !== 0) return diff
    } else if (sortBy === 'size') {
      const diff = b.totalSize - a.totalSize
      if (diff !== 0) return diff
    } else if (sortBy === 'progress') {
      const avg = (g: DownloadAnimeGroup) => g.tasks.reduce((acc, t) => acc + calcPercent(t), 0) / Math.max(1, g.tasks.length)
      const diff = avg(b) - avg(a)
      if (diff !== 0) return diff
    }
    if (b.errorCount !== a.errorCount) return b.errorCount - a.errorCount
    if (b.activeCount !== a.activeCount) return b.activeCount - a.activeCount
    if (b.pendingImportCount !== a.pendingImportCount) return b.pendingImportCount - a.pendingImportCount
    return a.animeTitle.localeCompare(b.animeTitle)
  })
  return groups
}
