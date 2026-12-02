const timezoneField = document.querySelector("[data-suggest-timezone]");
if (timezoneField) {
  try {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (zone) timezoneField.value = zone;
  } catch {
    // The server-provided UTC value remains usable without browser support.
  }
}

// Native details remains usable without JavaScript. These listeners only add
// expected dismissal; they never refresh content or touch open form values.
const settingsMenu = document.querySelector(".settings-menu");
if (settingsMenu) {
  document.addEventListener("click", (event) => {
    if (settingsMenu.open && !settingsMenu.contains(event.target)) {
      settingsMenu.open = false;
    }
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && settingsMenu.open) {
      settingsMenu.open = false;
      settingsMenu.querySelector("summary").focus();
    }
  });
}
