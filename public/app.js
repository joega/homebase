const timezoneField = document.querySelector("[data-suggest-timezone]");
if (timezoneField) {
  try {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (zone) timezoneField.value = zone;
  } catch {
    // The server-provided UTC value remains usable without browser support.
  }
}
