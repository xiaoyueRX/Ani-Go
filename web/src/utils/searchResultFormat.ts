export function proxyImage(url: string | undefined): string {
  if (!url) return ''
  if (url.startsWith('http') || url.startsWith('//')) {
    const target = url.startsWith('//') ? 'https:' + url : url
    return `/api/proxy/image?url=${encodeURIComponent(target)}`
  }
  return url
}

export function extractQualityTags(title: string, chineseLabel: string): string[] {
  const hits: string[] = []
  const patterns: [RegExp, string][] = [
    [/2160p|4K/i, '4K'],
    [/1080p/i, '1080P'],
    [/720p/i, '720P'],
    [/HEVC|x265|H\.265/i, 'HEVC'],
    [/简日|简繁|CHS|CHT/i, chineseLabel],
  ]
  for (const [re, label] of patterns) {
    if (re.test(title) && !hits.includes(label)) hits.push(label)
  }
  return hits.slice(0, 3)
}

export function formatSize(size: number): string {
  if (!size || size <= 0) return '0 B'
  const mb = size / 1024 / 1024
  return mb >= 1024 ? (mb / 1024).toFixed(2) + ' GB' : mb.toFixed(1) + ' MB'
}

export function sourceBadgeClass(source: string): string {
  const map: Record<string, string> = {
    Mikan: 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] border-[var(--v2-accent)]/30',
    Nyaa: 'bg-sky-500/12 text-sky-400 border-sky-500/30',
    'ACG.RIP': 'bg-emerald-500/12 text-emerald-400 border-emerald-500/30',
    AnimeTosho: 'bg-violet-500/12 text-violet-400 border-violet-500/30',
  }
  return map[source] || 'bg-[var(--v2-surface-2)] text-[var(--v2-ink-muted)] border-[var(--v2-border)]'
}
