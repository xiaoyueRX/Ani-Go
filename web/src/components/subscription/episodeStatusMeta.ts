import {
  AlertTriangle,
  Check,
  Download,
  FileText,
  History,
  RefreshCw,
} from 'lucide-vue-next'

export interface AssignmentDraft {
  id: number
  sourceFile: string
  season: number | ''
  number: number | ''
}

export interface EpisodeStatusMeta {
  label: string
  icon: any
  cls: string
}

export function getEpisodeStatusCfg(t: (key: string) => string): Record<string, EpisodeStatusMeta> {
  return {
    pending: { label: t('detail.logs.status.pending'), icon: History, cls: 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]' },
    submitting: { label: t('detail.logs.status.submitting'), icon: Download, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
    retrying: { label: t('detail.logs.status.retrying'), icon: RefreshCw, cls: 'bg-amber-500/12 text-amber-400 border-amber-500/25' },
    downloaded: { label: t('detail.logs.status.downloaded'), icon: Check, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
    renaming: { label: t('detail.logs.status.organizing'), icon: FileText, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
    needs_review: { label: t('detail.logs.status.needsReview'), icon: AlertTriangle, cls: 'bg-amber-500/12 text-amber-400 border-amber-500/25' },
    downloading: { label: t('detail.logs.status.active'), icon: Download, cls: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/25' },
    completed: { label: t('detail.logs.status.finished'), icon: Check, cls: 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25' },
    organized: { label: t('detail.logs.status.organized'), icon: Check, cls: 'bg-emerald-500/12 text-emerald-400 border-emerald-500/25' },
    failed: { label: t('detail.logs.status.failed'), icon: AlertTriangle, cls: 'bg-red-500/12 text-red-400 border-red-500/25' },
  }
}

export function formatEpisodeSize(bytes: number): string {
  if (!bytes) return '-'
  if (bytes > 1e9) return (bytes / 1e9).toFixed(2) + ' GB'
  if (bytes > 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  return (bytes / 1e3).toFixed(0) + ' KB'
}
