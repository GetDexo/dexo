"use strict";

(() => {
  const key = "dexo-theme";
  const media = window.matchMedia?.("(prefers-color-scheme: dark)");
  let preference = null;
  try {
    const stored = localStorage.getItem(key);
    if (stored === "light" || stored === "dark") preference = stored;
  } catch (_) {
    // The system preference still works if browser storage is unavailable.
  }

  if (preference) document.documentElement.dataset.theme = preference;

  const activeTheme = () => preference || (media?.matches ? "dark" : "light");
  const updateButton = () => {
    const button = document.getElementById("theme-toggle");
    const icon = document.querySelector(".brand .mark");
    if (icon) icon.src = activeTheme() === "dark" ? "/ui/logo-dark.png" : "/ui/logo.png";
    if (!button) return;
    const next = activeTheme() === "dark" ? "light" : "dark";
    button.textContent = `${next[0].toUpperCase()}${next.slice(1)} mode`;
    button.setAttribute("aria-label", `Switch to ${next} mode`);
  };

  document.addEventListener("DOMContentLoaded", () => {
    updateButton();
    document.getElementById("theme-toggle")?.addEventListener("click", () => {
      preference = activeTheme() === "dark" ? "light" : "dark";
      document.documentElement.dataset.theme = preference;
      try { localStorage.setItem(key, preference); } catch (_) { /* System fallback remains available. */ }
      updateButton();
    });
  });
  media?.addEventListener?.("change", updateButton);
})();
