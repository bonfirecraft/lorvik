export const COMMENT_COLLAPSE_LINES = 6
export const COMMENT_COLLAPSE_CHARS = 360
export const COMMENT_PREVIEW_MAX = 120

/** Returns true for older comments long enough to collapse to a one-line preview by default. */
export function shouldCollapseComment(body: string, index: number): boolean {
  if (index <= 0) return false
  if (body.length > COMMENT_COLLAPSE_CHARS) return true
  const nonEmptyLines = body.split(/\r?\n/).filter((line) => line.trim() !== '').length
  return nonEmptyLines > COMMENT_COLLAPSE_LINES
}

/** First readable line of a comment, stripped of leading Markdown punctuation and capped for previews. */
export function commentSummaryLine(body: string): string {
  const first =
    body
      .split(/\r?\n/)
      .map((line) => line.trim())
      .find((line) => line !== '') ?? ''
  const cleaned = first
    .replace(/^(?:#{1,6}\s+|>\s*|[-*+]\s+|\d+\.\s+)/, '')
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\s+/g, ' ')
    .trim()
  if (cleaned.length <= COMMENT_PREVIEW_MAX) return cleaned
  return cleaned.slice(0, COMMENT_PREVIEW_MAX - 1).trimEnd() + '…'
}
