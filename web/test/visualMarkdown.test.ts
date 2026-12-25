import { describe, expect, test } from 'bun:test'
import MarkdownIt from 'markdown-it'
import { installVisualMarkdown } from '../src/lib/visualMarkdown'

function makeMd(): MarkdownIt {
  const md = new MarkdownIt({ html: false, linkify: true, breaks: true })
  installVisualMarkdown(md)
  return md
}

describe('installVisualMarkdown', () => {
  test('renders Question options as a side-by-side grid, highlights recommendation, and keeps Recommendation outside the grid', () => {
    const md = makeMd()
    const src = [
      'Context: Picking database isolation.',
      '',
      '### A: Shared database',
      'Good: Low operational cost.',
      'Bad: Shared noisy neighbor risk.',
      '',
      '### B: Database per customer',
      'Good: Hard tenant isolation.',
      'Bad: Migration fan-out.',
      '',
      'Recommendation: B, because regulated tenants need hard isolation.',
    ].join('\n')

    const html = md.render(src)
    expect(html).toContain('<div class="md-options-grid">')
    expect(html).toContain('<section class="md-option-card">')
    expect(html).toContain('<section class="md-option-card md-option-recommended">')
    expect(html).toContain('<span class="md-option-key">A</span>')
    expect(html).toContain('<span class="md-option-key">B</span>')
    expect(html).toContain('<span class="md-pill md-pill-accent md-option-rec">Recommended</span>')
    expect(html).toContain('<span class="md-pill md-pill-good">Good</span>')
    expect(html).toContain('<span class="md-pill md-pill-bad">Bad</span>')
    expect(html).toContain('<p class="md-recommendation"><span class="md-pill md-pill-accent">Recommendation</span>')
    expect(html.indexOf('</div>')).toBeLessThan(html.indexOf('<p class="md-recommendation">'))
  })

  test('does not wrap a single ### A: heading into an option grid', () => {
    const md = makeMd()
    const html = md.render('### A: Only one section\n\nSome prose.')
    expect(html).not.toContain('md-options-grid')
    expect(html).not.toContain('md-option-card')
  })

  test('wraps Decision sections and highlights the Decision verdict card', () => {
    const md = makeMd()
    const src = ['## Context', '', 'Need row locks.', '', '## Decision', '', 'Use pgxpool.', '', '## Consequences', '', 'Postgres only.'].join('\n')
    const html = md.render(src)
    expect(html).toContain('<section class="md-section-card">')
    expect(html).toContain('<section class="md-section-card md-section-verdict">')
  })

  test('renders GitHub-style callouts in single-line and multi-line forms', () => {
    const md = makeMd()
    const single = md.render('> [!WARNING] Token expires in 1h.')
    expect(single).toContain('<div class="md-callout md-callout-warning" role="note">')
    expect(single).toContain('<div class="md-callout-title">Warning</div>')
    expect(single).toContain('Token expires in 1h.')

    const multi = md.render('> [!NOTE]\n> Line one.\n> Line two.')
    expect(multi).toContain('<div class="md-callout md-callout-note" role="note">')
    expect(multi).toContain('<div class="md-callout-title">Note</div>')
    expect(multi).toContain('Line one.')
  })

  test('transforms Done, Checks, Left, and Gotcha lead-ins in bold and plain forms', () => {
    const md = makeMd()
    const src = ['**Done:** Updated parser.', '', '**Checks**: `bun test` passed.', '', 'Left: Update docs.', '', '**Gotcha:** Keep html false.'].join('\n')
    const html = md.render(src)
    expect(html).toContain('<span class="md-pill md-pill-good">Done</span>')
    expect(html).toContain('<span class="md-pill md-pill-good">Checks</span>')
    expect(html).toContain('<span class="md-pill md-pill-warn">Left</span>')
    expect(html).toContain('<p class="md-gotcha"><span class="md-pill md-pill-bad">Gotcha</span>')
  })

  test('keeps raw HTML escaped across callouts, option cards, and decision sections', () => {
    const md = makeMd()
    const src = [
      '> [!CAUTION] <script>alert(1)</script>',
      '',
      '### A: <img src=x onerror=alert(2)>',
      'Good: <b>safe</b>',
      '',
      '### B: Second',
      'Bad: <svg onload=alert(3)>',
    ].join('\n')
    const html = md.render(src)
    expect(html).not.toContain('<script>')
    expect(html).not.toContain('<img ')
    expect(html).not.toContain('<svg ')
    expect(html).toContain('&lt;script&gt;alert(1)&lt;/script&gt;')
  })
})
