<script setup lang="ts">
import { computed } from 'vue'
import { commitRange, diffSummary, linkLabel } from '../../lib/gitFormat'
import type { FileOverlap, GitInfo } from '../../lib/types'
import IconExternalLink from '~icons/lucide/external-link'
import IconGitCommit from '~icons/lucide/git-commit-horizontal'
import IconAlertTriangle from '~icons/lucide/alert-triangle'

const props = defineProps<{
  slug: string
  git?: GitInfo
  overlaps?: FileOverlap[]
}>()

const range = computed(() => commitRange(props.git))
const summary = computed(() => diffSummary(props.git))
const links = computed(() => props.git?.links ?? [])
const files = computed(() => props.git?.files_touched ?? [])
const hasContent = computed(() => !!range.value || !!summary.value || links.value.length > 0 || (props.overlaps?.length ?? 0) > 0)
</script>

<template>
  <div v-if="hasContent" class="panel space-y-2 p-3 text-sm">
    <div v-if="range || summary" class="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted">
      <span v-if="range" class="inline-flex items-center gap-1.5 font-mono text-fg" title="Git commit range">
        <IconGitCommit class="h-3.5 w-3.5 text-muted" aria-hidden="true" />
        {{ range }}
      </span>
      <span v-if="summary" class="font-mono text-xs">{{ summary }}</span>
    </div>

    <div v-if="links.length" class="flex flex-wrap items-center gap-2">
      <a
        v-for="(l, i) in links"
        :key="`${l.kind}-${l.url}-${i}`"
        :href="l.url"
        target="_blank"
        rel="noopener noreferrer"
        class="badge inline-flex items-center gap-1 no-underline hover:border-fg"
      >
        <span>{{ linkLabel(l) }}</span>
        <IconExternalLink class="h-3 w-3 text-muted" aria-hidden="true" />
      </a>
    </div>

    <details v-if="files.length" class="text-xs text-muted">
      <summary class="cursor-pointer hover:text-fg">Files touched ({{ files.length }})</summary>
      <ul class="mt-1.5 space-y-0.5 font-mono">
        <li v-for="f in files" :key="f" class="truncate">{{ f }}</li>
      </ul>
    </details>

    <div v-if="overlaps?.length" class="space-y-1 border-t border-line pt-2">
      <p class="flex items-center gap-1.5 text-xs font-medium text-fg">
        <IconAlertTriangle class="h-3.5 w-3.5 text-question" aria-hidden="true" />
        File overlap with other open cards
      </p>
      <ul class="space-y-1 text-xs text-muted">
        <li v-for="ov in overlaps" :key="ov.card" class="flex flex-wrap items-baseline gap-1.5">
          <router-link class="lnk font-mono" :to="{ name: 'card', params: { slug, number: ov.card } }">#{{ ov.card }}</router-link>
          <span>{{ ov.title }} ({{ ov.status }}):</span>
          <code class="font-mono text-fg">{{ ov.files.join(', ') }}</code>
        </li>
      </ul>
    </div>
  </div>
</template>
