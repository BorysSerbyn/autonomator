navigator.serviceWorker?.register("/sw.js");
const core = document.body.dataset.core;
let stale = false;
const show = async (res) => {
  const next = new DOMParser().parseFromString(await res.text(), "text/html");
  const main = next.querySelector("main");
  if (!main) return location.reload();
  const focused = document.activeElement?.getAttribute("href");
  document.querySelector("main").replaceWith(main);
  document.title = next.title;
  if (focused) document.querySelector(`main [href="${CSS.escape(focused)}"]`)?.focus();
  notifyMe();
  document.dispatchEvent(new Event("relay:swapped"));
};
const refresh = async () => {
  if (document.hidden) return;
  stale = false;
  const res = await fetch(location.href);
  if (!res.ok || res.redirected) return location.reload();
  await show(res);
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
      await show(await fetch("/notifications/web-push", { method: "POST", body: new URLSearchParams({ endpoint, p256dh: keys.p256dh, auth: keys.auth }) }));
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
document.addEventListener("visibilitychange", () => stale && refresh());
addEventListener("pageshow", (e) => e.persisted && refresh());
new EventSource("/events").addEventListener("changed", (e) => {
  if (stale || (core && e.data !== core)) return;
  stale = true;
  setTimeout(refresh, 1000);
});
