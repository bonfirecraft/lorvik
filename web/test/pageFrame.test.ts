import { describe, expect, test } from 'bun:test'
import {
  CHOICE_MAX_LENGTH,
  FLAG_MAX_LENGTH,
  PAGE_MAX_HEIGHT,
  PAGE_MIN_HEIGHT,
  matchChoice,
  pageSrcdoc,
  reportedChoice,
  reportedFlag,
  reportedHeight,
} from '../src/lib/pageFrame'

describe('pageSrcdoc', () => {
  test('prepends CSP, lorvik-ui stylesheet, and interaction listeners before agent markup', () => {
    const doc = pageSrcdoc('<h1>Hello</h1>')
    const cspIdx = doc.indexOf('http-equiv="Content-Security-Policy"')
    const styleIdx = doc.indexOf('<style id="lorvik-ui">')
    const choiceIdx = doc.indexOf('lorvikPickChoice')
    const markupIdx = doc.indexOf('<h1>Hello</h1>')
    expect(cspIdx).toBeGreaterThanOrEqual(0)
    expect(styleIdx).toBeGreaterThan(cspIdx)
    expect(choiceIdx).toBeGreaterThan(styleIdx)
    expect(markupIdx).toBeGreaterThan(choiceIdx)
    expect(doc).toContain('.lvk-diagram')
    expect(doc).toContain('.lvk-caption')
    expect(doc).toContain('.lvk-rationale')
    expect(doc).toContain('.lvk-matrix')
    expect(doc).toContain('.lvk-clauses')
    expect(doc).toContain('lorvikToggleFlag')
    expect(doc).toContain('data-lorvik-why')
    expect(doc).toContain('overflow-x: auto')
    expect(doc).toContain('o.observe(d);if(document.body)o.observe(document.body)')
    expect(doc).toContain('lastElementChild')
    expect(doc).not.toContain('d.scrollHeight')
  })
})

describe('reportedHeight', () => {
  test('clamps valid heights to min and max bounds', () => {
    expect(reportedHeight({ lorvikPageHeight: 10 })).toBe(PAGE_MIN_HEIGHT)
    expect(reportedHeight({ lorvikPageHeight: 612.2 })).toBe(613)
    expect(reportedHeight({ lorvikPageHeight: 99999 })).toBe(PAGE_MAX_HEIGHT)
  })

  test('rejects extra keys, non-finite numbers, and non-objects', () => {
    expect(reportedHeight(null)).toBeNull()
    expect(reportedHeight([500])).toBeNull()
    expect(reportedHeight({ lorvikPageHeight: Number.NaN })).toBeNull()
    expect(reportedHeight({ lorvikPageHeight: 500, extra: 1 })).toBeNull()
  })
})

describe('reportedChoice', () => {
  test('accepts a clean single-key choice payload and trims whitespace', () => {
    expect(reportedChoice({ lorvikPickChoice: '  B  ' })).toBe('B')
    expect(reportedChoice({ lorvikPickChoice: 'A: Shared DB' })).toBe('A: Shared DB')
  })

  test('rejects extra keys, control characters, empty strings, and oversized choices', () => {
    expect(reportedChoice(null)).toBeNull()
    expect(reportedChoice({ lorvikPickChoice: 'A', extra: true })).toBeNull()
    expect(reportedChoice({ lorvikPickChoice: '   ' })).toBeNull()
    expect(reportedChoice({ lorvikPickChoice: 'A\nB' })).toBeNull()
    expect(reportedChoice({ lorvikPickChoice: 'A\u001b[31m' })).toBeNull()
    expect(reportedChoice({ lorvikPickChoice: 'x'.repeat(CHOICE_MAX_LENGTH + 1) })).toBeNull()
  })
})

describe('reportedFlag', () => {
  test('accepts a clean single-key flag payload and trims whitespace', () => {
    expect(reportedFlag({ lorvikToggleFlag: '  2  ' })).toBe('2')
    expect(reportedFlag({ lorvikToggleFlag: 'clause-3' })).toBe('clause-3')
  })

  test('rejects extra keys, control characters, empty strings, non-strings, and oversized ids', () => {
    expect(reportedFlag(null)).toBeNull()
    expect(reportedFlag(['1'])).toBeNull()
    expect(reportedFlag({ lorvikToggleFlag: 1 })).toBeNull()
    expect(reportedFlag({ lorvikToggleFlag: '1', extra: true })).toBeNull()
    expect(reportedFlag({ lorvikToggleFlag: '   ' })).toBeNull()
    expect(reportedFlag({ lorvikToggleFlag: '1\n2' })).toBeNull()
    expect(reportedFlag({ lorvikToggleFlag: 'x'.repeat(FLAG_MAX_LENGTH + 1) })).toBeNull()
  })
})

describe('matchChoice', () => {
  const choices = ['A: Shared database', 'B: Database per customer', 'B2: Schema per customer']

  test('matches exact strings first', () => {
    expect(matchChoice('A: Shared database', choices)).toBe('A: Shared database')
    expect(matchChoice('b: database per customer', choices)).toBe('B: Database per customer')
  })

  test('resolves an unambiguous letter prefix to its full choice text', () => {
    expect(matchChoice('B', choices)).toBe('B: Database per customer')
    expect(matchChoice('b2', choices)).toBe('B2: Schema per customer')
    expect(matchChoice('a', ['A) First', 'B) Second'])).toBe('A) First')
  })

  test('falls back to trimmed text when unmatched or ambiguous', () => {
    expect(matchChoice('C', choices)).toBe('C')
    expect(matchChoice('A', ['A: One', 'A) Two'])).toBe('A')
    expect(matchChoice('  Custom  ', undefined)).toBe('Custom')
  })
})
