import { describe, expect, test } from 'bun:test'
import { cardActions } from '../src/lib/cardActions'
import { commitRange, diffSummary, formatBytes, linkLabel, shortSha } from '../src/lib/gitFormat'
import { formatHours, formatPct, segmentClass } from '../src/lib/pulseFormat'

describe('gitFormat', () => {
  test('formats commit range and diff summary', () => {
    expect(shortSha('1234567890abcdef')).toBe('12345678')
    expect(commitRange({ base_commit: '111111119999', head_commit: '222222229999' })).toBe('11111111..22222222')
    expect(commitRange({ head_commit: 'abcdef1234' })).toBe('abcdef12')
    expect(diffSummary({ commit_count: 3, additions: 42, deletions: 7, files_touched: ['a.go', 'b.go'] })).toBe('3 commits · +42 -7 · 2 files')
  })

  test('formats external link labels and byte sizes', () => {
    expect(linkLabel({ kind: 'review', url: 'https://example.com/pr/1' })).toBe('Review')
    expect(linkLabel({ kind: 'ci', url: 'https://example.com/ci/1', label: 'GitHub Actions' })).toBe('GitHub Actions')
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(2048)).toBe('2.0 KiB')
    expect(formatBytes(2 * 1024 * 1024)).toBe('2.0 MiB')
  })
})

describe('pulseFormat', () => {
  test('formats hours, percentages, and segment classes', () => {
    expect(formatHours(0)).toBe('—')
    expect(formatHours(0.5)).toBe('30m')
    expect(formatHours(3.25)).toBe('3.3h')
    expect(formatHours(48)).toBe('2.0d')
    expect(formatPct(62.6)).toBe('63%')
    expect(segmentClass('working')).toBe('bg-accent')
    expect(segmentClass('verify')).toBe('bg-accent-2')
    expect(segmentClass('done')).toBe('bg-st-done')
    expect(segmentClass('ready')).toBe('bg-st-backlog')
  })
})

describe('closed story reopen gating', () => {
  test('only reviewers see Reopen on closed stories', () => {
    const asMember = cardActions('story', 'done', true, false, { canReopenStory: false })
    expect(asMember.some((a) => a.id === 'ready')).toBe(false)

    const asReviewer = cardActions('story', 'done', true, false, { canReopenStory: true })
    expect(asReviewer.find((a) => a.id === 'ready')?.label).toBe('Reopen')
  })

  test('canReopenStory does not expose decision verdicts in board context menus', () => {
    const readyDecision = cardActions('decision', 'ready', true, false, { canReopenStory: true })
    expect(readyDecision.map((a) => a.id)).toEqual(['comment'])

    const doneDecision = cardActions('decision', 'done', true, false, { canReopenStory: true })
    expect(doneDecision.map((a) => a.id)).toEqual(['comment'])
  })
})
