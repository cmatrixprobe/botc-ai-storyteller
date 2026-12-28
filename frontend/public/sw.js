// Lightweight iOS-safe Service Worker for BOTC AI Storyteller PWA.
// - Never intercepts HTML navigations (avoids iOS 17/18 standalone PWA cold-launch white-screen stalls
//   and stale index.html pointing to deleted hashed JS bundles after NAS updates).
// - Caches immutable content-hashed assets (/js/*, /css/*, /img/*, /fonts/*) cache-first for instant boot.
const CACHE_NAME = "botc-pwa-v6";

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k)))
    )
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;

  // Never intercept document navigations — let WKWebView/Safari load fresh no-store index.html directly
  if (req.mode === "navigate") return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Never intercept API, WebSocket, downloads, or health probes
  if (
    url.pathname.startsWith("/v1/") ||
    url.pathname.startsWith("/ws") ||
    url.pathname.startsWith("/download/") ||
    url.pathname === "/health" ||
    url.pathname === "/metrics" ||
    url.pathname === "/sw.js"
  ) {
    return;
  }

  // Only cache immutable content-hashed static build assets
  const isHashedAsset =
    url.pathname.startsWith("/js/") ||
    url.pathname.startsWith("/css/") ||
    url.pathname.startsWith("/img/") ||
    url.pathname.startsWith("/fonts/");
  if (!isHashedAsset) return;

  event.respondWith(
    caches.match(req).then((cached) => {
      if (cached) return cached;
      return fetch(req)
        .then((res) => {
          const ct = (res && res.headers && res.headers.get("content-type")) || "";
          const isHtmlFallback = ct.includes("text/html");
          if (res && res.status === 200 && res.type === "basic" && !isHtmlFallback) {
            const copy = res.clone();
            caches.open(CACHE_NAME).then((cache) => cache.put(req, copy)).catch(() => {});
          }
          return res;
        })
        .catch(() => new Response("", { status: 503, statusText: "Offline" }));
    })
  );
});
