const shell = ["/static/style.css", "/static/live.js", "/static/offline.html", "/static/icons/logo.png"];
self.addEventListener("install", (e) => e.waitUntil(caches.open("shell").then((c) => c.addAll(shell))));
self.addEventListener("fetch", (e) => {
  const path = new URL(e.request.url).pathname;
  const fallback = e.request.mode === "navigate" ? "/static/offline.html" : shell.includes(path) && path;
  if (fallback) e.respondWith(fetch(e.request).catch(() => caches.match(fallback)));
});
