import { describe, expect, test } from 'bun:test'
import {
  COMMENT_COLLAPSE_CHARS,
  COMMENT_COLLAPSE_LINES,
  COMMENT_PREVIEW_MAX,
  commentSummaryLine,
  shouldCollapseComment,
} from '../src/lib/commentCollapse'

describe('shouldCollapseComment', () => {
  const longLines = Array.from({ length: COMMENT_COLLAPSE_LINES + 1 }, (_, i) => `Line ${i + 1}`).join('\n')
  const longChars = 'a'.repeat(COMMENT_COLLAPSE_CHARS + 1)

  test('never collapses the newest comment regardless of size', () => {
    expect(shouldCollapseComment(longLines, 0)).toBe(false)
    expect(shouldCollapseComment(longChars, 0)).toBe(false)
  })

  test('keeps short older comments expanded and collapses long older ones', () => {
    expect(shouldCollapseComment('Looks good to me.', 1)).toBe(false)
    expect(shouldCollapseComment(longLines, 1)).toBe(true)
    expect(shouldCollapseComment(longChars, 2)).toBe(true)
  })
})

describe('commentSummaryLine', () => {
  test('extracts and cleans the first non-empty line', () => {
    expect(commentSummaryLine('\n\n**Done:** Updated `pageFrame.ts`\nSecond line')).toBe('Done: Updated pageFrame.ts')
    expect(commentSummaryLine('### Heading line\nBody')).toBe('Heading line')
  })

  test('truncates long first lines with an ellipsis', () => {
    const line = 'word '.repeat(40)
    const out = commentSummaryLine(line)
    expect(out.length).toBeLessThanOrEqual(COMMENT_PREVIEW_MAX)
    expect(out.endsWith('…')).toBe(true)
  })
})
