<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useAction } from '../../composables/useAction'
import { api } from '../../lib/api'
import { formatBytes } from '../../lib/gitFormat'
import { canIn } from '../../lib/roles'
import ErrorBanner from '../ErrorBanner.vue'
import type { Attachment } from '../../lib/types'
import IconImage from '~icons/lucide/image'
import IconTrash from '~icons/lucide/trash-2'
import IconUpload from '~icons/lucide/upload'
import IconX from '~icons/lucide/x'

const props = defineProps<{
  slug: string
  number: number
  attachments?: Attachment[]
}>()
const emit = defineEmits<{ changed: [] }>()

const canEdit = computed(() => canIn(props.slug, 'member'))
const list = computed(() => props.attachments ?? [])
const urls = ref<Record<string, string>>({})
const lightbox = ref<Attachment | null>(null)
const dragging = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)
const { busy, error, run } = useAction()

let unmounted = false
let loadSeq = 0

function revokeAll(): void {
  for (const u of Object.values(urls.value)) URL.revokeObjectURL(u)
  urls.value = {}
}

async function loadThumbnails(): Promise<void> {
  const seq = ++loadSeq
  const slug = props.slug
  const number = props.number
  const items = [...list.value]
  const keep = new Set(items.map((a) => a.id))
  for (const [id, u] of Object.entries(urls.value)) {
    if (!keep.has(id)) {
      URL.revokeObjectURL(u)
      delete urls.value[id]
    }
  }
  for (const att of items) {
    if (unmounted || seq !== loadSeq) return
    if (urls.value[att.id]) continue
    try {
      const blob = await api.attachmentBlob(slug, number, att.id)
      const objUrl = URL.createObjectURL(blob)
      if (unmounted || seq !== loadSeq || !list.value.some((a) => a.id === att.id)) {
        URL.revokeObjectURL(objUrl)
        continue
      }
      urls.value[att.id] = objUrl
    } catch {
      // individual thumbnail failures do not block the card
    }
  }
}

watch(() => [props.slug, props.number, list.value.map((a) => a.id).join(',')], () => void loadThumbnails(), { immediate: true })

function readFileAsBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const s = typeof reader.result === 'string' ? reader.result : ''
      const idx = s.indexOf(',')
      resolve(idx >= 0 ? s.slice(idx + 1) : s)
    }
    reader.onerror = () => reject(new Error('Could not read file'))
    reader.readAsDataURL(file)
  })
}

async function uploadFiles(files: FileList | File[]): Promise<void> {
  const arr = Array.from(files).filter((f) => f.type.startsWith('image/'))
  if (!arr.length) return
  await run(async () => {
    for (const file of arr) {
      const data_base64 = await readFileAsBase64(file)
      await api.uploadAttachment(props.slug, props.number, {
        file_name: file.name || 'screenshot.png',
        data_base64,
      })
    }
    emit('changed')
  })
}

function onPick(ev: Event): void {
  const el = ev.target as HTMLInputElement
  if (el.files?.length) void uploadFiles(el.files)
  el.value = ''
}

function onDrop(ev: DragEvent): void {
  dragging.value = false
  if (!canEdit.value) return
  if (ev.dataTransfer?.files?.length) void uploadFiles(ev.dataTransfer.files)
}

function onPaste(ev: ClipboardEvent): void {
  if (!canEdit.value || !ev.clipboardData) return
  const target = ev.target as HTMLElement | null
  if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return
  const imgs: File[] = []
  for (const item of Array.from(ev.clipboardData.items)) {
    if (item.type.startsWith('image/')) {
      const f = item.getAsFile()
      if (f) imgs.push(f)
    }
  }
  if (imgs.length) void uploadFiles(imgs)
}

async function remove(att: Attachment): Promise<void> {
  if (!window.confirm(`Remove attachment "${att.file_name}"?`)) return
  await run(async () => {
    await api.deleteAttachment(props.slug, props.number, att.id)
    if (lightbox.value?.id === att.id) lightbox.value = null
    emit('changed')
  })
}

function onKeydown(ev: KeyboardEvent): void {
  if (ev.key === 'Escape' && lightbox.value) {
    lightbox.value = null
  }
}

onMounted(() => {
  window.addEventListener('paste', onPaste)
  window.addEventListener('keydown', onKeydown)
})
onBeforeUnmount(() => {
  unmounted = true
  loadSeq++
  window.removeEventListener('paste', onPaste)
  window.removeEventListener('keydown', onKeydown)
  revokeAll()
})
</script>

<template>
  <section
    v-if="list.length || canEdit"
    class="space-y-2"
    aria-label="Attachments"
    @dragover.prevent="dragging = canEdit"
    @dragleave="dragging = false"
    @drop.prevent="onDrop"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="h2 mb-0 flex items-center gap-1.5">
        <IconImage class="h-4 w-4 text-muted" aria-hidden="true" />
        Attachments ({{ list.length }})
      </h2>
      <div v-if="canEdit" class="flex items-center gap-2">
        <span class="meta hidden sm:inline">Paste (Ctrl+V) or drop images</span>
        <input ref="fileInput" type="file" accept="image/png,image/jpeg,image/webp,image/gif" multiple class="sr-only" @change="onPick" />
        <button type="button" class="btn" :disabled="busy" @click="fileInput?.click()">
          <IconUpload class="h-3.5 w-3.5" aria-hidden="true" />
          Attach image
        </button>
      </div>
    </div>

    <ErrorBanner :error="error" />

    <div
      v-if="dragging"
      class="panel border-dashed p-4 text-center text-sm text-muted"
    >
      Drop PNG, JPEG, WebP or GIF images here (max 5 MiB)
    </div>

    <ul v-if="list.length" class="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
      <li v-for="att in list" :key="att.id" class="panel overflow-hidden">
        <button
          type="button"
          class="block aspect-video w-full bg-sunken text-left"
          :title="`Open ${att.file_name}`"
          @click="lightbox = att"
        >
          <img
            v-if="urls[att.id]"
            :src="urls[att.id]"
            :alt="att.file_name"
            class="h-full w-full object-cover"
          />
          <span v-else class="flex h-full items-center justify-center text-xs text-muted">Loading…</span>
        </button>
        <div class="flex items-center justify-between gap-1.5 px-2 py-1.5 text-xs">
          <div class="min-w-0">
            <p class="truncate font-medium text-fg" :title="att.file_name">{{ att.file_name }}</p>
            <p class="text-muted">{{ formatBytes(att.byte_size) }}</p>
          </div>
          <button
            v-if="canEdit"
            type="button"
            class="btn btn-quiet px-1.5 py-1"
            :disabled="busy"
            :aria-label="`Delete ${att.file_name}`"
            @click="remove(att)"
          >
            <IconTrash class="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </div>
      </li>
    </ul>

    <div
      v-if="lightbox"
      class="fixed inset-0 z-50 flex items-center justify-center bg-scrim p-4"
      role="dialog"
      aria-modal="true"
      :aria-label="lightbox.file_name"
      @click.self="lightbox = null"
    >
      <div class="panel max-h-full max-w-4xl overflow-hidden">
        <div class="flex items-center justify-between gap-3 border-b border-line px-3 py-2 text-sm">
          <span class="truncate font-medium">{{ lightbox.file_name }} ({{ formatBytes(lightbox.byte_size) }})</span>
          <button type="button" class="btn btn-quiet" aria-label="Close" @click="lightbox = null">
            <IconX class="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
        <div class="max-h-[80vh] overflow-auto bg-sunken p-2">
          <img v-if="urls[lightbox.id]" :src="urls[lightbox.id]" :alt="lightbox.file_name" class="mx-auto max-h-[76vh] object-contain" />
        </div>
      </div>
    </div>
  </section>
</template>
