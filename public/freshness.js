(() => {
  if (window.__homebaseSnapshotFreshness) return;
  window.__homebaseSnapshotFreshness = true;

  // This clock only ages saved DOM data. It never requests or refreshes data.
  // Each independently rendered snapshot starts at its own server timestamp.
  // Persist its first-seen clocks on the DOM too, so restored markup cannot
  // restart its validity window. Wall elapsed catches suspended monotonic clocks;
  // monotonic elapsed prevents a backward wall-clock change extending validity.
  const baselines = new WeakMap();
  const rootSelector = "[data-snapshot-now][data-snapshot-kind]";
  const expiredText = "Expired saved data. Refresh the view to check for an update.";
  const maxDelay = 60000;
  let timer;

  function epoch(value) {
    const number = Number(value);
    return Number.isFinite(number) && number > 0 ? number : 0;
  }

  function owned(root, selector) {
    return Array.from(root.querySelectorAll(selector)).filter((element) => element.closest(rootSelector) === root);
  }

  function hide(element) {
    element.hidden = true;
    // Component display rules can otherwise override the browser's hidden rule.
    element.style.setProperty("display", "none", "important");
  }

  function note(root, marker, text) {
    let element = owned(root, `[${marker}]`)[0];
    if (!element) {
      element = document.createElement("p");
      element.setAttribute(marker, "");
      element.className = "snapshot-status";
      element.setAttribute("role", "status");
      root.append(element);
    }
    element.textContent = text;
    element.hidden = false;
    element.style.removeProperty("display");
  }

  function check() {
    const scroll = { x: window.scrollX, y: window.scrollY };
    window.clearTimeout(timer);
    timer = undefined;
    let nextDelay = Infinity;
    const elapsed = performance.now();
    document.querySelectorAll(rootSelector).forEach((root) => {
      let baseline = baselines.get(root);
      if (!baseline) {
		root.style.overflowAnchor = "none";
        const seenWall = epoch(root.dataset.snapshotSeenWall) || Date.now();
        const sameOrigin = Number(root.dataset.snapshotClockOrigin) === performance.timeOrigin;
        const seenElapsed = sameOrigin ? Number(root.dataset.snapshotSeenElapsed) : elapsed;
        baseline = { server: epoch(root.dataset.snapshotNow), elapsed: seenElapsed, wall: seenWall, age: 0 };
        root.dataset.snapshotSeenWall = String(seenWall);
        root.dataset.snapshotSeenElapsed = String(seenElapsed);
        root.dataset.snapshotClockOrigin = String(performance.timeOrigin);
        baselines.set(root, baseline);
      }
      baseline.age = Math.max(baseline.age, 0, elapsed - baseline.elapsed, Date.now() - baseline.wall);
      const now = baseline.server + baseline.age;
      const fresh = epoch(root.dataset.snapshotFresh);
      const expires = epoch(root.dataset.snapshotExpires);
      const payload = owned(root, "[data-snapshot-payload]");
      const clear = owned(root, "[data-snapshot-clear]");
      const hasData = payload.length > 0 || clear.length > 0;
      // Today uses ready for the same fresh state as the weather screen.
      const state = ["ready", "empty"].includes(root.dataset.state) ? "fresh" : root.dataset.state;
      const deadline = (at) => {
        if (at > now) nextDelay = Math.min(nextDelay, at - now);
      };

      if (hasData && (!baseline.server || !expires || now >= expires || state === "expired")) {
        root.dataset.state = "expired";
        // Retain the footprint while removing expired facts, keeping nearby
        // unsaved forms and the user's scroll position stable until refresh.
        root.style.minHeight = `${Math.ceil(root.getBoundingClientRect().height)}px`;
        payload.forEach(hide);
        clear.forEach(hide);
        owned(root, "[data-snapshot-status]").forEach(hide);
        note(root, "data-snapshot-expired", expiredText);
        return;
      }

      if (state !== "fresh" || !fresh || now >= fresh) {
        clear.forEach(hide);
        if (state === "fresh") {
          root.dataset.state = "stale";
          note(root, "data-snapshot-status", "Saved data is out of date. Refresh the view to check for an update.");
        }
      } else if (hasData) {
        deadline(fresh);
      }

      let expiredAlert = false;
      owned(root, "[data-alert-expires], [data-item-expires]").forEach((alert) => {
        const at = epoch(alert.dataset.alertExpires || alert.dataset.itemExpires);
        if (!at || at <= now) {
          hide(alert);
          expiredAlert = true;
        } else {
          deadline(at);
        }
      });
      if (expiredAlert && state === "fresh") {
        note(root, "data-snapshot-status", root.dataset.snapshotKind === "agenda"
          ? "Some saved events have ended. Open Calendar to check current plans."
          : "Saved alerts have expired. Refresh the view to check for an update.");
      }
      owned(root, "[data-agenda-count]").forEach((count) => {
        const visible = owned(root, "[data-agenda-event]").filter((row) => !row.hidden).length;
        count.textContent = root.dataset.agendaMore !== "0"
          ? `${visible} shown; more in Calendar` : `${visible} ${visible === 1 ? "event" : "events"}`;
      });
      if (hasData) deadline(expires);
    });
    // Expiring an item or revealing a status note must not move a nearby dirty
    // form. Flush layout before restoring any browser scroll-anchor adjustment.
    document.documentElement.getBoundingClientRect();
    if (window.scrollX !== scroll.x || window.scrollY !== scroll.y) window.scrollTo(scroll.x, scroll.y);
    // One bounded local timer for all roots. Hidden tabs recheck on return.
    if (!document.hidden && Number.isFinite(nextDelay)) {
      timer = window.setTimeout(check, Math.max(1, Math.min(maxDelay, Math.ceil(nextDelay))));
    }
  }

  document.addEventListener("visibilitychange", check);
  document.addEventListener("htmx:afterSwap", check);
  window.addEventListener("pageshow", check);
  check();
})();
