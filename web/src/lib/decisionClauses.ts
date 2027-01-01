export interface DecisionClause {
  id: number
  text: string
}

const MAX_CLAUSES = 20
const MAX_NOTE_LENGTH = 160

const HTML_ENTITIES: Record<string, string> = {
  amp: '&',
  lt: '<',
  gt: '>',
  quot: '"',
  apos: "'",
  nbsp: ' ',
}

function decodeEntities(input: string): string {
  return input.replace(/&(#x[0-9a-f]+|#[0-9]+|[a-z]+);/gi, (match, entity: string) => {
    const lower = entity.toLowerCase()
    if (lower in HTML_ENTITIES) return HTML_ENTITIES[lower]!
    if (lower.startsWith('#x')) {
      const code = Number.parseInt(lower.slice(2), 16)
      return Number.isFinite(code) && code > 0 && code <= 0x10ffff ? String.fromCodePoint(code) : match
    }
    if (lower.startsWith('#')) {
      const code = Number.parseInt(lower.slice(1), 10)
      return Number.isFinite(code) && code > 0 && code <= 0x10ffff ? String.fromCodePoint(code) : match
    }
    return match
  })
}

function cleanInlineMarkdown(raw: string): string {
  return raw
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/__([^_]+)__/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/(^|[\s(])\*([^*]+)\*(?=$|[\s.,;:!?)])/g, '$1$2')
    .replace(/(^|[\s(])_([^_]+)_(?=$|[\s.,;:!?)])/g, '$1$2')
    .replace(/\s+/g, ' ')
    .trim()
}

function extractFromMarkdown(body: string): DecisionClause[] {
  const lines = body.replace(/\r\n?/g, '\n').split('\n')
  let inFence: string | null = null
  let inDecision = false
  const clauses: DecisionClause[] = []
  let current: DecisionClause | null = null

  const flush = (): void => {
    if (current && current.text.trim()) {
      clauses.push({ id: current.id, text: cleanInlineMarkdown(current.text) })
    }
    current = null
  }

  for (const line of lines) {
    const fence = /^\s*(`{3,}|~{3,})/.exec(line)
    if (fence) {
      const marker = fence[1]![0]!
      if (!inFence) inFence = marker
      else if (inFence === marker) inFence = null
      continue
    }
    if (inFence) continue

    const heading = /^(#{1,6})\s+(.+?)\s*$/.exec(line)
    if (heading) {
      const level = heading[1]!.length
      const title = heading[2]!.trim().toLowerCase()
      if (inDecision && level <= 2) {
        flush()
        inDecision = false
        continue
      }
      if (level === 2 && title === 'decision') {
        inDecision = true
      }
      continue
    }
    if (!inDecision) continue

    const item = /^(\d+)[.)]\s+(.+)$/.exec(line)
    if (item) {
      flush()
      if (clauses.length >= MAX_CLAUSES) break
      const id = Number.parseInt(item[1]!, 10)
      if (Number.isInteger(id) && id > 0) {
        current = { id, text: item[2]!.trim() }
      }
      continue
    }

    if (current) {
      if (!line.trim()) {
        flush()
      } else if (/^\s+\S/.test(line)) {
        current.text += ' ' + line.trim()
      } else {
        flush()
      }
    }
  }
  flush()
  return clauses
}

function findMatchingClose(html: string, tag: string, contentStart: number): number {
  const re = new RegExp(`<(\\/?)${tag}(?=[\\s>/])[^>]*>`, 'gi')
  re.lastIndex = contentStart
  let depth = 1
  for (;;) {
    const m = re.exec(html)
    if (!m) return -1
    const isClose = m[1] === '/'
    const isSelfClose = !isClose && m[0].endsWith('/>')
    if (isSelfClose) continue
    depth += isClose ? -1 : 1
    if (depth === 0) return m.index
  }
}

function stripHtmlFragment(fragment: string): string {
  // Drop interactive buttons (such as "Flag") and leading clause number badges
  // so the extracted text reads as the clause statement itself.
  let cleaned = fragment
    .replace(/<script\b[\s\S]*?<\/script>/gi, ' ')
    .replace(/<style\b[\s\S]*?<\/style>/gi, ' ')
    .replace(/<button\b[\s\S]*?<\/button>/gi, ' ')
    .replace(/<([a-z0-9]+)\b[^>]*class="[^"]*\blvk-clause-num\b[^"]*"[^>]*>[\s\S]*?<\/\1>/gi, ' ')
    .replace(/<[^>]+>/g, ' ')
  cleaned = decodeEntities(cleaned).replace(/\s+/g, ' ').trim()
  return cleaned
}

function extractByAttribute(html: string): DecisionClause[] {
  const clauses: DecisionClause[] = []
  const openRe = /<([a-z0-9]+)\b[^>]*\bdata-lorvik-clause(?:="([^"]*)")?[^>]*>/gi
  let cursor = 0
  while (clauses.length < MAX_CLAUSES) {
    openRe.lastIndex = cursor
    const m = openRe.exec(html)
    if (!m) break
    const tag = m[1]!
    const attrVal = (m[2] ?? '').trim()
    const contentStart = openRe.lastIndex
    const closeIdx = findMatchingClose(html, tag, contentStart)
    if (closeIdx < 0) {
      cursor = contentStart
      continue
    }
    const text = stripHtmlFragment(html.slice(contentStart, closeIdx))
    cursor = closeIdx + tag.length + 3
    if (!text) continue
    const parsed = /^\d+$/.test(attrVal) ? Number.parseInt(attrVal, 10) : clauses.length + 1
    clauses.push({ id: parsed > 0 ? parsed : clauses.length + 1, text })
  }
  return clauses
}

function extractFromFirstOl(html: string): DecisionClause[] {
  const olOpen = /<ol\b[^>]*>/i.exec(html)
  if (!olOpen) return []
  const contentStart = olOpen.index + olOpen[0].length
  const olClose = findMatchingClose(html, 'ol', contentStart)
  const listHtml = olClose >= 0 ? html.slice(contentStart, olClose) : html.slice(contentStart)
  const clauses: DecisionClause[] = []
  const liOpen = /<li\b[^>]*>/gi
  let cursor = 0
  while (clauses.length < MAX_CLAUSES) {
    liOpen.lastIndex = cursor
    const m = liOpen.exec(listHtml)
    if (!m) break
    const start = liOpen.lastIndex
    const close = findMatchingClose(listHtml, 'li', start)
    if (close < 0) {
      cursor = start
      continue
    }
    const text = stripHtmlFragment(listHtml.slice(start, close))
    cursor = close + 5
    if (!text) continue
    clauses.push({ id: clauses.length + 1, text })
  }
  return clauses
}

/**
 * Extracts numbered clauses from a decision's Markdown `## Decision` section,
 * falling back to `[data-lorvik-clause]` elements or the first `<ol>` on its
 * HTML page when Markdown has none.
 */
export function extractDecisionClauses(body?: string, pageHtml?: string): DecisionClause[] {
  if (body) {
    const fromMd = extractFromMarkdown(body)
    if (fromMd.length) return fromMd
  }
  if (pageHtml) {
    const fromAttr = extractByAttribute(pageHtml)
    if (fromAttr.length) return fromAttr
    return extractFromFirstOl(pageHtml)
  }
  return []
}

function sortedUnique(ids: readonly number[]): number[] {
  return [...new Set(ids)].filter((id) => Number.isInteger(id) && id > 0).sort((a, b) => a - b)
}

/** Formats flagged clauses, their reasons, and any general revision note into a comment. */
export function formatFlaggedFeedback(
  flaggedIds: readonly number[],
  reasons: Readonly<Record<number, string>>,
  generalNote?: string,
): string {
  const ids = sortedUnique(flaggedIds)
  const parts: string[] = []
  if (ids.length) {
    const lines = ids.map((id) => {
      const why = (reasons[id] ?? '').trim() || '(flag reason not added)'
      return `- Clause #${id}: ${why}`
    })
    parts.push(`Needs revision on:\n${lines.join('\n')}`)
  }
  const extra = (generalNote ?? '').trim()
  if (extra) parts.push(extra)
  return parts.join('\n\n')
}

/** Builds a concise single-line rejection summary (<= 160 chars) for TransitionCard.note. */
export function shortRejectionNote(flaggedIds: readonly number[], generalNote?: string): string {
  const ids = sortedUnique(flaggedIds)
  let raw = ''
  if (ids.length) {
    raw = `Needs revision on clause ${ids.map((id) => `#${id}`).join(', ')}`
  } else {
    raw = (generalNote ?? '')
      .split('\n')
      .map((l) => l.trim())
      .find(Boolean) ?? ''
  }
  if (raw.length <= MAX_NOTE_LENGTH) return raw
  return `${raw.slice(0, MAX_NOTE_LENGTH - 1).trimEnd()}…`
}
