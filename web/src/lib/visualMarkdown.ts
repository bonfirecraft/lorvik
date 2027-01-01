import type { MarkdownIt, StateCore, Token } from 'markdown-it'

type CalloutKind = 'note' | 'tip' | 'important' | 'warning' | 'caution'
type PillTone = 'good' | 'bad' | 'warn' | 'accent'

const CALLOUT_LABELS: Record<CalloutKind, string> = {
  note: 'Note',
  tip: 'Tip',
  important: 'Important',
  warning: 'Warning',
  caution: 'Caution',
}

const CALLOUT_RE = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]([ \t]*)/

const STATUS_LABELS: Record<string, { label: string; tone: PillTone }> = {
  good: { label: 'Good', tone: 'good' },
  bad: { label: 'Bad', tone: 'bad' },
  done: { label: 'Done', tone: 'good' },
  checks: { label: 'Checks', tone: 'good' },
  left: { label: 'Left', tone: 'warn' },
  gotcha: { label: 'Gotcha', tone: 'bad' },
}

const OPTION_HEADING_RE = /^([A-Z0-9]{1,3}):\s+(.+)$/
const RECOMMENDED_KEY_RE = /^\s*(?:[Oo]ption\s+)?([A-Z0-9]{1,3})(?:[\s,.:;)\-]|$)/
const DECISION_SECTIONS = new Set(['Context', 'Decision', 'Consequences'])

function makeToken(state: StateCore, type: string, tag: string, nesting: Token['nesting'], cls?: string): Token {
  const t = new state.Token(type, tag, nesting)
  if (cls) t.attrSet('class', cls)
  return t
}

function makePillTokens(state: StateCore, label: string, tone: PillTone, extraClass?: string): Token[] {
  const cls = extraClass ? `md-pill md-pill-${tone} ${extraClass}` : `md-pill md-pill-${tone}`
  const open = makeToken(state, 'lorvik_pill_open', 'span', 1, cls)
  const text = new state.Token('text', '', 0)
  text.content = label
  const close = makeToken(state, 'lorvik_pill_close', 'span', -1)
  return [open, text, close]
}

function findClosingIndex(tokens: Token[], openIdx: number, openType: string, closeType: string): number {
  let depth = 0
  for (let i = openIdx; i < tokens.length; i++) {
    if (tokens[i]!.type === openType) depth++
    else if (tokens[i]!.type === closeType) {
      depth--
      if (depth === 0) return i
    }
  }
  return -1
}

function transformCallouts(state: StateCore): void {
  const tokens = state.tokens
  const out: Token[] = []

  for (let i = 0; i < tokens.length; i++) {
    const tok = tokens[i]!
    if (tok.type !== 'blockquote_open' || tok.level !== 0) {
      out.push(tok)
      continue
    }
    const closeIdx = findClosingIndex(tokens, i, 'blockquote_open', 'blockquote_close')
    if (closeIdx < 0 || i + 2 >= closeIdx) {
      out.push(tok)
      continue
    }
    const pOpen = tokens[i + 1]!
    const inline = tokens[i + 2]!
    const first = inline.children?.[0]
    if (pOpen.type !== 'paragraph_open' || inline.type !== 'inline' || first?.type !== 'text') {
      out.push(tok)
      continue
    }
    const m = CALLOUT_RE.exec(first.content)
    if (!m) {
      out.push(tok)
      continue
    }

    const kind = m[1]!.toLowerCase() as CalloutKind
    const openDiv = makeToken(state, 'lorvik_callout_open', 'div', 1, `md-callout md-callout-${kind}`)
    openDiv.attrSet('role', 'note')

    const titleTok = new state.Token('lorvik_callout_title', '', 0)
    titleTok.content = CALLOUT_LABELS[kind]

    const children = [...(inline.children ?? [])]
    const rest = first.content.slice(m[0].length)
    if (rest) {
      const updated = new state.Token('text', '', 0)
      updated.content = rest
      children[0] = updated
    } else {
      children.shift()
      if (children[0]?.type === 'hardbreak' || children[0]?.type === 'softbreak') {
        children.shift()
      }
    }

    out.push(openDiv, titleTok)
    let bodyStart = i + 1
    if (children.length === 0 && tokens[i + 3]?.type === 'paragraph_close') {
      bodyStart = i + 4
    } else {
      inline.children = children
    }
    for (let j = bodyStart; j < closeIdx; j++) {
      out.push(tokens[j]!)
    }
    out.push(makeToken(state, 'lorvik_callout_close', 'div', -1))
    i = closeIdx
  }

  state.tokens = out
}

interface LeadMatch {
  key: string
  consume: number
  remainder: string
}

// Matches a lead-in word with a colon at children[start] in three markdown shapes:
// **Label:** rest, **Label**: rest, or plain Label: rest.
// markdown-it may emit empty text tokens around delimiters and split punctuation
// into adjacent text tokens, so we collect text spans cleanly across them.
function matchLead(children: Token[], start: number): LeadMatch | null {
  let i = start
  while (i < children.length && children[i]!.type === 'text' && children[i]!.content === '') {
    i++
  }
  const t0 = children[i]
  if (!t0) return null

  if (t0.type === 'strong_open') {
    let j = i + 1
    let inner = ''
    while (j < children.length && children[j]!.type !== 'strong_close') {
      if (children[j]!.type !== 'text') return null
      inner += children[j]!.content
      j++
    }
    if (j >= children.length || children[j]!.type !== 'strong_close') return null
    const afterClose = j + 1
    const boldWithColon = /^([A-Za-z]+):([ \t]*)$/.exec(inner)
    if (boldWithColon) {
      return { key: boldWithColon[1]!.toLowerCase(), consume: afterClose - start, remainder: '' }
    }
    const boldWord = /^([A-Za-z]+)$/.exec(inner)
    if (boldWord) {
      let k = afterClose
      while (k < children.length && children[k]!.type === 'text' && children[k]!.content === '') {
        k++
      }
      const next = children[k]
      if (next?.type === 'text') {
        const colonRest = /^:(?:[ \t]+|$)([\s\S]*)$/.exec(next.content)
        if (colonRest) {
          return { key: boldWord[1]!.toLowerCase(), consume: k + 1 - start, remainder: colonRest[1] ?? '' }
        }
      }
    }
    return null
  }

  if (t0.type === 'text') {
    let j = i
    let text = ''
    while (j < children.length && children[j]!.type === 'text') {
      text += children[j]!.content
      j++
      if (text.includes(':')) break
    }
    const plain = /^([A-Za-z]+):(?:[ \t]+|$)([\s\S]*)$/.exec(text)
    if (plain) {
      return { key: plain[1]!.toLowerCase(), consume: j - start, remainder: plain[2] ?? '' }
    }
  }
  return null
}

function lineTextAfter(children: Token[], start: number, remainder: string): string {
  let out = remainder
  for (let i = start; i < children.length; i++) {
    const c = children[i]!
    if (c.type === 'hardbreak' || c.type === 'softbreak') break
    if (c.type === 'text' || c.type === 'code_inline') out += c.content
  }
  return out
}

function transformPillsAndRecommendations(state: StateCore): string | null {
  const tokens = state.tokens
  let recommendedKey: string | null = null

  for (let i = 0; i < tokens.length - 1; i++) {
    const pOpen = tokens[i]!
    const inline = tokens[i + 1]!
    if (pOpen.type !== 'paragraph_open' || inline.type !== 'inline' || !inline.children?.length) continue

    const children = inline.children
    const nextChildren: Token[] = []
    let atLineStart = true
    let idx = 0

    while (idx < children.length) {
      if (atLineStart) {
        const m = matchLead(children, idx)
        if (m && m.key === 'recommendation' && pOpen.level === 0 && idx === 0) {
          pOpen.attrJoin('class', 'md-recommendation')
          pOpen.meta = { ...(pOpen.meta ?? {}), isRecommendation: true }
          const rest = lineTextAfter(children, idx + m.consume, m.remainder)
          const keyMatch = RECOMMENDED_KEY_RE.exec(rest)
          if (keyMatch && recommendedKey === null) {
            recommendedKey = keyMatch[1]!
          }
          nextChildren.push(...makePillTokens(state, 'Recommendation', 'accent'))
          const trailing = m.remainder.trimStart()
          const space = new state.Token('text', '', 0)
          space.content = trailing ? ' ' + trailing : ' '
          nextChildren.push(space)
          idx += m.consume
          if (!m.remainder && children[idx]?.type === 'text') {
            children[idx]!.content = children[idx]!.content.replace(/^[ \t]+/, '')
          }
          atLineStart = false
          continue
        }

        const spec = m ? STATUS_LABELS[m.key] : undefined
        if (m && spec) {
          if (m.key === 'gotcha' && idx === 0) {
            pOpen.attrJoin('class', 'md-gotcha')
          }
          nextChildren.push(...makePillTokens(state, spec.label, spec.tone))
          const trailing = m.remainder.trimStart()
          if (trailing) {
            const space = new state.Token('text', '', 0)
            space.content = ' ' + trailing
            nextChildren.push(space)
          } else if (idx + m.consume < children.length) {
            const nextTok = children[idx + m.consume]!
            if (nextTok.type === 'text') {
              nextTok.content = ' ' + nextTok.content.replace(/^[ \t]+/, '')
            } else if (nextTok.type !== 'hardbreak' && nextTok.type !== 'softbreak') {
              const space = new state.Token('text', '', 0)
              space.content = ' '
              nextChildren.push(space)
            }
          }
          idx += m.consume
          atLineStart = false
          continue
        }
      }

      const cur = children[idx]!
      nextChildren.push(cur)
      atLineStart = cur.type === 'hardbreak' || cur.type === 'softbreak'
      idx++
    }

    inline.children = nextChildren
  }

  return recommendedKey
}

function isOptionBoundary(tok: Token): boolean {
  if (tok.level !== 0) return false
  if (tok.type === 'hr') return true
  if (tok.type === 'heading_open' && (tok.tag === 'h1' || tok.tag === 'h2' || tok.tag === 'h3')) return true
  if (tok.type === 'paragraph_open' && Boolean((tok.meta as Record<string, unknown> | null)?.isRecommendation)) return true
  return false
}

interface OptionSection {
  key: string
  start: number
  end: number
}

function rewriteOptionHeading(state: StateCore, inline: Token, key: string, recommended: boolean): void {
  const children = [...(inline.children ?? [])]
  const first = children[0]
  if (first?.type === 'text') {
    const prefix = new RegExp(`^${key}:\\s+`)
    const stripped = first.content.replace(prefix, '')
    if (stripped) {
      const t = new state.Token('text', '', 0)
      t.content = stripped
      children[0] = t
    } else {
      children.shift()
    }
  }
  const keyOpen = makeToken(state, 'lorvik_option_key_open', 'span', 1, 'md-option-key')
  const keyText = new state.Token('text', '', 0)
  keyText.content = key
  const keyClose = makeToken(state, 'lorvik_option_key_close', 'span', -1)
  const sp = new state.Token('text', '', 0)
  sp.content = ' '

  const rebuilt = [keyOpen, keyText, keyClose, sp, ...children]
  if (recommended) {
    const gap = new state.Token('text', '', 0)
    gap.content = ' '
    rebuilt.push(gap, ...makePillTokens(state, 'Recommended', 'accent', 'md-option-rec'))
  }
  inline.children = rebuilt
}

function transformOptionGrids(state: StateCore, recommendedKey: string | null): void {
  const tokens = state.tokens
  const sections: OptionSection[] = []

  for (let i = 0; i < tokens.length - 1; i++) {
    const tok = tokens[i]!
    const inline = tokens[i + 1]!
    if (tok.type !== 'heading_open' || tok.tag !== 'h3' || tok.level !== 0 || inline.type !== 'inline') continue
    const m = OPTION_HEADING_RE.exec(inline.content.trim())
    if (!m) continue
    let end = i + 3
    while (end < tokens.length && !isOptionBoundary(tokens[end]!)) {
      end++
    }
    sections.push({ key: m[1]!, start: i, end })
    i = end - 1
  }

  if (sections.length < 2) return

  // Collect contiguous runs of >= 2 option sections so a lone ### A: heading stays normal prose.
  const runs: OptionSection[][] = []
  let cur: OptionSection[] = [sections[0]!]
  for (let i = 1; i < sections.length; i++) {
    const prev = cur[cur.length - 1]!
    const next = sections[i]!
    if (prev.end === next.start) {
      cur.push(next)
    } else {
      if (cur.length >= 2) runs.push(cur)
      cur = [next]
    }
  }
  if (cur.length >= 2) runs.push(cur)
  if (!runs.length) return

  const out: Token[] = []
  let cursor = 0
  for (const run of runs) {
    const runStart = run[0]!.start
    const runEnd = run[run.length - 1]!.end
    while (cursor < runStart) out.push(tokens[cursor++]!)

    out.push(makeToken(state, 'lorvik_options_open', 'div', 1, 'md-options-grid'))
    for (const sec of run) {
      const isRec = recommendedKey !== null && sec.key === recommendedKey
      const cls = isRec ? 'md-option-card md-option-recommended' : 'md-option-card'
      out.push(makeToken(state, 'lorvik_option_open', 'section', 1, cls))
      rewriteOptionHeading(state, tokens[sec.start + 1]!, sec.key, isRec)
      for (let j = sec.start; j < sec.end; j++) out.push(tokens[j]!)
      out.push(makeToken(state, 'lorvik_option_close', 'section', -1))
    }
    out.push(makeToken(state, 'lorvik_options_close', 'div', -1))
    cursor = runEnd
  }
  while (cursor < tokens.length) out.push(tokens[cursor++]!)
  state.tokens = out
}

function isSectionBoundary(tok: Token): boolean {
  if (tok.level !== 0) return false
  return tok.type === 'hr' || (tok.type === 'heading_open' && (tok.tag === 'h1' || tok.tag === 'h2'))
}

function transformDecisionSections(state: StateCore): void {
  const tokens = state.tokens
  const heads: { title: string; start: number; end: number }[] = []
  let hasDecision = false

  for (let i = 0; i < tokens.length - 1; i++) {
    const tok = tokens[i]!
    const inline = tokens[i + 1]!
    if (tok.type !== 'heading_open' || tok.tag !== 'h2' || tok.level !== 0 || inline.type !== 'inline') continue
    const title = inline.content.trim()
    if (!DECISION_SECTIONS.has(title)) return
    if (title === 'Decision') hasDecision = true
    let end = i + 3
    while (end < tokens.length && !isSectionBoundary(tokens[end]!)) end++
    heads.push({ title, start: i, end })
    i = end - 1
  }

  if (!hasDecision || !heads.length) return

  const out: Token[] = []
  let cursor = 0
  for (const h of heads) {
    while (cursor < h.start) out.push(tokens[cursor++]!)
    const cls = h.title === 'Decision' ? 'md-section-card md-section-verdict' : 'md-section-card'
    out.push(makeToken(state, 'lorvik_section_open', 'section', 1, cls))
    for (let j = h.start; j < h.end; j++) out.push(tokens[j]!)
    out.push(makeToken(state, 'lorvik_section_close', 'section', -1))
    cursor = h.end
  }
  while (cursor < tokens.length) out.push(tokens[cursor++]!)
  state.tokens = out
}

/**
 * Installs Lorvik's visual Markdown transforms on a MarkdownIt instance whose
 * html option is false. All emitted markup uses fixed class names and escaped
 * text tokens, never raw user HTML.
 */
export function installVisualMarkdown(md: MarkdownIt): void {
  md.renderer.rules.lorvik_callout_title = (tokens, idx) => {
    const label = md.utils.escapeHtml(tokens[idx]!.content)
    return `<div class="md-callout-title">${label}</div>\n`
  }

  md.core.ruler.after('inline', 'lorvik_visual', (state) => {
    transformCallouts(state)
    const recommendedKey = transformPillsAndRecommendations(state)
    transformOptionGrids(state, recommendedKey)
    transformDecisionSections(state)
  })
}
