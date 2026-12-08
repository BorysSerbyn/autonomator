navigator.serviceWorker?.register("/sw.js");
const core = document.body.dataset.core;
let stale = false;
const refresh = async () => {
  if (document.hidden) return;
  stale = false;
  const res = await fetch(location.href);
  if (!res.ok || res.redirected) return location.reload();
  const next = new DOMParser().parseFromString(await res.text(), "text/html");
  const focused = document.activeElement?.getAttribute("href");
  document.querySelector("main").replaceWith(next.querySelector("main"));
  document.title = next.title;
  if (focused) document.querySelector(`main [href="${CSS.escape(focused)}"]`)?.focus();
};
document.addEventListener("visibilitychange", () => stale && refresh());
addEventListener("pageshow", (e) => e.persisted && refresh());
new EventSource("/events").addEventListener("changed", (e) => {
  if (stale || (core && e.data !== core)) return;
  stale = true;
  setTimeout(refresh, 1000);
});
