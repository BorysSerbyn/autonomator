const shell = ["/static/offline.html", "/static/style.css", "/static/icons/logo.png"];
self.addEventListener("install", (e) => e.waitUntil(caches.open("shell").then((c) => c.addAll(shell))));
self.addEventListener("activate", (e) => e.waitUntil(self.registration.navigationPreload?.enable()));
self.addEventListener("fetch", (e) => {
  const url = new URL(e.request.url);
  const fallback = e.request.mode === "navigate" ? "/static/offline.html" : !url.search && shell.includes(url.pathname) && url.pathname;
  if (fallback) e.respondWith(Promise.resolve(e.preloadResponse).then((r) => r || fetch(e.request)).catch(() => caches.match(fallback)));
});
