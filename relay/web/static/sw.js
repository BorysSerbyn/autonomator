const shell = ["/static/offline.html", "/static/style.css", "/static/icons/logo.png"];
self.addEventListener("install", (e) => e.waitUntil(caches.open("shell").then((c) => c.addAll(shell))));
self.addEventListener("activate", (e) => e.waitUntil(self.registration.navigationPreload?.enable()));
self.addEventListener("fetch", (e) => {
  const url = new URL(e.request.url);
  const fallback = e.request.mode === "navigate" ? "/static/offline.html" : !url.search && shell.includes(url.pathname) && url.pathname;
  if (fallback) e.respondWith(Promise.resolve(e.preloadResponse).then((r) => r || fetch(e.request)).catch(() => caches.match(fallback)));
});
self.addEventListener("push", (e) => {
  const n = e.data?.json() ?? {};
  e.waitUntil(self.registration.showNotification(n.title || "Autonomator Relay", { body: n.body, tag: n.tag, icon: "/static/icons/icon-192.png", data: { url: n.url } }));
});
self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const url = new URL(e.notification.data?.url || "/", self.location.origin);
  e.waitUntil(clients.openWindow(url.origin === self.location.origin ? url.href : "/"));
});
