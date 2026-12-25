import type { ExternalLink, GitInfo } from './types'

export function shortSha(sha?: string): string {
  if (!sha) return ''
  return sha.length > 8 ? sha.slice(0, 8) : sha
}

export function commitRange(git?: GitInfo): string {
  if (!git) return ''
  const base = shortSha(git.base_commit)
  const head = shortSha(git.head_commit)
  if (base && head) return `${base}..${head}`
  return head || base
}

export function diffSummary(git?: GitInfo): string {
  if (!git) return ''
  const parts: string[] = []
  if (git.commit_count) parts.push(`${git.commit_count} commit${git.commit_count === 1 ? '' : 's'}`)
  if (git.additions || git.deletions) parts.push(`+${git.additions ?? 0} -${git.deletions ?? 0}`)
  if (git.files_touched?.length) parts.push(`${git.files_touched.length} file${git.files_touched.length === 1 ? '' : 's'}`)
  return parts.join(' · ')
}

export function linkLabel(l: ExternalLink): string {
  if (l.label) return l.label
  switch (l.kind) {
    case 'review':
      return 'Review'
    case 'commit':
      return 'Commit'
    case 'ci':
      return 'CI'
    case 'preview':
      return 'Preview'
    default:
      return 'Link'
  }
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`
  return `${(n / (1024 * 1024)).toFixed(1)} MiB`
}
