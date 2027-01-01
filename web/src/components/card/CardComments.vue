<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useAction, useCanSubmit } from '../../composables/useAction'
import { useEventRefresh } from '../../composables/useEventRefresh'
import { useHistoryList } from '../../composables/useHistoryList'
import { api } from '../../lib/api'
import { commentSummaryLine, shouldCollapseComment } from '../../lib/commentCollapse'
import { canIn } from '../../lib/roles'
import { sendOnModEnter } from '../../lib/sendKey'
import type { Comment } from '../../lib/types'
import ActorName from '../ActorName.vue'
import ErrorBanner from '../ErrorBanner.vue'
import LoadMore from '../LoadMore.vue'
import LoadState from '../LoadState.vue'
import NoteBody from '../NoteBody.vue'
import TimeAgo from '../TimeAgo.vue'
import MarkdownHint from '../MarkdownHint.vue'

const props = defineProps<{ slug: string; number: number }>()

const text = ref('')
const expandedIds = ref<Set<string>>(new Set())
const expandAll = ref(false)
const { busy, error, run } = useAction()
const canSubmit = useCanSubmit(busy, text)
const list = useHistoryList(
  (q) => api.comments(props.slug, props.number, q),
  (c: Comment) => c.id,
)
const { items, loading, error: loadError, olderFailed, hasOlder, loadOlder } = list

const collapsibleCount = computed(() => items.value.filter((c, i) => shouldCollapseComment(c.body, i)).length)

function isCollapsed(c: Comment, index: number): boolean {
  if (!shouldCollapseComment(c.body, index)) return false
  return !expandAll.value && !expandedIds.value.has(c.id)
}

function toggleComment(id: string): void {
  const next = new Set(expandedIds.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  expandedIds.value = next
}

function toggleAll(): void {
  expandAll.value = !expandAll.value
  if (!expandAll.value) expandedIds.value = new Set()
}

function load(): Promise<void> {
  return list.refresh()
}

async function post(): Promise<void> {
  const sent = text.value
  await run(async () => {
    await api.createComment(props.slug, props.number, sent.trim())
    // Typing goes on while the comment is posted: the box is emptied only if it still holds what was sent.
    if (text.value === sent) text.value = ''
    await load()
  })
}

const onKeydown = sendOnModEnter(() => canSubmit.value, () => void post())

// Any event about this card (card.comment and the rest) reloads the thread.
// Only `items` is replaced, so a draft in the textarea is untouched.
useEventRefresh({
  slug: () => props.slug,
  source: () => [props.slug, props.number],
  match: (e) => e.subject.type === 'card' && e.subject.number === props.number,
  reload: () => void load(),
  delay: 250,
})

onMounted(load)
watch(
  () => [props.slug, props.number],
  () => {
    expandedIds.value = new Set()
    expandAll.value = false
    list.reset()
    void load()
  },
)
</script>

<template>
  <section>
    <div class="mb-2 flex items-center justify-between gap-2">
      <h2 class="h2 mb-0">Comments</h2>
      <button v-if="collapsibleCount > 0" type="button" class="btn-link" @click="toggleAll">
        {{ expandAll ? 'Collapse older' : `Expand older (${collapsibleCount})` }}
      </button>
    </div>
    <div class="space-y-2">
      <form v-if="canIn(slug, 'member')" class="space-y-2 pb-2" @submit.prevent="post">
        <label class="label" :for="`comment-${number}`">Add a comment</label>
        <textarea :id="`comment-${number}`" v-model="text" class="field" rows="3" :aria-describedby="`comment-${number}-hint`" @keydown="onKeydown"></textarea>
        <MarkdownHint :id="`comment-${number}-hint`">Ctrl+Enter posts.</MarkdownHint>
        <button type="submit" class="btn" :disabled="!canSubmit">Post</button>
      </form>
      <ErrorBanner :error="error" />
      <ErrorBanner v-if="!olderFailed" :error="loadError" :retry="load" />
      <div v-if="items.length" class="list">
        <div v-for="(h, i) in items" :key="h.id" class="py-3">
          <div class="mb-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
            <span class="font-medium"><ActorName :who="h.actor" /></span>
            <TimeAgo class="text-muted" :at="h.created_at" />
            <button
              v-if="shouldCollapseComment(h.body, i)"
              type="button"
              class="btn-link ml-auto text-xs"
              :aria-expanded="!isCollapsed(h, i)"
              @click="toggleComment(h.id)"
            >
              {{ isCollapsed(h, i) ? 'Show' : 'Hide' }}
            </button>
          </div>
          <p v-if="isCollapsed(h, i)" class="truncate text-sm text-muted">{{ commentSummaryLine(h.body) }}</p>
          <NoteBody v-else :text="h.body" :project="slug" />
        </div>
      </div>
      <LoadMore :has-more="hasOlder" :loading="loading" @load="loadOlder()" />
      <LoadState :loading="loading && !items.length" :empty="!loading && !items.length && !error && !loadError" empty-text="No comments yet." />
      <ErrorBanner v-if="olderFailed" :error="loadError" :retry="loadOlder" />
    </div>
  </section>
</template>
