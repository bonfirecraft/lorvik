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
let loadSeq = 0

const projectParam = computed(() => (scope.value === 'project' && projects.current ? projects.current : 'all'))
const scopeQuery = computed(() => (scope.value === 'all' ? { scope: 'all' } : {}))

const maxActivity = computed(() => {
  const days = pulse.value?.daily_activity ?? []
  return Math.max(1, ...days.map((d) => Math.max(d.completed, d.human_asks)))
})

const totalDailyCompleted = computed(() => (pulse.value?.daily_activity ?? []).reduce((sum, d) => sum + d.completed, 0))
const totalDailyAsks = computed(() => (pulse.value?.daily_activity ?? []).reduce((sum, d) => sum + d.human_asks, 0))
const hasRadarItems = computed(
  () => (pulse.value?.stalled_claim_cards.length ?? 0) > 0 || (pulse.value?.thrashing_cards.length ?? 0) > 0,
)

function barHeightPct(value: number): string {
  if (value <= 0) return '0%'
  return `${Math.max(10, Math.round((value / maxActivity.value) * 100))}%`
}

function gateColor(state?: CardStatus): string {
  return state ? verifyGateSwatchVar(verifyGateState({ status: state }, 0)) : 'var(--color-muted)'
}

async function load(): Promise<void> {
  const seq = ++loadSeq
  loading.value = true
  try {
    const next = await api.pulse(projectParam.value, selectedWindow.value)
    if (seq !== loadSeq) return
    pulse.value = next
    error.value = null
  } catch (e) {
    if (seq !== loadSeq) return
    error.value = e
  } finally {
    if (seq === loadSeq) loading.value = false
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
  <div class="page max-w-6xl">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="page-title">Pulse</h1>
        <p class="meta">Operational flow health, wait bottlenecks, stalled claims, and story timelines.</p>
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
          <p class="mt-1 font-mono text-2xl font-semibold tabular-nums">{{ pulse.summary.cards_completed }}</p>
          <p class="meta">{{ pulse.summary.stories_completed }} stories</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Median cycle</p>
          <p class="mt-1 font-mono text-2xl font-semibold tabular-nums">{{ formatHours(pulse.summary.median_cycle_hours) }}</p>
          <p class="meta">tasks, start to done</p>
        </div>
        <router-link
          class="panel block p-3 no-underline transition-colors hover:border-fg hover:bg-sunken"
          :to="{ name: 'review', query: { kind: 'question', ...scopeQuery } }"
          title="Open awaiting questions in Review Deck"
        >
          <p class="meta">Question latency</p>
          <p class="mt-1 font-mono text-2xl font-semibold text-fg tabular-nums">{{ formatHours(pulse.summary.median_question_hours) }}</p>
          <p class="meta text-accent">{{ pulse.open_questions }} open now</p>
        </router-link>
        <div class="panel p-3">
          <p class="meta">Claim expiry</p>
          <p class="mt-1 font-mono text-2xl font-semibold tabular-nums">{{ formatPct(pulse.summary.claim_expiry_rate_pct) }}</p>
          <p class="meta">{{ pulse.stalled_claims }} stalled (&gt;2h)</p>
        </div>
        <div class="panel p-3">
          <p class="meta">Reopens</p>
          <p class="mt-1 font-mono text-2xl font-semibold tabular-nums">{{ pulse.summary.reopen_count }}</p>
          <p class="meta">{{ pulse.summary.bugs_filed }} bugs filed</p>
        </div>
        <router-link
          class="panel block p-3 no-underline transition-colors hover:border-fg hover:bg-sunken"
          :to="{ name: 'review', query: { kind: 'decision', ...scopeQuery } }"
          title="Open proposed decisions in Review Deck"
        >
          <p class="meta">Open decisions</p>
          <p class="mt-1 font-mono text-2xl font-semibold text-fg tabular-nums">{{ pulse.decisions_open }}</p>
          <p class="meta text-accent">{{ pulse.summary.human_attention_events }} human asks</p>
        </router-link>
      </section>

      <div class="grid gap-4 lg:grid-cols-2">
        <section class="panel space-y-2.5 p-4" aria-label="Where time goes">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="h2 mb-0">Where time goes</h2>
            <div class="flex flex-wrap items-center gap-3 text-xs text-muted">
              <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-accent"></span> Active {{ formatPct(pulse.summary.active_share_pct) }}</span>
              <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-st-backlog"></span> Queued {{ formatPct(pulse.summary.waiting_share_pct) }}</span>
              <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-question"></span> Awaiting human / waiting {{ formatPct(pulse.summary.blocked_share_pct) }}</span>
            </div>
          </div>
          <div class="flex h-3 w-full overflow-hidden bg-sunken">
            <div class="h-full bg-accent" :style="{ width: `${pulse.summary.active_share_pct}%` }"></div>
            <div class="h-full bg-st-backlog" :style="{ width: `${pulse.summary.waiting_share_pct}%` }"></div>
            <div class="h-full bg-question" :style="{ width: `${pulse.summary.blocked_share_pct}%` }"></div>
          </div>
          <p class="meta">Excludes parked backlog items and story containers so flow shares reflect real work and wait time.</p>
        </section>

        <section v-if="pulse.daily_activity.length" class="panel space-y-2.5 p-4" aria-label="Throughput and human asks">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="h2 mb-0">Throughput vs human asks</h2>
            <div class="flex flex-wrap items-center gap-3 text-xs text-muted">
              <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-accent"></span> Done ({{ totalDailyCompleted }})</span>
              <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-question"></span> Asks ({{ totalDailyAsks }})</span>
            </div>
          </div>
          <div class="flex h-16 items-end gap-1 border-b border-line pt-1">
            <div
              v-for="day in pulse.daily_activity"
              :key="day.date"
              class="flex h-full min-w-0 flex-1 items-end justify-center gap-px"
              :title="`${day.date}: ${day.completed} completed, ${day.human_asks} human asks`"
            >
              <div class="w-1/2 max-w-2.5 bg-accent" :style="{ height: barHeightPct(day.completed) }"></div>
              <div class="w-1/2 max-w-2.5 bg-question" :style="{ height: barHeightPct(day.human_asks) }"></div>
            </div>
          </div>
          <div class="flex items-center justify-between font-mono text-2xs text-muted tabular-nums">
            <span>{{ pulse.daily_activity[0]?.date }}</span>
            <span>{{ pulse.daily_activity[pulse.daily_activity.length - 1]?.date }}</span>
          </div>
        </section>
      </div>

      <section v-if="scope === 'all' && pulse.projects.length > 1" class="panel space-y-2 p-4" aria-label="Projects breakdown">
        <h2 class="h2 mb-0">Projects</h2>
        <div class="overflow-x-auto">
          <table class="w-full border-collapse text-sm">
            <thead>
              <tr class="border-b-2 border-fg text-left text-xs text-muted">
                <th class="py-1.5 pr-3 font-medium">Project</th>
                <th class="px-2 py-1.5 text-right font-medium">Working</th>
                <th class="px-2 py-1.5 text-right font-medium">Awaiting you</th>
                <th class="px-2 py-1.5 text-right font-medium">Completed</th>
                <th class="py-1.5 pl-2 text-right font-medium">Thrashing</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-line">
              <tr v-for="pr in pulse.projects" :key="pr.slug">
                <td class="py-1.5 pr-3">
                  <router-link class="lnk font-medium" :to="{ name: 'project', params: { slug: pr.slug } }">{{ pr.name }}</router-link>
                  <span class="meta ident ml-2">{{ pr.slug }}</span>
                </td>
                <td class="px-2 py-1.5 text-right font-mono tabular-nums">{{ pr.working }}</td>
                <td class="px-2 py-1.5 text-right font-mono tabular-nums" :class="pr.awaiting_human ? 'font-semibold text-question' : 'text-muted'">{{ pr.awaiting_human }}</td>
                <td class="px-2 py-1.5 text-right font-mono tabular-nums">{{ pr.completed }}</td>
                <td class="py-1.5 pl-2 text-right font-mono tabular-nums" :class="pr.thrashing ? 'font-semibold text-danger' : 'text-muted'">{{ pr.thrashing }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <div class="grid gap-4 lg:grid-cols-2">
        <section class="panel space-y-2 p-4" aria-label="Thrashing and stalled radar">
          <h2 class="h2 mb-0">Thrashing &amp; stalled radar</h2>
          <p v-if="!hasRadarItems" class="meta">No stalled claims or thrashing cards in this window.</p>
          <ul v-else class="list">
            <li
              v-for="sc in pulse.stalled_claim_cards"
              :key="`stall-${sc.project}-${sc.number}`"
              class="list-row flex-wrap items-center justify-between gap-2"
            >
              <div class="min-w-0">
                <CardLink :slug="sc.project" :number="sc.number" class="lnk font-medium" @open="panel.open(sc.project, sc.number)">
                  <span class="ident">#{{ sc.number }}</span> {{ sc.title }}
                </CardLink>
                <p class="meta">
                  Stalled claim by <ActorName :who="sc.holder" /><template v-if="sc.session"> ({{ sc.session }})</template>
                  <span v-if="scope === 'all'" class="ident ml-1.5">{{ sc.project }}</span>
                </p>
              </div>
              <span class="badge badge-st-working ident shrink-0">{{ formatHours(sc.hours) }}</span>
            </li>
            <li
              v-for="tc in pulse.thrashing_cards"
              :key="`thrash-${tc.project}-${tc.number}`"
              class="list-row flex-wrap items-center justify-between gap-2"
            >
              <div class="min-w-0">
                <CardLink :slug="tc.project" :number="tc.number" class="lnk font-medium" @open="panel.open(tc.project, tc.number)">
                  <span class="ident">#{{ tc.number }}</span> {{ tc.title }}
                </CardLink>
                <p class="meta">
                  {{ tc.reason }}
                  <span v-if="scope === 'all'" class="ident ml-1.5">{{ tc.project }}</span>
                </p>
              </div>
              <StatusBadge :status="tc.status" />
            </li>
          </ul>
        </section>

        <section class="panel space-y-2 p-4" aria-label="Actor scorecard">
          <h2 class="h2 mb-0">Agent &amp; actor scorecard</h2>
          <p v-if="!pulse.actor_scorecard.length" class="meta">No completed or active actor metrics yet.</p>
          <div v-else class="overflow-x-auto">
            <table class="w-full border-collapse text-sm">
              <thead>
                <tr class="border-b-2 border-fg text-left text-xs text-muted">
                  <th class="py-1.5 pr-3 font-medium">Actor</th>
                  <th class="px-1.5 py-1.5 text-right font-medium">Done</th>
                  <th class="px-1.5 py-1.5 text-right font-medium">Asked</th>
                  <th class="px-1.5 py-1.5 text-right font-medium">Expired</th>
                  <th class="px-1.5 py-1.5 text-right font-medium">Reopen</th>
                  <th class="py-1.5 pl-1.5 text-right font-medium">Cycle</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-line">
                <tr v-for="ac in pulse.actor_scorecard" :key="`${ac.actor.kind}-${ac.actor.id}`">
                  <td class="whitespace-nowrap py-1.5 pr-3">
                    <ActorName :who="ac.actor" />
                    <span v-if="ac.harness" class="badge badge-tight ml-1.5">{{ ac.harness }}</span>
                  </td>
                  <td class="px-1.5 py-1.5 text-right font-mono font-medium tabular-nums">{{ ac.completed }}</td>
                  <td class="px-1.5 py-1.5 text-right font-mono text-muted tabular-nums">{{ ac.questions_asked }}</td>
                  <td class="px-1.5 py-1.5 text-right font-mono tabular-nums" :class="ac.expired_claims ? 'text-danger' : 'text-muted'">{{ ac.expired_claims }}</td>
                  <td class="px-1.5 py-1.5 text-right font-mono tabular-nums" :class="ac.reopened ? 'text-danger' : 'text-muted'">{{ ac.reopened }}</td>
                  <td class="py-1.5 pl-1.5 text-right font-mono text-muted tabular-nums">{{ formatHours(ac.median_cycle_hours) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <section class="panel space-y-3 p-4" aria-label="Story timelines">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="h2 mb-0">Story timelines</h2>
          <div class="flex flex-wrap items-center gap-3 text-xs text-muted">
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-st-backlog"></span> Ready</span>
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-accent"></span> Working</span>
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-question"></span> Waiting</span>
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-accent-2"></span> Verify</span>
            <span class="inline-flex items-center gap-1.5"><span class="inline-block h-2.5 w-2.5 bg-st-done"></span> Done</span>
          </div>
        </div>
        <p v-if="!pulse.story_timelines.length" class="meta">No stories active in this window.</p>
        <ul v-else class="space-y-3">
          <li v-for="st in pulse.story_timelines" :key="`${st.project}-${st.number}`" class="space-y-1">
            <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
              <div class="flex min-w-0 items-center gap-2">
                <CardLink :slug="st.project" :number="st.number" class="lnk truncate font-medium" @open="panel.open(st.project, st.number)">
                  <span class="ident">#{{ st.number }}</span> {{ st.title }}
                </CardLink>
                <span v-if="scope === 'all'" class="badge badge-tight ident shrink-0">{{ st.project }}</span>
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
              <span class="meta ident shrink-0 tabular-nums">
                <template v-if="st.total_children">{{ st.done_children }}/{{ st.total_children }} · </template>{{ formatHours(st.total_hours) }}
              </span>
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
