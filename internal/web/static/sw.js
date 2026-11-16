/* PrAssisti — service worker.
   Papel: pôsteres offline + shell visual + página de queda de rede.
   O HTML é sempre renderizado no servidor; não fazemos cache de navegação
   porque as listas mudam a cada visita. */

const VERSION = 'prassisti-v3';
const SHELL = `${VERSION}-shell`;
const POSTERS = `${VERSION}-posters`;
const SHELL_FILES = ['/static/app.css', '/static/app.js', '/icon.svg', '/static/offline.html'];

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(SHELL)
      .then((cache) => cache.addAll(SHELL_FILES))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    const keep = new Set([SHELL, POSTERS]);
    const names = await caches.keys();
    await Promise.all(names.filter((n) => !keep.has(n)).map((n) => caches.delete(n)));
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', (event) => {
  const { request } = event;
  if (request.method !== 'GET') return;

  const url = new URL(request.url);
  if (url.origin !== self.location.origin) return;

  // Pôsteres: cache-first, são imutáveis na prática.
  if (url.pathname.startsWith('/posters/')) {
    event.respondWith(cacheFirst(request, POSTERS));
    return;
  }

  // CSS/ícone: serve o cache e atualiza em segundo plano (próxima visita pega).
  if (url.pathname.startsWith('/static/') || url.pathname === '/icon.svg') {
    event.respondWith(staleWhileRevalidate(request, SHELL));
    return;
  }

  // Navegação: rede primeiro; sem rede, a página de offline.
  if (request.mode === 'navigate') {
    event.respondWith((async () => {
      try {
        return await fetch(request);
      } catch {
        const cache = await caches.open(SHELL);
        const offline = await cache.match('/static/offline.html');
        return offline || Response.error();
      }
    })());
  }
});

async function cacheFirst(request, cacheName) {
  const cache = await caches.open(cacheName);
  const hit = await cache.match(request);
  if (hit) return hit;
  const res = await fetch(request);
  if (res.ok) cache.put(request, res.clone());
  return res;
}

async function staleWhileRevalidate(request, cacheName) {
  const cache = await caches.open(cacheName);
  const hit = await cache.match(request);
  const network = fetch(request)
    .then((res) => {
      if (res.ok) cache.put(request, res.clone());
      return res;
    })
    .catch(() => hit);
  return hit || network;
}
