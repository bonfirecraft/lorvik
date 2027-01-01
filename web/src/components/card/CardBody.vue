<script setup lang="ts">
import { api } from '../../lib/api'
import type { Card } from '../../lib/types'
import NoteBody from '../NoteBody.vue'
import PagedBody from '../PagedBody.vue'

const props = defineProps<{ card: Card }>()
const emit = defineEmits<{ pickChoice: [choice: string]; toggleFlag: [clauseId: string]; pageLoaded: [html: string] }>()
const loadPage = () => api.cardPage(props.card.project, props.card.number)
</script>

<template>
  <PagedBody
    :page-bytes="card.page_bytes"
    :version="card.version"
    :has-text="!!card.body"
    :load="loadPage"
    @pick-choice="emit('pickChoice', $event)"
    @toggle-flag="emit('toggleFlag', $event)"
    @page-loaded="emit('pageLoaded', $event)"
  >
    <h2 class="sr-only">Body</h2>
    <NoteBody :text="card.body ?? ''" :project="card.project" />
  </PagedBody>
</template>
