export function formatHours(h: number): string {
  if (!Number.isFinite(h) || h <= 0) return '—'
  if (h < 1) return `${Math.max(1, Math.round(h * 60))}m`
  if (h < 24) return `${h.toFixed(1)}h`
  return `${(h / 24).toFixed(1)}d`
}

export function formatPct(p: number): string {
  if (!Number.isFinite(p) || p <= 0) return '0%'
  return `${Math.round(p)}%`
}

export function segmentClass(state: string): string {
  switch (state) {
    case 'working':
      return 'bg-accent'
    case 'waiting':
      return 'bg-question'
    case 'verify':
      return 'bg-accent-2'
    case 'done':
      return 'bg-st-done'
    default:
      return 'bg-st-backlog'
  }
}
