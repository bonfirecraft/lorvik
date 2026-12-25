<script setup lang="ts">
import { computed } from 'vue'
import { useAction } from '../../composables/useAction'
import { api } from '../../lib/api'
import { isClosed } from '../../lib/cards'
import { canIn } from '../../lib/roles'
import ErrorBanner from '../ErrorBanner.vue'
import StatusBadge from '../StatusBadge.vue'
import type { Card, CardBrief } from '../../lib/types'
import IconShieldCheck from '~icons/lucide/shield-check'

const props = defineProps<{
  story: Card
  children: CardBrief[]
}>()
const emit = defineEmits<{ changed: [] }>()

const { busy, error, run } = useAction()
const canCreate = computed(() => !isClosed(props.story.status) && canIn(props.story.project, 'member'))

const verifyTask = computed(() => {
  const open = props.children.find((c) => c.verify && !isClosed(c.status))
  if (open) return open
  return props.children.find((c) => c.verify && c.status === 'done')
})
const openSiblings = computed(() => props.children.filter((c) => !c.verify && !isClosed(c.status)))

const gateState = computed<'none' | 'waiting' | 'unlocked' | 'working' | 'passed'>(() => {
  const v = verifyTask.value
  if (!v) return 'none'
  if (v.status === 'done') return 'passed'
  if (v.status === 'working') return 'working'
  if (openSiblings.value.length > 0) return 'waiting'
  return 'unlocked'
})

async function addVerifyGate(): Promise<void> {
  await run(async () => {
    await api.createCard(props.story.project, {
      kind: 'task',
      title: `Verify: ${props.story.title}`,
      parent: props.story.number,
      status: 'ready',
      verify: true,
    })
    emit('changed')
  })
}
</script>

<template>
  <section class="panel p-3" aria-label="Story verification gate">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex min-w-0 items-center gap-2">
        <IconShieldCheck class="h-4 w-4 shrink-0 text-muted" aria-hidden="true" />
        <span class="text-sm font-medium">Verification gate</span>
        <template v-if="verifyTask">
          <router-link class="lnk ident text-sm" :to="{ name: 'card', params: { slug: story.project, number: verifyTask.number } }">
            #{{ verifyTask.number }}
          </router-link>
          <StatusBadge :status="verifyTask.status" />
        </template>
      </div>

      <button v-if="gateState === 'none' && canCreate" type="button" class="btn" :disabled="busy" @click="addVerifyGate">
        Add verify gate
      </button>
    </div>

    <p v-if="gateState === 'waiting'" class="meta mt-1.5">
      Queued — unlocks automatically when {{ openSiblings.length }} remaining task{{ openSiblings.length === 1 ? '' : 's' }} close.
    </p>
    <p v-else-if="gateState === 'unlocked'" class="meta mt-1.5">
      All sibling tasks are closed. Ready to run the verification gate.
    </p>
    <p v-else-if="gateState === 'working'" class="meta mt-1.5">
      Verification is currently running on #{{ verifyTask?.number }}.
    </p>
    <p v-else-if="gateState === 'passed'" class="meta mt-1.5">
      Verification gate passed.
    </p>
    <p v-else class="meta mt-1.5">
      No verification gate attached yet. Add one to run a final check automatically once all story tasks close.
    </p>

    <ErrorBanner :error="error" class="mt-2" />
  </section>
</template>
