(() => {
  const input = document.getElementById("sports-team-filter");
  const options = document.getElementById("sports-team-options");
  if (!input || !options) return;
  input.addEventListener("input", () => {
    const query = input.value.trim().toLocaleLowerCase();
    let shown = 0;
    options.querySelectorAll("[data-team-choice]").forEach((choice) => {
      const checked = choice.querySelector("input").checked;
      choice.hidden = !checked && !choice.textContent.toLocaleLowerCase().includes(query);
      if (!choice.hidden) shown++;
    });
    document.getElementById("sports-team-filter-status").textContent = `${shown} teams shown. Checked teams remain visible.`;
  });
})();
