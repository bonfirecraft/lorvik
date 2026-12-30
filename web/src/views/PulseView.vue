<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import ActorName from '../components/ActorName.vue'
import CardLink from '../components/card/CardLink.vue'
import CardPanel from '../components/card/CardPanel.vue'
import ErrorBanner from '../components/ErrorBanner.vue'
import LoadState from '../components/LoadState.vue'
import ScopeSelect from '../components/ScopeSelect.vue'
import StatusBadge from '../components/StatusBadge.vue'
import { useCardPanel } from '../composables/useCardPanel'
import { useEventRefresh } from '../composables/useEventRefresh'
import { useListScope } from '../composables/useListScope'
import { api } from '../lib/api'
import { projects } from '../lib/projects'
import { formatHours, formatPct, segmentClass } from '../lib/pulseFormat'
import { verifyGateSwatchVar, verifyGateState } from '../lib/verifyGate'
import type { CardStatus, Pulse, PulseWindow } from '../lib/types'
import IconShieldCheck from '~icons/lucide/shield-check'

const WINDOWS: PulseWindow[] = ['24h', '7d', '30d', '90d']

const selectedWindow = ref<PulseWindow>('7d')
const scope = useListScope()
const panel = useCardPanel()
const pulse = ref<Pulse | null>(null)
const loading = ref(true)
const error = ref<unknown>(null)

const projectParam = computed(() => (scope.value === 'project' && projects.current ? projects.current : 'all'))

function gateColor(state?: CardStatus): string {
  return state ? verifyGateSwatchVar(verifyGateState({ status: state }, 0)) : 'var(--color-muted)'
}

async function load(): Promise<void> {
  loading.value = true
  try {
    pulse.value = await api.pulse(projectParam.value, selectedWindow.value)
    error.value = null
  } catch (e) {
    error.value = e
  } finally {
    loading.value = false
  }
}

watch([selectedWindow, scope, () => projects.current], () => void load())
useEventRefresh({
  slug: () => '',
  source: () => [],
  match: (e) => e.type.startsWith('card.'),
  reload: () => void load(),
  delay: 400,
})
onMounted(() => void load())
</script>

<template>
  <div class="page">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="page-title">Pulse</h1>
        <p class="meta">Operational flow health, wait bottlenecks, thrashing radar, and story timelines.</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <ScopeSelect v-model="scope" />
        <div class="cells" role="group" aria-label="Time window">
          <button
            v-for="w in WINDOWS"
            :key="w"
            type="button"
            class="cell"
            :aria-pressed="selectedWindow === w"
            @click="selectedWindow = w"
          >
            {{ w }}
          </button>
        </div>
      </div>
    </header>

    <ErrorBanner :error="error" :retry="load" />
    <LoadState :loading="loading && !pulse" />

    <template v-if="pulse">
      <section class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6" aria-label="Summary KPIs">
        <div class="panel p-3">
          <p class="meta">Completed</p>
          <p class="mt-1 text-2xl font-semibold">{{ pulse.summary.cards_completed }}</p>
          <p class="meta">{{ pulse.summary.stories_completed }} stories</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Median cycle</p>
          <p class="mt-1 text-2xl font-semibold">{{ formatHours(pulse.summary.median_cycle_hours) }}</p>
          <p class="meta">start to done</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Question latency</p>
          <p class="mt-1 text-2xl font-semibold">{{ formatHours(pulse.summary.median_question_hours) }}</p>
          <p class="meta">{{ pulse.open_questions }} open now</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Claim expiry</p>
          <p class="mt-1 text-2xl font-semibold">{{ formatPct(pulse.summary.claim_expiry_rate_pct) }}</p>
          <p class="meta">{{ pulse.stalled_claims }} stalled</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Reopens</p>
          <p class="mt-1 text-2xl font-semibold">{{ pulse.summary.reopen_count }}</p>
          <p class="meta">{{ pulse.summary.bugs_filed }} bugs filed</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Open decisions</p>
          <p class="mt-1 text-2xl font-semibold">{{ pulse.decisions_open }}</p>
          <p class="meta">{{ pulse.summary.human_attention_events }} human asks</p>
        </div>
      </section>

      <section class="panel space-y-2 p-4" aria-label="Where time goes">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="h2 mb-0">Where time goes</h2>
          <div class="flex flex-wrap items-center gap-3 text-xs text-muted">
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-accent"></span> Active {{ formatPct(pulse.summary.active_share_pct) }}</span>
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-st-backlog"></span> Queued {{ formatPct(pulse.summary.waiting_share_pct) }}</span>
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-question"></span> Blocked/Waiting {{ formatPct(pulse.summary.blocked_share_pct) }}</span>
          </div>
        </div>
        <div class="flex h-3 w-full overflow-hidden bg-sunken">
          <div class="h-full bg-accent" :style="{ width: `${pulse.summary.active_share_pct}%` }"></div>
          <div class="h-full bg-st-backlog" :style="{ width: `${pulse.summary.waiting_share_pct}%` }"></div>
          <div class="h-full bg-question" :style="{ width: `${pulse.summary.blocked_share_pct}%` }"></div>
        </div>
      </section>

      <div class="grid gap-6 lg:grid-cols-2">
        <section class="panel space-y-2 p-4" aria-label="Thrashing cards">
          <h2 class="h2 mb-0">Thrashing &amp; stalled radar</h2>
          <p v-if="!pulse.thrashing_cards.length" class="meta">No thrashing cards detected in this window.</p>
          <ul v-else class="list">
            <li v-for="tc in pulse.thrashing_cards" :key="`${tc.project}-${tc.number}`" class="list-row flex-wrap items-center justify-between gap-2">
              <div class="min-w-0">
                <CardLink :slug="tc.project" :number="tc.number" class="lnk font-medium" @open="panel.open(tc.project, tc.number)">
                  <span class="ident">#{{ tc.number }}</span> {{ tc.title }}
                </CardLink>
                <p class="meta">{{ tc.reason }}</p>
              </div>
              <StatusBadge :status="tc.status" />
            </li>
          </ul>
        </section>

        <section class="panel space-y-2 p-4" aria-label="Actor scorecard">
          <h2 class="h2 mb-0">Agent &amp; actor scorecard</h2>
          <p v-if="!pulse.actor_scorecard.length" class="meta">No completed or active actor metrics yet.</p>
          <ul v-else class="list">
            <li v-for="ac in pulse.actor_scorecard" :key="`${ac.actor.kind}-${ac.actor.id}`" class="list-row flex-wrap items-center justify-between gap-2 text-sm">
              <div class="flex items-center gap-2">
                <ActorName :who="ac.actor" />
                <span v-if="ac.harness" class="badge badge-tight">{{ ac.harness }}</span>
              </div>
              <div class="flex flex-wrap items-center gap-3 text-xs text-muted">
                <span><strong class="text-fg">{{ ac.completed }}</strong> done</span>
                <span>{{ ac.questions_asked }} asked</span>
                <span>{{ ac.expired_claims }} expired</span>
                <span>{{ ac.reopened }} reopened</span>
                <span>cycle {{ formatHours(ac.median_cycle_hours) }}</span>
              </div>
            </li>
          </ul>
        </section>
      </div>

      <section class="panel space-y-3 p-4" aria-label="Story timelines">
        <h2 class="h2 mb-0">Story timelines</h2>
        <p v-if="!pulse.story_timelines.length" class="meta">No stories active in this window.</p>
        <ul v-else class="space-y-3">
          <li v-for="st in pulse.story_timelines" :key="`${st.project}-${st.number}`" class="space-y-1">
            <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
              <div class="flex min-w-0 items-center gap-2">
                <CardLink :slug="st.project" :number="st.number" class="lnk truncate font-medium" @open="panel.open(st.project, st.number)">
                  <span class="ident">#{{ st.number }}</span> {{ st.title }}
                </CardLink>
                <StatusBadge :status="st.status" />
                <span
                  v-if="st.has_verify"
                  class="story-gate-pill shrink-0"
                  :style="{ '--vc': gateColor(st.verify_state) }"
                >
                  <span class="gate-dot" aria-hidden="true"></span>
                  <IconShieldCheck class="h-3 w-3 shrink-0" aria-hidden="true" />
                  <span class="ident">verify: {{ st.verify_state ?? 'pending' }}</span>
                </span>
              </div>
              <span class="meta">{{ formatHours(st.total_hours) }}</span>
            </div>
            <div class="flex h-2.5 w-full overflow-hidden bg-sunken">
              <div
                v-for="(seg, idx) in st.segments"
                :key="idx"
                class="h-full"
                :class="segmentClass(seg.state)"
                :style="{ width: `${seg.pct}%` }"
                :title="`${seg.state}: ${formatHours(seg.hours)} (${formatPct(seg.pct)})`"
              ></div>
            </div>
          </li>
        </ul>
      </section>
    </template>
    <CardPanel v-if="panel.number.value" :slug="panel.slug.value" :number="panel.number.value" @close="panel.close()" />
  </div>
</template>
