const CACHE = "multiparty-v3";
const ASSETS = [
  "/static/app.css?v=4",
  "/static/htmx-2.0.4.min.js",
  "/static/buscar.js?v=4",
  "/static/jam.js?v=4",
  "/static/icono.svg",
  "/static/offline.html",
  "/static/manifest.webmanifest"
];

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(CACHE).then((cache) => cache.addAll(ASSETS)).then(() => self.skipWaiting())
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Nunca interceptar streams SSE ni healthz ni OAuth callbacks.
  if (url.pathname.endsWith("/jam/eventos") || url.pathname.startsWith("/cuentas/") || url.pathname === "/healthz") {
    return;
  }

  // Archivos estáticos: responde rápido desde caché y actualiza en segundo plano.
  if (url.pathname.startsWith("/static/")) {
    event.respondWith(
      caches.open(CACHE).then((cache) =>
        cache.match(req).then((cached) => {
          const fetchPromise = fetch(req).then((resp) => {
            if (resp && resp.ok) cache.put(req, resp.clone());
            return resp;
          }).catch(() => cached);
          return cached || fetchPromise;
        })
      )
    );
    return;
  }

  // Navegación HTML: red primero, con pantalla offline amigable si falla la conexión.
  if (req.mode === "navigate") {
    event.respondWith(
      fetch(req).catch(() => caches.match("/static/offline.html"))
    );
  }
});
