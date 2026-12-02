(() => {
  // Delegated listeners survive fragment/history swaps. Re-evaluating this
  // script must not install a second set of handlers or create provider work.
  if (window.__homebaseWeatherUI) return;
  window.__homebaseWeatherUI = true;

  const requests = new WeakMap();
  const activeRequests = new Map();
  const targetIDs = new Set(["weather-content", "radar-panel"]);
  const rail = () => document.getElementById("weather-hour-rail");

  function updateRailControls() {
    const list = rail();
    if (!list) return;
    const overflow = list.scrollWidth > list.clientWidth + 2;
    document.querySelectorAll("[data-weather-scroll]").forEach((button) => {
      button.hidden = !overflow;
      button.disabled = button.dataset.weatherScroll === "previous"
        ? list.scrollLeft <= 1
        : list.scrollLeft + list.clientWidth >= list.scrollWidth - 1;
    });
  }

  function syncFormContext() {
    const content = document.getElementById("weather-content");
    const form = document.querySelector(".weather-units-form");
    if (!content || !form) return;
    // Only hidden view context changes. The user's unsaved units selection
    // stays untouched when an hourly/day fragment arrives.
    const hour = form.querySelector('input[name="hour"]');
    const expanded = form.querySelector('input[name="expanded"]');
    if (hour) hour.value = content.dataset.selectedHour || "0";
    if (expanded) expanded.value = content.dataset.expanded === "true" ? "1" : "";
  }

  function rememberView(state) {
    const target = document.getElementById(state.targetID);
    const list = rail();
    state.x = window.scrollX;
    state.y = window.scrollY;
    state.left = list ? list.scrollLeft : 0;
    state.focusID = target && target.contains(document.activeElement)
      ? document.activeElement.id : "";
    state.openDays = target
      ? Array.from(target.querySelectorAll(".weather-day[open]"), (day) => day.id)
      : [];
  }

  function restoreView(state, focus) {
    const list = rail();
    if (list && state.targetID === "weather-content") list.scrollLeft = state.left;
    for (const id of state.openDays) {
      const day = document.getElementById(id);
      if (day instanceof HTMLDetailsElement) day.open = true;
    }
    if (focus && state.focusID) {
      const control = document.getElementById(state.focusID);
      if (control) control.focus({ preventScroll: true });
    }
    window.scrollTo(state.x, state.y);
    updateRailControls();
  }

  function showFailure(targetID) {
    const status = document.getElementById("weather-request-status");
    if (!status) return;
    status.textContent = targetID === "radar-panel"
      ? "Radar could not be loaded. Your saved view has been kept. Use the radar button to try again explicitly."
      : "The requested forecast view could not be loaded. Your current view has been kept. Choose an hour or day again to retry.";
    status.hidden = false;
  }

  function showLocationConflict() {
    const status = document.getElementById("weather-request-status");
    if (!status) return;
    status.textContent = "The household weather location changed. Your current forecast and unsaved units selection have been kept. ";
    const link = document.createElement("a");
    link.href = "/weather";
    link.textContent = "Reload weather for the new location";
    status.append(link);
    status.hidden = false;
  }

  document.addEventListener("click", (event) => {
    const button = event.target.closest("[data-weather-scroll]");
    const list = rail();
    if (!button || !list || button.disabled) return;
    const direction = button.dataset.weatherScroll === "previous" ? -1 : 1;
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    list.scrollBy({
      left: direction * list.clientWidth * 0.75,
      behavior: reduceMotion ? "auto" : "smooth",
    });
  });

  document.addEventListener("scroll", (event) => {
    if (event.target.id === "weather-hour-rail") updateRailControls();
  }, true);
  window.addEventListener("resize", updateRailControls);

  document.addEventListener("htmx:beforeRequest", (event) => {
    const { target, xhr } = event.detail;
    if (!target || !xhr || !targetIDs.has(target.id)) return;
    const state = { targetID: target.id, locationVersion: target.dataset.locationVersion };
    rememberView(state);
    requests.set(xhr, state);
    activeRequests.set(target.id, xhr);
    const status = document.getElementById("weather-request-status");
    if (status) status.hidden = true;
  });

  document.addEventListener("htmx:beforeSwap", (event) => {
    const state = requests.get(event.detail.xhr);
    if (!state) return;
    if (activeRequests.get(state.targetID) !== event.detail.xhr) {
      event.detail.shouldSwap = false;
      return;
    }
    let conflict = event.detail.xhr.status === 409;
    if (!conflict && event.detail.shouldSwap) {
      const incoming = new DOMParser().parseFromString(event.detail.xhr.responseText, "text/html").getElementById(state.targetID);
      const current = document.getElementById(state.targetID);
      conflict = Boolean(incoming && current && (
        incoming.dataset.locationVersion !== current.dataset.locationVersion ||
        incoming.dataset.locationVersion !== state.locationVersion
      ));
    }
    if (conflict) {
      state.conflict = true;
      event.detail.shouldSwap = false;
      showLocationConflict();
      return;
    }
    // Capture again immediately before the swap, so scrolling or changing
    // focus while a slow request is pending remains the user's choice.
    if (event.detail.shouldSwap) rememberView(state);
  });

  document.addEventListener("htmx:afterSwap", (event) => {
    const state = requests.get(event.detail.xhr);
    syncFormContext();
    if (state && activeRequests.get(state.targetID) === event.detail.xhr) restoreView(state, false);
    updateRailControls();
  });

  document.addEventListener("htmx:afterSettle", (event) => {
    const state = requests.get(event.detail.xhr);
    if (state && activeRequests.get(state.targetID) === event.detail.xhr) {
      restoreView(state, true);
      activeRequests.delete(state.targetID);
      requests.delete(event.detail.xhr);
    }
  });

  document.addEventListener("htmx:afterRequest", (event) => {
    const state = requests.get(event.detail.xhr);
    if (state && (event.detail.failed || state.conflict)) {
      if (activeRequests.get(state.targetID) === event.detail.xhr) {
        if (state.conflict || event.detail.xhr.status === 409) showLocationConflict();
        else showFailure(state.targetID);
        activeRequests.delete(state.targetID);
      }
      requests.delete(event.detail.xhr);
    }
  });

  updateRailControls();
  syncFormContext();
})();
