<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useAction } from '../composables/useAction'
import { api } from '../lib/api'
import { canOrg, isUser } from '../lib/roles'
import ErrorBanner from './ErrorBanner.vue'
import StatusBadge from './StatusBadge.vue'
import TimeAgo from './TimeAgo.vue'
import type { PushSubscriptionItem, Webhook, WebhookPreset, WebhookTestResult } from '../lib/types'

const TRIGGERS = [
  'question.asked',
  'decision.proposed',
  'card.answered',
  'decision.settled',
  'card.done',
  'claim.expired',
  'agent.join_requested',
  '*',
]

const PRESETS: WebhookPreset[] = ['generic', 'slack', 'discord', 'telegram', 'ntfy', 'custom']

const isAdmin = computed(() => canOrg('admin'))
const userAccount = computed(() => isUser())
const pushSupported = computed(() => typeof window !== 'undefined' && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window)

const webhooks = ref<Webhook[]>([])
const pushSubs = ref<PushSubscriptionItem[]>([])
const testResult = ref<Record<string, WebhookTestResult>>({})
const pushStatus = ref('')
const { busy, error, run } = useAction()

// New webhook form
const name = ref('')
const url = ref('')
const secret = ref('')
const preset = ref<WebhookPreset>('slack')
const template = ref('')
const events = ref<string[]>(['question.asked', 'decision.proposed'])

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4)
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/')
  const rawData = window.atob(base64)
  const buf = new ArrayBuffer(rawData.length)
  const out = new Uint8Array(buf)
  for (let i = 0; i < rawData.length; i++) out[i] = rawData.charCodeAt(i)
  return out
}

function arrayBufferToBase64URL(buf: ArrayBuffer | null): string {
  if (!buf) return ''
  const bytes = new Uint8Array(buf)
  let s = ''
  for (const b of bytes) s += String.fromCharCode(b)
  return window.btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

async function load(): Promise<void> {
  await run(async () => {
    if (userAccount.value) {
      pushSubs.value = (await api.listPushSubscriptions()).items
    }
    if (isAdmin.value) {
      webhooks.value = (await api.listWebhooks()).items
    }
  })
}

async function enableBrowserPush(): Promise<void> {
  if (!pushSupported.value) return
  await run(async () => {
    const perm = await Notification.requestPermission()
    if (perm !== 'granted') {
      pushStatus.value = 'Browser notification permission was not granted.'
      return
    }
    const { public_key } = await api.vapidPublicKey()
    const reg = await navigator.serviceWorker.register('/sw.js')
    await navigator.serviceWorker.ready
    let sub = await reg.pushManager.getSubscription()
    if (!sub) {
      sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(public_key),
      })
    }
    await api.createPushSubscription({
      endpoint: sub.endpoint,
      p256dh: arrayBufferToBase64URL(sub.getKey('p256dh')),
      auth: arrayBufferToBase64URL(sub.getKey('auth')),
    })
    pushStatus.value = 'Browser push notifications enabled.'
    pushSubs.value = (await api.listPushSubscriptions()).items
  })
}

async function removePushSub(id: string): Promise<void> {
  await run(async () => {
    await api.deletePushSubscription(id)
    pushSubs.value = (await api.listPushSubscriptions()).items
  })
}

function toggleEvent(ev: string): void {
  if (events.value.includes(ev)) {
    events.value = events.value.filter((x) => x !== ev)
  } else {
    events.value = [...events.value, ev]
  }
}

async function createWebhook(): Promise<void> {
  if (!name.value.trim() || !url.value.trim() || !events.value.length) return
  await run(async () => {
    await api.createWebhook({
      name: name.value.trim(),
      url: url.value.trim(),
      secret: secret.value.trim() || undefined,
      preset: preset.value,
      events: events.value,
      template: preset.value === 'custom' ? template.value : undefined,
    })
    name.value = ''
    url.value = ''
    secret.value = ''
    template.value = ''
    webhooks.value = (await api.listWebhooks()).items
  })
}

async function testHook(id: string): Promise<void> {
  await run(async () => {
    testResult.value[id] = await api.testWebhook(id)
  })
}

async function toggleHookStatus(w: Webhook): Promise<void> {
  const next = w.status === 'active' ? 'suspended' : 'active'
  await run(async () => {
    await api.updateWebhook(w.id, { status: next })
    webhooks.value = (await api.listWebhooks()).items
  })
}

async function removeHook(id: string): Promise<void> {
  if (!window.confirm('Delete this webhook?')) return
  await run(async () => {
    await api.deleteWebhook(id)
    webhooks.value = (await api.listWebhooks()).items
  })
}

onMounted(() => void load())
</script>

<template>
  <section class="space-y-4">
    <h2 class="h2">Notifications</h2>
    <ErrorBanner :error="error" />

    <div v-if="userAccount" class="panel space-y-2 p-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 class="text-sm font-semibold">Browser Web Push</h3>
          <p class="meta">Get notified when an agent asks a question or proposes a decision, even when this tab is closed.</p>
        </div>
        <button
          v-if="pushSupported"
          type="button"
          class="btn btn-primary"
          :disabled="busy"
          @click="enableBrowserPush"
        >
          Enable on this browser
        </button>
        <span v-else class="meta">Web Push is not supported in this browser.</span>
      </div>
      <p v-if="pushStatus" class="text-sm" role="status">{{ pushStatus }}</p>
      <ul v-if="pushSubs.length" class="list">
        <li v-for="s in pushSubs" :key="s.id" class="list-row items-center justify-between gap-2 text-xs">
          <span class="truncate font-mono text-muted">{{ s.endpoint }}</span>
          <div class="flex items-center gap-2">
            <span class="meta"><TimeAgo :at="s.created_at" /></span>
            <button type="button" class="btn btn-danger" :disabled="busy" @click="removePushSub(s.id)">Remove</button>
          </div>
        </li>
      </ul>
    </div>

    <div v-if="isAdmin" class="panel space-y-3 p-3">
      <div>
        <h3 class="text-sm font-semibold">Outbound webhooks</h3>
        <p class="meta">Send signed notifications to Slack, Discord, Telegram, ntfy, or any custom endpoint.</p>
      </div>

      <form class="space-y-2" @submit.prevent="createWebhook">
        <div class="grid gap-2 sm:grid-cols-3">
          <input v-model="name" class="field" placeholder="Name (e.g. ops-slack)" required maxlength="120" />
          <input v-model="url" class="field sm:col-span-2" placeholder="https://hooks.slack.com/services/..." required maxlength="1000" />
        </div>
        <div class="grid gap-2 sm:grid-cols-2">
          <select v-model="preset" class="field" aria-label="Preset">
            <option v-for="p in PRESETS" :key="p" :value="p">{{ p }}</option>
          </select>
          <input v-model="secret" type="password" class="field" placeholder="Signing secret (optional, HMAC-SHA256)" maxlength="256" />
        </div>
        <textarea
          v-if="preset === 'custom'"
          v-model="template"
          class="field font-mono text-xs"
          rows="3"
          placeholder='Go template, e.g. {"text": {{json .Summary}}}'
          required
        ></textarea>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="ev in TRIGGERS"
            :key="ev"
            type="button"
            class="badge cursor-pointer"
            :aria-pressed="events.includes(ev)"
            :class="events.includes(ev) ? 'border-fg text-fg font-medium' : 'text-muted'"
            @click="toggleEvent(ev)"
          >
            {{ ev }}
          </button>
        </div>
        <button type="submit" class="btn btn-primary" :disabled="busy || !name.trim() || !url.trim() || !events.length">
          Add webhook
        </button>
      </form>

      <ul v-if="webhooks.length" class="list">
        <li v-for="w in webhooks" :key="w.id" class="list-row flex-wrap items-center justify-between gap-2">
          <div class="min-w-0 space-y-0.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-medium">{{ w.name }}</span>
              <span class="badge badge-tight">{{ w.preset }}</span>
              <StatusBadge :status="w.status" />
              <span v-if="w.has_secret" class="badge badge-tight">signed</span>
              <span v-if="w.failure_count > 0" class="meta">{{ w.failure_count }} failure(s)</span>
            </div>
            <p class="truncate font-mono text-xs text-muted">{{ w.url }}</p>
            <p class="text-xs text-muted">Triggers: {{ w.events.join(', ') }}</p>
            <p v-if="testResult[w.id]" class="text-xs" role="status">
              Test: {{ testResult[w.id]!.ok ? 'OK' : 'Failed' }}
              <template v-if="testResult[w.id]!.status_code"> (HTTP {{ testResult[w.id]!.status_code }})</template>
              · {{ testResult[w.id]!.duration_ms }}ms
              <template v-if="testResult[w.id]!.error"> · {{ testResult[w.id]!.error }}</template>
            </p>
          </div>
          <div class="flex items-center gap-2">
            <button type="button" class="btn" :disabled="busy" @click="toggleHookStatus(w)">
              {{ w.status === 'active' ? 'Suspend' : 'Enable' }}
            </button>
            <button type="button" class="btn" :disabled="busy" @click="testHook(w.id)">Test</button>
            <button type="button" class="btn btn-danger" :disabled="busy" @click="removeHook(w.id)">Delete</button>
          </div>
        </li>
      </ul>
    </div>
  </section>
</template>
