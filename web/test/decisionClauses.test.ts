import { describe, expect, test } from 'bun:test'
import { extractDecisionClauses, formatFlaggedFeedback, shortRejectionNote } from '../src/lib/decisionClauses'

describe('extractDecisionClauses', () => {
  test('extracts numbered items only from ## Decision and skips fenced code blocks', () => {
    const body = `## Context

1. Context item must be ignored.

## Decision

\`\`\`md
1. Inside fence must be ignored.
\`\`\`

1. Recheck **threat intel** after the final lock
   without locking imports.
2. Mark reopened alerts as \`missed\` until [triaged](https://example.com).

## Consequences

1. Consequence item must be ignored.
`
    expect(extractDecisionClauses(body)).toEqual([
      { id: 1, text: 'Recheck threat intel after the final lock without locking imports.' },
      { id: 2, text: 'Mark reopened alerts as missed until triaged.' },
    ])
  })

  test('falls back to data-lorvik-clause elements on HTML page and strips buttons and numbers', () => {
    const html = `
      <div class="lvk-clauses">
        <div class="lvk-clause" data-lorvik-clause="1">
          <span class="lvk-clause-num">1.</span>
          <span class="lvk-clause-body">Return <code>QUERY_TIMEOUT</code> &amp; log outcome</span>
          <button type="button" data-lorvik-flag="1">Flag</button>
        </div>
        <div class="lvk-clause" data-lorvik-clause="3">
          <span class="lvk-clause-body">Probe ClickHouse with SELECT 1</span>
          <button type="button" data-lorvik-flag="3">Flag</button>
        </div>
      </div>
    `
    expect(extractDecisionClauses('Short summary without numbered list', html)).toEqual([
      { id: 1, text: 'Return QUERY_TIMEOUT & log outcome' },
      { id: 3, text: 'Probe ClickHouse with SELECT 1' },
    ])
  })

  test('falls back to first <ol> items when no data-lorvik-clause attribute is present', () => {
    const html = `
      <section>
        <ol>
          <li>First <strong>clause</strong></li>
          <li>Second clause &#39;quoted&#39;</li>
        </ol>
        <ol>
          <li>Ignored second list</li>
        </ol>
      </section>
    `
    expect(extractDecisionClauses('', html)).toEqual([
      { id: 1, text: 'First clause' },
      { id: 2, text: "Second clause 'quoted'" },
    ])
  })

  test('returns empty array when neither Markdown nor HTML has clauses', () => {
    expect(extractDecisionClauses('Just a paragraph.', '<p>No list here.</p>')).toEqual([])
  })
})

describe('formatFlaggedFeedback', () => {
  test('formats sorted unique flagged clauses with reasons and fallback', () => {
    const out = formatFlaggedFeedback([3, 1, 3], { 1: '  Fail closed when stale  ' })
    expect(out).toBe('Needs revision on:\n- Clause #1: Fail closed when stale\n- Clause #3: (flag reason not added)')
  })

  test('appends general note and returns empty when nothing is staged', () => {
    expect(formatFlaggedFeedback([], {}, '   ')).toBe('')
    expect(formatFlaggedFeedback([], {}, 'Need benchmark data.')).toBe('Need benchmark data.')
    expect(formatFlaggedFeedback([2], { 2: 'Too slow' }, 'Re-measure on staging.')).toBe(
      'Needs revision on:\n- Clause #2: Too slow\n\nRe-measure on staging.',
    )
  })
})

describe('shortRejectionNote', () => {
  test('builds concise single-line summary for TransitionCard.note', () => {
    expect(shortRejectionNote([4, 1])).toBe('Needs revision on clause #1, #4')
    expect(shortRejectionNote([], '\n  First line here\nSecond line')).toBe('First line here')
    expect(shortRejectionNote([], 'x'.repeat(200)).length).toBe(160)
    expect(shortRejectionNote([], '')).toBe('')
  })
})
