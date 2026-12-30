<script setup lang="ts">
import { ref } from 'vue'
import { useAction } from '../../composables/useAction'
import { ApiError, api } from '../../lib/api'
import { linkLabel } from '../../lib/gitFormat'
import ErrorBanner from '../ErrorBanner.vue'
import type { Card, ExternalLink, GitInfo } from '../../lib/types'
import IconPlus from '~icons/lucide/plus'
import IconX from '~icons/lucide/x'

const EXTERNAL_KINDS: ExternalLink['kind'][] = ['review', 'commit', 'ci', 'preview', 'other']

const props = defineProps<{ card: Card }>()
const emit = defineEmits<{ changed: []; close: [] }>()

const branch = ref(props.card.branch ?? '')
const lane = ref(props.card.lane ?? '')
const links = ref<ExternalLink[]>((props.card.git?.links ?? []).map((l) => ({ ...l })))
const draftKind = ref<ExternalLink['kind']>('review')
const draftURL = ref('')
const draftLabel = ref('')
const { busy, error, run } = useAction()

function addDraftLink(): void {
  const url = draftURL.value.trim()
  if (!url) return
  const label = draftLabel.value.trim()
  links.value.push(label ? { kind: draftKind.value, url, label } : { kind: draftKind.value, url })
  draftURL.value = ''
  draftLabel.value = ''
}

function removeLink(index: number): void {
  links.value.splice(index, 1)
}

async function save(): Promise<void> {
  const nextLinks = links.value.map((l) => ({ ...l }))
  const pendingURL = draftURL.value.trim()
  if (pendingURL) {
    const label = draftLabel.value.trim()
    nextLinks.push(label ? { kind: draftKind.value, url: pendingURL, label } : { kind: draftKind.value, url: pendingURL })
  }

  let git: GitInfo | undefined
  if (props.card.git || nextLinks.length > 0) {
    git = {
      ...(props.card.git ?? {}),
      links: nextLinks,
    }
  }

  await run(
    async () => {
      await api.updateCard(props.card.project, props.card.number, {
        version: props.card.version,
        branch: branch.value.trim(),
        lane: lane.value.trim(),
        ...(git !== undefined ? { git } : {}),
      })
      draftURL.value = ''
      draftLabel.value = ''
      emit('changed')
      emit('close')
    },
    { onError: (e) => e instanceof ApiError && e.isConflict && emit('changed') },
  )
}
</script>

<template>
  <form class="space-y-3 bg-sunken p-3" @submit.prevent="save">
    <div>
      <label class="label" for="card-branch">Branch</label>
      <input id="card-branch" v-model="branch" class="field font-mono" maxlength="200" placeholder="card-42-fix-login" />
    </div>
    <div>
      <label class="label" for="card-lane">Lane</label>
      <input id="card-lane" v-model="lane" class="field font-mono" maxlength="40" placeholder="schema, generated, goldens, web" />
      <p class="meta mt-0.5">
        No two cards in one lane are handed out at once: <code class="font-mono">lorvik next</code> skips a card whose lane has a working card.
      </p>
    </div>
    <div class="space-y-2 border-t border-line pt-2.5">
      <p class="label mb-0">External Git links</p>
      <ul v-if="links.length" class="space-y-1">
        <li v-for="(l, i) in links" :key="`${l.kind}-${l.url}-${i}`" class="flex items-center gap-2 text-xs">
          <span class="badge badge-tight shrink-0">{{ l.kind }}</span>
          <a :href="l.url" target="_blank" rel="noopener noreferrer" class="lnk min-w-0 truncate" :title="l.url">{{ linkLabel(l) }}</a>
          <button
            type="button"
            class="btn btn-quiet btn-icon ml-auto h-6 w-6 shrink-0"
            :disabled="busy"
            :aria-label="`Remove link ${linkLabel(l)}`"
            title="Remove link"
            @click="removeLink(i)"
          >
            <IconX class="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </li>
      </ul>
      <div class="flex flex-wrap items-center gap-2">
        <select v-model="draftKind" class="field field-auto" aria-label="Git link kind" :disabled="busy">
          <option v-for="k in EXTERNAL_KINDS" :key="k" :value="k">{{ k }}</option>
        </select>
        <input v-model="draftURL" type="url" class="field min-w-44 flex-1" placeholder="https://..." aria-label="Git link URL" :disabled="busy" />
        <input v-model="draftLabel" type="text" class="field w-32" placeholder="Label (opt)" maxlength="120" aria-label="Git link label" :disabled="busy" />
        <button type="button" class="btn" :disabled="busy || !draftURL.trim()" @click="addDraftLink">
          <IconPlus class="h-3.5 w-3.5" aria-hidden="true" />Add link
        </button>
      </div>
    </div>
    <div class="flex gap-x-2">
      <button type="submit" class="btn btn-primary" :disabled="busy">Save</button>
      <button type="button" class="btn btn-quiet" @click="emit('close')">Cancel</button>
    </div>
    <ErrorBanner :error="error" />
  </form>
</template>
