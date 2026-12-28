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
