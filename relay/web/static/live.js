navigator.serviceWorker?.register("/sw.js");
const core = document.body.dataset.core;
let stale = false;
const reload = () => document.hidden || location.reload();
document.addEventListener("visibilitychange", () => stale && reload());
new EventSource("/events").addEventListener("changed", (e) => {
  if (stale || (core && e.data !== core)) return;
  stale = true;
  setTimeout(reload, 1000);
});
