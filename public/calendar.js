(() => {
  // Initial presentation only. This never polls, fetches or replaces forms.
  const timeline = document.querySelector("[data-calendar-scroll]");
  if (timeline && !timeline.dataset.calendarPositioned) {
    timeline.dataset.calendarPositioned = "true";
    timeline.scrollTop = Number(timeline.dataset.scrollTop) || 0;
  }
})();
