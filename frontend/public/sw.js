// Lightweight Network-First Service Worker for BOTC AI Storyteller PWA.
// Guarantees Android/Desktop PWA installability while ALWAYS fetching the freshest NAS build.
const CACHE_NAME = "botc-pwa-v5";

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k)))
    ).then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Never intercept API, WebSocket, or health probes
  if (
    url.pathname.startsWith("/v1/") ||
    url.pathname.startsWith("/ws") ||
    url.pathname === "/health" ||
    url.pathname === "/metrics"
  ) {
    return;
  }

  // Network-first: always pull newest NAS deployment; fallback to cache only if offline
  event.respondWith(
    fetch(req)
      .then((res) => {
        const ct = (res && res.headers && res.headers.get("content-type")) || "";
        const isAssetReq = /\.(js|css|png|jpg|jpeg|svg|webp|woff2?|ttf|mp3)$/i.test(url.pathname);
        const isHtmlFallback = isAssetReq && ct.includes("text/html");
        if (res && res.status === 200 && res.type === "basic" && !isHtmlFallback) {
          const copy = res.clone();
          caches.open(CACHE_NAME).then((cache) => cache.put(req, copy)).catch(() => {});
        }
        return res;
      })
      .catch(() => caches.match(req))
  );
});
