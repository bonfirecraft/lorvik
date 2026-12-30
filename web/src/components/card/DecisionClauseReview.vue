<script setup lang="ts">
import { computed, nextTick, reactive, ref, useId, watch } from 'vue'
import { useAction } from '../../composables/useAction'
import { ApiError, api } from '../../lib/api'
import { extractDecisionClauses, formatFlaggedFeedback, shortRejectionNote } from '../../lib/decisionClauses'
import type { Card } from '../../lib/types'
import ErrorBanner from '../ErrorBanner.vue'
import IconFlag from '~icons/lucide/flag'

export interface StagedDecisionFeedback {
  hasFlags: boolean
  flaggedIds: number[]
  comment: string
  summary: string
}

const props = defineProps<{
  card: Card
  pageHtml?: string
  externalToggle?: { id: string; seq: number } | null
  hideSubmit?: boolean
}>()

const emit = defineEmits<{
  changed: []
  staged: [payload: StagedDecisionFeedback]
}>()

const uid = useId()
const clauses = computed(() => extractDecisionClauses(props.card.body, props.pageHtml))
const flagged = ref<Set<number>>(new Set())
const reasons = reactive<Record<number, string>>({})
const generalNote = ref('')
const showGeneralNote = ref(false)
const { busy, error, run } = useAction()

function clearReasons(): void {
  for (const key of Object.keys(reasons)) delete reasons[Number(key)]
}

function reset(): void {
  flagged.value = new Set()
  clearReasons()
  generalNote.value = ''
  showGeneralNote.value = false
}

watch(() => [props.card.id, props.card.version], reset)

const flaggedIds = computed(() => [...flagged.value].sort((a, b) => a - b))
const comment = computed(() => formatFlaggedFeedback(flaggedIds.value, reasons, generalNote.value))
const summary = computed(() => shortRejectionNote(flaggedIds.value, generalNote.value))
const staged = computed<StagedDecisionFeedback>(() => ({
  hasFlags: flaggedIds.value.length > 0,
  flaggedIds: flaggedIds.value,
  comment: comment.value,
  summary: summary.value,
}))

watch(staged, (val) => emit('staged', val), { immediate: true })

function reasonInputId(id: number): string {
  return `${uid}-reason-${id}`
}

function generalInputId(): string {
  return `${uid}-general`
}

function toggleClause(id: number): void {
  const next = new Set(flagged.value)
  const turningOn = !next.has(id)
  if (turningOn) next.add(id)
  else next.delete(id)
  flagged.value = next
  if (turningOn) {
    void nextTick(() => document.getElementById(reasonInputId(id))?.focus())
  }
}

watch(
  () => props.externalToggle?.seq,
  () => {
    const raw = props.externalToggle?.id
    if (!raw) return
    const n = Number.parseInt(raw, 10)
    if (Number.isInteger(n) && n > 0 && clauses.value.some((c) => c.id === n)) {
      toggleClause(n)
    } else {
      showGeneralNote.value = true
      void nextTick(() => document.getElementById(generalInputId())?.focus())
    }
  },
)

function setReason(id: number, e: Event): void {
  reasons[id] = (e.target as HTMLTextAreaElement).value
}

async function rejectWithFeedback(): Promise<void> {
  if (!comment.value) return
  let transitioned = false
  await run(
    async () => {
      // Transition first so a 409 version conflict never leaves an orphan comment.
      await api.transition(props.card.project, props.card.number, {
        version: props.card.version,
        status: 'dropped',
        drop_reason: 'rejected',
        note: summary.value || undefined,
      })
      transitioned = true
      await api.createComment(props.card.project, props.card.number, comment.value)
      reset()
      emit('changed')
    },
    {
      onError: (e) => {
        if (transitioned || (e instanceof ApiError && e.isConflict)) emit('changed')
      },
    },
  )
}
</script>

<template>
  <section class="space-y-3 border-t border-line pt-4" aria-label="Decision clause review">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="space-y-0.5">
        <h2 class="h2 mb-0">
          {{ clauses.length ? `Clause review (${clauses.length})` : 'Revision feedback' }}
        </h2>
        <p class="meta">
          {{
            clauses.length
              ? 'Flag any clause that needs rework. Rejection posts the flagged reasons as a comment for the agent.'
              : 'Add what should change before rejecting, so the agent knows what to revise.'
          }}
        </p>
      </div>
      <div v-if="clauses.length" class="flex items-center gap-2 text-xs">
        <span class="badge badge-st-done">{{ clauses.length - flaggedIds.length }} ok</span>
        <span v-if="flaggedIds.length" class="badge badge-st-working">{{ flaggedIds.length }} flagged</span>
      </div>
    </div>

    <div v-if="clauses.length" class="space-y-2">
      <div
        v-for="clause in clauses"
        :key="clause.id"
        class="panel px-3.5 py-2.5"
        :class="flagged.has(clause.id) ? 'row-flagged' : ''"
      >
        <div class="flex flex-wrap items-center gap-2.5">
          <span class="ident w-5 shrink-0 text-xs text-muted">{{ clause.id }}.</span>
          <span class="min-w-[12rem] flex-1 text-sm font-medium text-fg">{{ clause.text }}</span>
          <button
            type="button"
            class="btn h-7 px-2.5 text-xs"
            :class="flagged.has(clause.id) ? 'border-fg bg-fg text-canvas' : ''"
            :aria-pressed="flagged.has(clause.id)"
            @click="toggleClause(clause.id)"
          >
            <IconFlag class="h-3.5 w-3.5" aria-hidden="true" />
            {{ flagged.has(clause.id) ? 'Flagged' : 'Flag' }}
          </button>
        </div>
        <div v-if="flagged.has(clause.id)" class="mt-2.5 ml-7 space-y-1 border-t border-line pt-2">
          <label :for="reasonInputId(clause.id)" class="label">
            Why are you flagging clause #{{ clause.id }}? What should change instead?
          </label>
          <textarea
            :id="reasonInputId(clause.id)"
            class="field"
            rows="2"
            :value="reasons[clause.id] ?? ''"
            placeholder="Describe what should change before accepting this clause."
            @input="setReason(clause.id, $event)"
          ></textarea>
        </div>
      </div>
    </div>

    <div class="space-y-1.5">
      <button
        v-if="clauses.length && !showGeneralNote && !generalNote"
        type="button"
        class="btn-link"
        @click="showGeneralNote = true"
      >
        Add revision note
      </button>
      <template v-if="!clauses.length || showGeneralNote || generalNote">
        <label :for="generalInputId()" class="label">
          {{ clauses.length ? 'Additional revision note (optional)' : 'Revision note for rejection' }}
        </label>
        <textarea
          :id="generalInputId()"
          v-model="generalNote"
          class="field"
          rows="2"
          placeholder="Say what needs to change so the agent can revise and re-propose."
        ></textarea>
      </template>
    </div>

    <template v-if="!hideSubmit">
      <div v-if="comment" class="space-y-1">
        <p class="text-xs font-semibold text-muted">Comment posted with rejection:</p>
        <pre class="overflow-x-auto whitespace-pre-wrap bg-sunken px-3 py-2 font-mono text-xs text-fg">{{ comment }}</pre>
      </div>
      <div v-if="comment" class="flex flex-wrap items-center gap-2">
        <button type="button" class="btn btn-danger" :disabled="busy" @click="rejectWithFeedback">
          Reject &amp; post feedback
        </button>
      </div>
      <ErrorBanner :error="error" />
    </template>
  </section>
</template>
