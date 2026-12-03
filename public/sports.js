(() => {
  // Scores are never fetched here. Retire group labels/counts when the shared
  // local freshness helper ages the saved rows, including after tab suspension.
  if (window.__homebaseSportsGroups) return;
  window.__homebaseSportsGroups = true;
  function update() {
    document.querySelectorAll(".sports-game-group").forEach((group) => {
      const heading = group.querySelector("[data-sports-group-label]");
      if (!heading) return;
      const rows = Array.from(group.querySelectorAll(".sports-game"));
      const usable = rows.filter((row) => row.dataset.state !== "expired");
      const label = heading.dataset.sportsGroupLabel;
      const stale = usable.some((row) => row.dataset.state !== "fresh");
      heading.textContent = usable.length
        ? `${stale ? "Saved " + label.toLowerCase() : label} · ${usable.length}`
        : `Saved ${label.toLowerCase()} · Expired`;
    });
  }
  const root = document.querySelector(".sports-results");
  if (!root) return;
  new MutationObserver(update).observe(root, {
    subtree: true,
    attributes: true,
    attributeFilter: ["data-state"],
  });
  update();
})();
