// Zero-interception Service Worker (botc-pwa-v7):
// - Purges all legacy CacheStorage entries on activate and claims clients immediately so stale
//   index.html / JS hashes can never stick across redeploys.
// - Never calls event.respondWith(), eliminating iOS standalone PWA cold-launch white-screen stalls
//   while keeping native HTTP caching (index.html: no-store, /js/*: immutable hashed).

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", () => {
  // Pure pass-through: let the browser fetch directly over HTTP without SW interception.
});
