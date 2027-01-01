import { isClosed } from './cards'
import type { CardBrief } from './types'

export type VerifyGateState = 'queued' | 'ready' | 'working' | 'waiting' | 'passed' | 'dropped'

/**
 * Picks the active or most relevant verification gate child of a story:
 * an open verify child first, then the highest-numbered done verify child,
 * then the highest-numbered dropped verify child.
 */
export function pickVerifyChild(children: readonly CardBrief[]): CardBrief | undefined {
  const open = children.find((c) => c.verify && !isClosed(c.status))
  if (open) return open
  let bestDone: CardBrief | undefined
  let bestDropped: CardBrief | undefined
  for (const c of children) {
    if (!c.verify) continue
    if (c.status === 'done' && (!bestDone || c.number > bestDone.number)) bestDone = c
    else if (c.status === 'dropped' && (!bestDropped || c.number > bestDropped.number)) bestDropped = c
  }
  return bestDone ?? bestDropped
}

/** Counts non-verify children that are still open and hold back the verify gate. */
export function countOpenNonVerify(children: readonly Pick<CardBrief, 'verify' | 'status'>[]): number {
  let open = 0
  for (const c of children) {
    if (!c.verify && !isClosed(c.status)) open++
  }
  return open
}

/** Maps a verification gate card and its story's open non-verify sibling count to a gate state. */
export function verifyGateState(verify: Pick<CardBrief, 'status'>, openNonVerifySiblings: number): VerifyGateState {
  if (verify.status === 'done') return 'passed'
  if (verify.status === 'dropped') return 'dropped'
  if (verify.status === 'working') return 'working'
  if (verify.status === 'waiting') return 'waiting'
  return openNonVerifySiblings > 0 ? 'queued' : 'ready'
}

/** Short pill label for a story verification gate on Map and Board surfaces. */
export function verifyGateShortLabel(state: VerifyGateState, number: number): string {
  switch (state) {
    case 'passed':
      return `verified #${number}`
    case 'working':
      return `verifying #${number}`
    case 'ready':
      return `verify #${number} ready`
    case 'waiting':
      return `gate #${number} waiting`
    case 'dropped':
      return `gate #${number} dropped`
    case 'queued':
      return `gate #${number}`
  }
}

/** Semantic CSS colour variable for a verification gate's status indicator dot. */
export function verifyGateSwatchVar(state: VerifyGateState): string {
  switch (state) {
    case 'passed':
      return 'var(--color-st-done)'
    case 'working':
      return 'var(--color-st-working)'
    case 'ready':
      return 'var(--color-st-ready)'
    case 'waiting':
      return 'var(--color-st-waiting)'
    case 'dropped':
      return 'var(--color-st-dropped)'
    case 'queued':
      return 'var(--color-muted)'
  }
}

/** Accessible tooltip and screen-reader description for a verification gate indicator. */
export function verifyGateTooltip(verify: Pick<CardBrief, 'number' | 'title'>, state: VerifyGateState, openSiblings = 0): string {
  const detail =
    state === 'queued' && openSiblings > 0
      ? `queued behind ${openSiblings} open ${openSiblings === 1 ? 'task' : 'tasks'}`
      : state
  return `Verification gate #${verify.number} (${detail}): ${verify.title}`
}
