import { describe, expect, test } from 'bun:test'
import { buildGraph } from '../src/lib/map/graph'
import { hiddenContext, hiddenReason } from '../src/lib/map/hidden'
import { matchNodes } from '../src/lib/map/search'
import type { PlacedNode } from '../src/lib/map/elkGraph'
import { MAP_KINDS, cardId, type MapFilters, type MapSource } from '../src/lib/map/types'
import type { CardBrief } from '../src/lib/types'
import {
  countOpenNonVerify,
  pickVerifyChild,
  verifyGateShortLabel,
  verifyGateState,
} from '../src/lib/verifyGate'

function brief(overrides: Partial<CardBrief> & Pick<CardBrief, 'number' | 'kind' | 'status' | 'title'>): CardBrief {
  return {
    id: `c-${overrides.number}`,
    priority: 'normal',
    created_at: '2026-12-26T00:00:00Z',
    updated_at: '2026-12-26T00:00:00Z',
    ...overrides,
  }
}

const ALL_FILTERS: MapFilters = {
  statuses: ['backlog', 'ready', 'working', 'waiting', 'done', 'dropped'],
  kinds: MAP_KINDS,
  lane: '',
  story: 0,
  linked: false,
  open: [],
  group: '',
}

describe('verifyGate helper', () => {
  test('picks open verify child over closed ones and highest-numbered done verify child', () => {
    const doneOld = brief({ number: 4, kind: 'task', status: 'done', title: 'Old verify', parent: 1, verify: true })
    const doneNew = brief({ number: 8, kind: 'task', status: 'done', title: 'New verify', parent: 1, verify: true })
    const openVerify = brief({ number: 10, kind: 'task', status: 'ready', title: 'Open verify', parent: 1, verify: true })
    expect(pickVerifyChild([doneOld, doneNew])?.number).toBe(8)
    expect(pickVerifyChild([doneOld, doneNew, openVerify])?.number).toBe(10)
  })

  test('computes queued, ready, working, waiting, passed and dropped gate states', () => {
    const kids = [
      brief({ number: 2, kind: 'task', status: 'working', title: 'Task A', parent: 1 }),
      brief({ number: 3, kind: 'task', status: 'done', title: 'Task B', parent: 1 }),
      brief({ number: 4, kind: 'task', status: 'ready', title: 'Verify', parent: 1, verify: true }),
    ]
    expect(countOpenNonVerify(kids)).toBe(1)
    expect(verifyGateState({ status: 'ready' }, 1)).toBe('queued')
    expect(verifyGateState({ status: 'ready' }, 0)).toBe('ready')
    expect(verifyGateState({ status: 'working' }, 0)).toBe('working')
    expect(verifyGateState({ status: 'waiting' }, 0)).toBe('waiting')
    expect(verifyGateState({ status: 'done' }, 0)).toBe('passed')
    expect(verifyGateState({ status: 'dropped' }, 0)).toBe('dropped')
    expect(verifyGateShortLabel('passed', 4)).toBe('verified #4')
    expect(verifyGateShortLabel('queued', 4)).toBe('gate #4')
  })
})

describe('map graph verify absorption', () => {
  test('absorbs story verify task into StoryBox without drawing a CardNode', () => {
    const story = brief({ number: 1, kind: 'story', status: 'done', title: 'Story one' })
    const t2 = brief({ number: 2, kind: 'task', status: 'done', title: 'Fix dropdown', parent: 1 })
    const t3 = brief({ number: 3, kind: 'task', status: 'done', title: 'Add map button', parent: 1 })
    const v4 = brief({ number: 4, kind: 'task', status: 'done', title: 'Verify story #1', parent: 1, verify: true })
    const ext = brief({ number: 9, kind: 'task', status: 'ready', title: 'Follow-up' })

    const src: MapSource = {
      mode: 'cards',
      groups: [],
      groupLinks: [],
      cards: [story, t2, t3, v4, ext],
      links: [{ from: 9, to: 4, kind: 'relates' }],
      progress: new Map([[1, { done: 3, total: 3 }]]),
      notes: [],
    }

    const model = buildGraph(src, ALL_FILTERS)
    expect(model.stories).toHaveLength(1)
    const box = model.stories[0]!
    expect(box.children.map((c) => c.number)).toEqual([2, 3])
    expect(model.cards.map((c) => c.number)).not.toContain(4)
    expect(box.verify?.number).toBe(4)
    expect(box.verifyState).toBe('passed')
    expect(model.shown).toBe(5)
    // Link targeting absorbed verify task #4 routes cleanly to story #1 without self-edges.
    expect(model.edges).toEqual([
      { id: 'relates:c9>c1', kind: 'relates', source: 'c9', target: 'c1' },
    ])

    // Search and hidden-hit checks recognize absorbed verify #4 on story #1.
    const ctx = hiddenContext(ALL_FILTERS, 'cards', model, src.cards)
    expect(hiddenReason(v4, ctx)).toBeNull()

    const storyNode: PlacedNode = {
      id: cardId(1),
      kind: 'story',
      x: 0,
      y: 0,
      ax: 0,
      ay: 0,
      w: 500,
      h: 220,
      card: story,
      story: box,
    }
    expect(matchNodes([storyNode], '#4')).toEqual(['c1'])
    expect(matchNodes([storyNode], 'Verify story')).toEqual(['c1'])
  })

  test('marks verify gate as queued while a sibling task is still open', () => {
    const story = brief({ number: 5, kind: 'story', status: 'working', title: 'In-flight story' })
    const t6 = brief({ number: 6, kind: 'task', status: 'working', title: 'Work item', parent: 5 })
    const v7 = brief({ number: 7, kind: 'task', status: 'ready', title: 'Verify story #5', parent: 5, verify: true })

    const src: MapSource = {
      mode: 'cards',
      groups: [],
      groupLinks: [],
      cards: [story, t6, v7],
      links: [],
      progress: new Map([[5, { done: 0, total: 2 }]]),
      notes: [],
    }

    const model = buildGraph(src, {
      ...ALL_FILTERS,
      statuses: ['backlog', 'ready', 'working', 'waiting'],
    })
    expect(model.stories[0]?.verify?.number).toBe(7)
    expect(model.stories[0]?.verifyState).toBe('queued')
    expect(model.stories[0]?.verifyOpenSiblings).toBe(1)
    expect(model.stories[0]?.children.map((c) => c.number)).toEqual([6])
  })
})
