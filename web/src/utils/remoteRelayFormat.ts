export interface RelayTaskProgressLike {
  state: string
  total_bytes: number
  transferred_bytes: number
  remote_progress: number
}

export const ACTIVE_RELAY_STATES = new Set([
  'detected_slow',
  'dispatched_remote',
  'remote_downloading',
  'transferring',
  'verifying',
])

export function isActiveTask(state: string): boolean {
  return ACTIVE_RELAY_STATES.has(state)
}

export function canRetryTask(state: string): boolean {
  return state === 'failed' || state === 'cancelled'
}

export function stateBadgeClass(state: string): string {
  switch (state) {
    case 'completed':
      return 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30'
    case 'failed':
      return 'bg-red-500/15 text-red-400 border-red-500/30'
    case 'cancelled':
      return 'bg-slate-500/15 text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
    case 'transferring':
    case 'verifying':
      return 'bg-sky-500/15 text-sky-400 border-sky-500/30'
    default:
      return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
  }
}

export function formatBytes(bytes: number): string {
  const n = Number(bytes || 0)
  if (n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let idx = 0
  let v = n
  while (v >= 1024 && idx < units.length - 1) {
    v /= 1024
    idx++
  }
  return `${v.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

export function formatSpeed(bps: number): string {
  const n = Number(bps || 0)
  if (n <= 0) return '0 B/s'
  return `${formatBytes(n)}/s`
}

export function formatTime(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString()
}

export function transferPercent(task: RelayTaskProgressLike): number {
  if (task.state === 'completed') return 100
  if (task.total_bytes > 0 && task.transferred_bytes > 0) {
    return Math.min(100, Math.round((task.transferred_bytes / task.total_bytes) * 100))
  }
  if (task.remote_progress > 0) {
    return Math.min(100, Math.round(task.remote_progress * 100))
  }
  return 0
}
