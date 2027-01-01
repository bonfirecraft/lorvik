<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ActorName from '../components/ActorName.vue'
import CardAttachments from '../components/card/CardAttachments.vue'
import CardBody from '../components/card/CardBody.vue'
import CardComments from '../components/card/CardComments.vue'
import DecisionClauseReview, { type StagedDecisionFeedback } from '../components/card/DecisionClauseReview.vue'
import ForPersonClear from '../components/card/ForPersonClear.vue'
import ErrorBanner from '../components/ErrorBanner.vue'
import ForPersonBadge from '../components/ForPersonBadge.vue'
import KindBadge from '../components/KindBadge.vue'
import LoadState from '../components/LoadState.vue'
import MarkdownHint from '../components/MarkdownHint.vue'
import ScopeSelect from '../components/ScopeSelect.vue'
import StatusBadge from '../components/StatusBadge.vue'
import { useAction } from '../composables/useAction'
import { cardActionState } from '../composables/useCardActions'
import { useEventRefresh } from '../composables/useEventRefresh'
import { useKeymap } from '../composables/useKeymap'
import { useListScope } from '../composables/useListScope'
import { ApiError, MAX_PAGE, allPages, api } from '../lib/api'
import { auth } from '../lib/auth'
import { awaitsHuman } from '../lib/cards'
import { newestOnly } from '../lib/newest'
import { matchChoice } from '../lib/pageFrame'
import { projects } from '../lib/projects'
import { canHumanIn } from '../lib/roles'
import { sendOnModEnter } from '../lib/sendKey'
import type { Card, CardBrief } from '../lib/types'
import IconArrowLeft from '~icons/lucide/arrow-left'
import IconArrowRight from '~icons/lucide/arrow-right'
import IconCheck from '~icons/lucide/check'
import IconCornerLeftUp from '~icons/lucide/corner-left-up'
import IconMaximize from '~icons/lucide/maximize-2'
import IconX from '~icons/lucide/x'

type KindFilter = '' | 'question' | 'decision'

const KIND_FILTERS: { value: KindFilter; label: string }[] = [
  { value: '', label: 'All' },
  { value: 'question', label: 'Questions' },
  { value: 'decision', label: 'Decisions' },
]

const route = useRoute()
const router = useRouter()
const scope = useListScope()

const kindFilter = computed<KindFilter>({
  get: () => {
    const k = route.query.kind
    return k === 'question' || k === 'decision' ? k : ''
  },
  set: (v) => {
    const { kind: _, ...rest } = route.query
    void router.replace({ query: v ? { ...rest, kind: v } : rest })
  },
})

const projectQuery = computed(() => (scope.value === 'project' ? projects.current : 'all'))

const queue = ref<CardBrief[]>([])
const queueLoading = ref(true)
const queueError = ref<unknown>(null)
const settledCount = ref(0)
const activeKey = ref('')

const card = ref<Card | null>(null)
const cardLoading = ref(false)
const cardError = ref<unknown>(null)
const storyTitle = ref('')

const answerText = ref('')
const recordAsDecision = ref(false)
const pageHtml = ref('')
const flagToggle = ref<{ id: string; seq: number } | null>(null)
let flagSeq = 0

const decisionStaged = ref<StagedDecisionFeedback>({
  hasFlags: false,
  flaggedIds: [],
  comment: '',
  summary: '',
})

const { busy, error: actionError, run } = useAction()
const queueReads = newestOnly()
const cardReads = newestOnly()

function itemKey(c: Pick<CardBrief, 'project' | 'number'>): string {
  return `${c.project ?? ''}/${c.number}`
}

const activeIndex = computed(() => {
  if (!queue.value.length) return -1
  const idx = queue.value.findIndex((c) => itemKey(c) === activeKey.value)
  return idx >= 0 ? idx : 0
})

const activeBrief = computed<CardBrief | null>(() => (activeIndex.value >= 0 ? queue.value[activeIndex.value] ?? null : null))
const isQuestion = computed(() => card.value?.kind === 'question')
const isDecision = computed(() => card.value?.kind === 'decision')
const isRejectMode = computed(() => isDecision.value && (decisionStaged.value.hasFlags || !!decisionStaged.value.comment))

const canConfirm = computed(() => {
  if (busy.value || !card.value || cardLoading.value) return false
  if (isQuestion.value) return !!answerText.value.trim()
  return isDecision.value
})

const verdictPreview = computed(() => {
  const c = card.value
  if (!c) return 'Nothing selected yet'
  if (isQuestion.value) {
    const val = answerText.value.trim()
    return val ? `Answer #${c.number}: ${val}` : `Pick a choice or write an answer for #${c.number}`
  }
  if (isRejectMode.value) {
    const ids = decisionStaged.value.flaggedIds
    return ids.length
      ? `Reject #${c.number} & post feedback for clause #${ids.join(', #')}`
      : `Reject #${c.number} & post revision note`
  }
  return `Accept #${c.number}`
})

const confirmLabel = computed(() => {
  if (isQuestion.value) return 'Confirm & Next →'
  return isRejectMode.value ? 'Reject & Request Revision' : 'Accept & Next →'
})

function resetDraft(): void {
  answerText.value = ''
  recordAsDecision.value = false
  pageHtml.value = ''
  flagToggle.value = null
  decisionStaged.value = { hasFlags: false, flaggedIds: [], comment: '', summary: '' }
}

async function loadQueue(preserveActive = false): Promise<void> {
  const live = queueReads.begin()
  if (!preserveActive || !queue.value.length) queueLoading.value = true
  try {
    const proj = projectQuery.value
    const kinds: ('question' | 'decision')[] = kindFilter.value ? [kindFilter.value] : ['question', 'decision']
    const lists = await Promise.all(
      kinds.map((kind) =>
        allPages((cursor) => api.allCards({ kind, status: 'ready', project: proj, limit: MAX_PAGE, cursor })),
      ),
    )
    if (!live()) return
    const next = lists
      .flat()
      .filter((c) => !!c.project && canHumanIn(c.project, 'reviewer') && awaitsHuman(c, auth.me?.actor))
      .sort((a, b) => Number(!!b.for_person) - Number(!!a.for_person) || b.updated_at.localeCompare(a.updated_at))
    queue.value = next
    queueError.value = null
    if (!next.length) {
      activeKey.value = ''
    } else if (!preserveActive || !next.some((c) => itemKey(c) === activeKey.value)) {
      activeKey.value = itemKey(next[0]!)
    }
  } catch (e) {
    if (!live()) return
    queueError.value = e
  } finally {
    if (live()) queueLoading.value = false
  }
}

async function loadActiveCard(forceReset = true): Promise<void> {
  const brief = activeBrief.value
  if (!brief?.project) {
    cardReads.drop()
    card.value = null
    storyTitle.value = ''
    cardError.value = null
    cardLoading.value = false
    return
  }
  const live = cardReads.begin()
  if (forceReset) resetDraft()
  cardLoading.value = true
  cardError.value = null
  try {
    const read = await api.card(brief.project, brief.number)
    if (!live()) return
    card.value = read
    if (read.parent) void loadStoryTitle(read.project, read.number, read.parent)
    else storyTitle.value = ''
  } catch (e) {
    if (!live()) return
    cardError.value = e
    card.value = null
  } finally {
    if (live()) cardLoading.value = false
  }
}

async function loadStoryTitle(slug: string, number: number, parent: number): Promise<void> {
  try {
    const story = await api.card(slug, parent)
    if (card.value?.project === slug && card.value?.number === number) storyTitle.value = story.title
  } catch {
    if (card.value?.project === slug && card.value?.number === number) storyTitle.value = ''
  }
}

function goToIndex(idx: number): void {
  const item = queue.value[idx]
  if (item) activeKey.value = itemKey(item)
}

function step(delta: number): void {
  if (!queue.value.length) return
  const next = activeIndex.value + delta
  if (next >= 0 && next < queue.value.length) goToIndex(next)
}

function skip(): void {
  if (queue.value.length <= 1) return
  goToIndex((activeIndex.value + 1) % queue.value.length)
}

function stageChoice(raw: string): void {
  if (!card.value || !isQuestion.value) return
  answerText.value = matchChoice(raw, card.value.question?.choices)
}

function toggleFlag(clauseId: string): void {
  flagToggle.value = { id: clauseId, seq: ++flagSeq }
}

function openFullPage(): void {
  const c = card.value
  if (!c) return
  void router.push({ name: 'card', params: { slug: c.project, number: c.number } })
}

function advanceAfterSettle(settledKey: string): void {
  const idx = queue.value.findIndex((c) => itemKey(c) === settledKey)
  queue.value = queue.value.filter((c) => itemKey(c) !== settledKey)
  settledCount.value += 1
  if (!queue.value.length) {
    activeKey.value = ''
    return
  }
  const nextIdx = idx >= 0 && idx < queue.value.length ? idx : 0
  activeKey.value = itemKey(queue.value[nextIdx]!)
}

async function confirm(): Promise<void> {
  const c = card.value
  if (!c || !canConfirm.value) return
  const key = itemKey(c)
  let settled = false
  let toastText = ''

  await run(
    async () => {
      if (isQuestion.value) {
        await api.answer(c.project, c.number, {
          version: c.version,
          answer: answerText.value.trim(),
          decide: recordAsDecision.value || undefined,
        })
        settled = true
        toastText = `Answered #${c.number}`
      } else if (isRejectMode.value) {
        const { comment, summary } = decisionStaged.value
        // Transition first so a 409 version conflict never leaves an orphan comment.
        await api.transition(c.project, c.number, {
          version: c.version,
          status: 'dropped',
          drop_reason: 'rejected',
          note: summary || undefined,
        })
        settled = true
        toastText = `Rejected #${c.number}`
        if (comment) {
          await api.createComment(c.project, c.number, comment)
          toastText = `Rejected #${c.number} and posted feedback`
        }
      } else {
        await api.transition(c.project, c.number, {
          version: c.version,
          status: 'done',
        })
        settled = true
        toastText = `Accepted #${c.number}`
      }
      cardActionState.toast = { text: toastText, error: false }
      advanceAfterSettle(key)
    },
    {
      onError: (e) => {
        if (settled) {
          cardActionState.toast = { text: toastText, error: false }
          advanceAfterSettle(key)
        } else if (e instanceof ApiError && e.isConflict) {
          void loadActiveCard(false)
        }
      },
    },
  )
}

const onAnswerKeydown = sendOnModEnter(() => canConfirm.value, () => void confirm())

function handleNumberKey(n: number): void {
  if (!card.value) return
  if (isQuestion.value) {
    const choice = card.value.question?.choices?.[n - 1]
    if (choice) answerText.value = choice
  } else if (isDecision.value) {
    toggleFlag(String(n))
  }
}

useKeymap([
  { keys: 'ArrowLeft', label: 'Previous card', group: 'Review deck', run: () => step(-1), layers: ['page'] },
  { keys: 'ArrowRight', label: 'Next card', group: 'Review deck', run: () => step(1), layers: ['page'] },
  { keys: 's', label: 'Skip to next card', group: 'Review deck', run: skip, layers: ['page'] },
  { keys: 'a', label: 'Confirm verdict', group: 'Review deck', run: () => void confirm(), layers: ['page'] },
  { keys: 'o', label: 'Open full card page', group: 'Review deck', run: openFullPage, layers: ['page'] },
  { keys: '1', label: 'Pick choice 1 / flag clause 1', group: 'Review deck', run: () => handleNumberKey(1), layers: ['page'] },
  { keys: '2', label: 'Pick choice 2 / flag clause 2', group: 'Review deck', run: () => handleNumberKey(2), layers: ['page'] },
  { keys: '3', label: 'Pick choice 3 / flag clause 3', group: 'Review deck', run: () => handleNumberKey(3), layers: ['page'] },
  { keys: '4', label: 'Pick choice 4 / flag clause 4', group: 'Review deck', run: () => handleNumberKey(4), layers: ['page'] },
  { keys: '5', label: 'Pick choice 5 / flag clause 5', group: 'Review deck', run: () => handleNumberKey(5), layers: ['page'] },
])

useEventRefresh({
  slug: () => '',
  source: () => [projectQuery.value, kindFilter.value],
  match: (e) => e.type.startsWith('card.'),
  reload: () => void loadQueue(true),
  delay: 400,
})

watch([projectQuery, kindFilter], () => void loadQueue(false))
watch(activeKey, () => void loadActiveCard(true))
onMounted(() => void loadQueue(false))
</script>

<template>
  <div class="mx-auto max-w-6xl space-y-4 pb-4">
    <!-- Top Focus Review Deck Bar -->
    <header class="panel flex flex-wrap items-center justify-between gap-3 px-4 py-2.5">
      <div class="flex flex-wrap items-center gap-2.5">
        <span class="badge badge-question">Review Deck</span>
        <ScopeSelect v-model="scope" />
        <div class="cells" role="group" aria-label="Card kind">
          <button
            v-for="k in KIND_FILTERS"
            :key="k.value"
            type="button"
            class="cell"
            :aria-pressed="kindFilter === k.value"
            @click="kindFilter = k.value"
          >
            {{ k.label }}
          </button>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <span v-if="settledCount" class="badge badge-st-done">{{ settledCount }} settled</span>
        <template v-if="queue.length">
          <div class="flex items-center gap-1" role="group" aria-label="Queue navigation">
            <button type="button" class="btn btn-quiet px-2" :disabled="activeIndex <= 0" title="Previous card (←)" @click="step(-1)">
              <IconArrowLeft class="h-4 w-4" aria-hidden="true" />Prev
            </button>
            <span class="ident px-1.5 text-xs text-muted">{{ activeIndex + 1 }} / {{ queue.length }}</span>
            <button type="button" class="btn btn-quiet px-2" :disabled="activeIndex >= queue.length - 1" title="Next card (→)" @click="step(1)">
              Next<IconArrowRight class="h-4 w-4" aria-hidden="true" />
            </button>
          </div>
          <router-link
            v-if="card"
            class="btn btn-quiet px-2"
            :to="{ name: 'card', params: { slug: card.project, number: card.number } }"
            title="Open full card page (o)"
          >
            <IconMaximize class="h-4 w-4" aria-hidden="true" />Open as page
          </router-link>
        </template>
      </div>

      <div v-if="queue.length > 1" class="flex w-full items-center gap-1.5 overflow-x-auto border-t border-line pt-2 whitespace-nowrap">
        <button
          v-for="(item, idx) in queue"
          :key="itemKey(item)"
          type="button"
          class="inline-flex h-6 cursor-pointer items-center gap-1 rounded-[var(--radius-control)] border px-2 font-mono text-xs"
          :class="idx === activeIndex ? 'border-accent bg-sunken font-semibold text-fg' : 'border-line text-muted hover:text-fg'"
          :aria-current="idx === activeIndex ? 'true' : undefined"
          @click="goToIndex(idx)"
        >
          #{{ item.number }}
        </button>
      </div>
    </header>

    <ErrorBanner :error="queueError" :retry="() => void loadQueue(false)" />
    <LoadState :loading="queueLoading && !queue.length" />

    <div v-if="!queueLoading && !queue.length && !queueError" class="panel space-y-3 p-8 text-center">
      <h1 class="page-title">All caught up</h1>
      <p class="meta">Nothing is awaiting your decision or answer in this scope.</p>
      <div class="flex flex-wrap justify-center gap-2">
        <router-link v-if="projects.current" class="btn" :to="{ name: 'project', params: { slug: projects.current } }">Go to Board</router-link>
        <router-link class="btn btn-quiet" :to="{ name: 'decisions' }">Open Decisions</router-link>
      </div>
    </div>

    <template v-else-if="queue.length">
      <ErrorBanner :error="cardError" :retry="() => void loadActiveCard(false)" />
      <LoadState :loading="cardLoading && !card" />

      <article v-if="card" class="space-y-4">
        <header class="space-y-1.5 px-1">
          <router-link
            v-if="card.parent"
            class="lnk inline-flex max-w-full items-center gap-1.5 text-sm text-muted"
            :to="{ name: 'card', params: { slug: card.project, number: card.parent } }"
          >
            <IconCornerLeftUp class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            <span class="truncate">Story <span class="ident">#{{ card.parent }}</span>{{ storyTitle ? ' ' + storyTitle : '' }}</span>
          </router-link>
          <div class="flex flex-wrap items-center gap-2 text-xs">
            <span class="ident text-sm text-fg">#{{ card.number }}</span>
            <KindBadge :kind="card.kind" />
            <span class="badge font-mono">{{ card.project }}</span>
            <ForPersonBadge v-if="card.for_person" />
            <span class="meta">by <ActorName :who="card.created_by" /></span>
          </div>
          <h1 class="detail-title">{{ card.title }}</h1>
        </header>

        <CardBody :card="card" @pick-choice="stageChoice" @toggle-flag="toggleFlag" @page-loaded="pageHtml = $event" />

        <ForPersonClear v-if="isQuestion && card.for_person" :card="card" @changed="loadActiveCard(false)" />

        <!-- Question staging controls -->
        <section v-if="isQuestion" class="space-y-3 border-t border-line pt-4" aria-label="Answer staging">
          <div v-if="card.question?.choices?.length" class="space-y-1.5">
            <h2 class="h2 mb-0">Choices (staged before confirming)</h2>
            <div class="flex flex-wrap gap-2">
              <button
                v-for="(choice, i) in card.question.choices"
                :key="choice"
                type="button"
                class="btn"
                :class="answerText.trim() === choice ? 'btn-primary' : ''"
                :aria-pressed="answerText.trim() === choice"
                :disabled="busy"
                @click="answerText = choice"
              >
                <kbd v-if="i < 5" class="kbd">{{ i + 1 }}</kbd>{{ choice }}
              </button>
            </div>
          </div>
          <div class="space-y-1.5">
            <label for="review-answer" class="label">{{ card.question?.choices?.length ? 'Or write your own answer' : 'Answer' }}</label>
            <textarea
              id="review-answer"
              v-model="answerText"
              class="field"
              rows="3"
              aria-describedby="review-answer-hint"
              @keydown="onAnswerKeydown"
            ></textarea>
            <MarkdownHint id="review-answer-hint">Ctrl+Enter confirms.</MarkdownHint>
            <label class="flex items-center gap-2 text-sm">
              <input v-model="recordAsDecision" type="checkbox" /> Record as decision
            </label>
          </div>
        </section>

        <!-- Decision clause flagging controls -->
        <DecisionClauseReview
          v-if="isDecision"
          :card="card"
          :page-html="pageHtml"
          :external-toggle="flagToggle"
          hide-submit
          @staged="decisionStaged = $event"
        />

        <!-- Optional collapsed context drawers -->
        <details v-if="card.attachments?.length" class="panel px-4 py-2.5">
          <summary class="h2 mb-0 cursor-pointer hover:text-fg">Attachments ({{ card.attachments.length }})</summary>
          <div class="mt-3">
            <CardAttachments :slug="card.project" :number="card.number" :attachments="card.attachments" @changed="loadActiveCard(false)" />
          </div>
        </details>

        <details v-if="card.blocked_by?.length || card.links?.length" class="panel px-4 py-2.5">
          <summary class="h2 mb-0 cursor-pointer hover:text-fg">
            Links &amp; blockers ({{ (card.blocked_by?.length ?? 0) + (card.links?.length ?? 0) }})
          </summary>
          <ul class="mt-2.5 space-y-1.5 text-sm">
            <li v-for="b in card.blocked_by ?? []" :key="`b-${b.number}`" class="flex flex-wrap items-center gap-2">
              <span class="meta">blocked by</span>
              <router-link class="lnk" :to="{ name: 'card', params: { slug: card.project, number: b.number } }">
                <span class="ident">#{{ b.number }}</span> {{ b.title }}
              </router-link>
              <StatusBadge :status="b.status" />
            </li>
            <li v-for="l in card.links ?? []" :key="`${l.kind}-${l.direction}-${l.project ?? card.project}-${l.number}`" class="flex flex-wrap items-center gap-2">
              <span class="meta">{{ l.kind }}</span>
              <router-link class="lnk" :to="{ name: 'card', params: { slug: l.project ?? card.project, number: l.number } }">
                <span class="ident">#{{ l.number }}</span> {{ l.title }}
              </router-link>
              <StatusBadge :status="l.status" />
            </li>
          </ul>
        </details>

        <details class="panel px-4 py-2.5">
          <summary class="h2 mb-0 cursor-pointer hover:text-fg">Comments</summary>
          <div class="mt-3">
            <CardComments :slug="card.project" :number="card.number" />
          </div>
        </details>
      </article>
    </template>

    <!-- Sticky Bottom Verdict Bar -->
    <footer v-if="card" class="sticky bottom-0 z-20 -mx-1 bg-canvas pt-2 pb-3">
      <div class="float space-y-2.5 px-4 py-3">
        <ErrorBanner :error="actionError" />
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <span class="text-xs font-semibold text-muted">Action on confirm:</span>
            <span class="text-xs font-medium text-fg">{{ verdictPreview }}</span>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span class="mr-1 hidden items-center gap-1.5 text-xs text-muted md:inline-flex">
              <kbd class="kbd">←</kbd><kbd class="kbd">→</kbd> flip
              <kbd class="kbd">1</kbd>–<kbd class="kbd">5</kbd> {{ isDecision ? 'flag' : 'pick' }}
              <kbd class="kbd">a</kbd> confirm
              <kbd class="kbd">s</kbd> skip
            </span>
            <button type="button" class="btn" :disabled="busy || queue.length <= 1" @click="skip">Skip</button>
            <button
              type="button"
              :class="isRejectMode ? 'btn btn-danger' : 'btn btn-primary'"
              :disabled="!canConfirm"
              @click="confirm"
            >
              <IconX v-if="isRejectMode" class="h-4 w-4" aria-hidden="true" />
              <IconCheck v-else class="h-4 w-4" aria-hidden="true" />
              {{ confirmLabel }}
            </button>
          </div>
        </div>
        <div v-if="isDecision && decisionStaged.comment" class="border-t border-line pt-2">
          <p class="mb-1 text-xs font-semibold text-muted">Comment posted with rejection (wakes the agent to revise &amp; re-propose):</p>
          <pre class="overflow-x-auto whitespace-pre-wrap bg-sunken px-3 py-2 font-mono text-xs text-fg">{{ decisionStaged.comment }}</pre>
        </div>
      </div>
    </footer>
  </div>
</template>
