navigator.serviceWorker?.register("/sw.js");
const core = document.body.dataset.core;
let stale = false, latest = 0;
const show = async (res, asked) => {
  const html = await res.text();
  if (asked !== latest) return;
  const next = new DOMParser().parseFromString(html, "text/html");
  const main = next.querySelector("main");
  if (!main) return location.reload();
  const focused = document.activeElement, id = focused?.id, href = focused?.getAttribute("href");
  const bar = next.querySelector(".bar");
  if (bar) document.querySelector(".bar")?.replaceWith(bar);
  document.querySelector("main").replaceWith(main);
  document.title = next.title;
  (id ? document.getElementById(id) : href && document.querySelector(`main [href="${CSS.escape(href)}"]`))?.focus();
  notifyMe();
  document.dispatchEvent(new Event("relay:swapped"));
};
const refresh = async () => {
  if (document.hidden) return;
  stale = false;
  const asked = ++latest, res = await fetch(location.href);
  if (asked !== latest) return;
  if (!res.ok || res.redirected) return location.reload();
  await show(res, asked);
};
const renew = () => {
  if (document.hidden) return;
  if (document.dispatchEvent(new Event("relay:changed", { cancelable: true }))) return refresh();
  stale = false;
};
const bytes = (key) => Uint8Array.from(atob(key.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
const same = (a, b) => a && b && a.byteLength === b.byteLength && new Uint8Array(a).every((v, i) => v === b[i]);
const notifyMe = () => {
  const button = document.getElementById("notify-me");
  if (!button || !("PushManager" in window) || !navigator.serviceWorker) return;
  button.hidden = false;
  button.onclick = async () => {
    button.disabled = true;
    try {
      if ((await Notification.requestPermission()) !== "granted") throw new Error("This browser doesn't allow notifications from the relay.");
      const pushes = (await navigator.serviceWorker.ready).pushManager;
      const key = bytes(button.dataset.key);
      const old = await pushes.getSubscription();
      if (old && !same(old.options.applicationServerKey, key)) await old.unsubscribe();
      const { endpoint, keys } = (await pushes.subscribe({ userVisibleOnly: true, applicationServerKey: key })).toJSON();
      const asked = ++latest;
      await show(await fetch("/notifications/web-push", { method: "POST", body: new URLSearchParams({ endpoint, p256dh: keys.p256dh, auth: keys.auth }) }), asked);
    } catch (e) {
      document.getElementById("notify-hint").textContent = e.message;
      button.disabled = false;
    }
  };
};
notifyMe();
document.addEventListener("click", (e) => {
  const a = e.target.closest?.("a[data-in-place]");
  if (!a || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  a.classList.add("pending");
  history.replaceState(history.state, "", a.href);
  refresh();
});
document.addEventListener("visibilitychange", () => stale && renew());
addEventListener("pageshow", (e) => e.persisted && renew());
const events = new EventSource("/events");
const refreshOn = (event, concerns) => events.addEventListener(event, (e) => {
  if (stale || (core && e.data !== core) || !concerns()) return;
  stale = true;
  setTimeout(renew, 1000);
});
refreshOn("changed", () => true);
refreshOn("evaluated", () => document.querySelector(".followed"));
