// Lorvik Web Push Service Worker (RFC 8291/8292).
self.addEventListener('push', (event) => {
  let payload = { title: 'Lorvik', body: 'New activity on the board', url: '/', tag: 'lorvik' }
  if (event.data) {
    try {
      const parsed = event.data.json()
      payload = { ...payload, ...parsed }
    } catch {
      payload.body = event.data.text()
    }
  }
  event.waitUntil(
    self.registration.showNotification(payload.title || 'Lorvik', {
      body: payload.body,
      tag: payload.tag || 'lorvik',
      data: { url: payload.url || '/' },
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const target = (event.notification.data && event.notification.data.url) || '/'
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
      for (const client of list) {
        if ('focus' in client) {
          client.focus()
          if ('navigate' in client && target) return client.navigate(target)
          return client
        }
      }
      if (self.clients.openWindow) return self.clients.openWindow(target)
    }),
  )
})
