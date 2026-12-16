(() => {
  const api = globalThis.browser || chrome;
  const firefox = Boolean(globalThis.browser);
  const button = document.querySelector("#theme-toggle");
  const label = document.querySelector("#theme-label");
  const root = document.documentElement;
  const system = globalThis.matchMedia?.("(prefers-color-scheme: dark)");
  const modes = ["system", "light", "dark"];
  let preference = "system";

  function syncToolbarIcon(dark) {
    if (!api.action?.setIcon) return;
    const suffix = dark ? "-dark" : "";
    const path = Object.fromEntries([16, 32, 48, 128].map((size) => [size, `icons/dexo-${size}${suffix}.png`]));
    try {
      const result = api.action.setIcon({ path });
      result?.catch?.(() => {});
    } catch (_) { /* Popup appearance still works if the toolbar API is unavailable. */ }
  }

  function storedTheme() {
    if (firefox) return api.storage.local.get({ theme: "system" }).then((data) => data.theme);
    return new Promise((resolve, reject) => api.storage.local.get({ theme: "system" }, (data) => {
      const error = api.runtime.lastError;
      error ? reject(new Error(error.message)) : resolve(data.theme);
    }));
  }

  function saveTheme(value) {
    if (firefox) return api.storage.local.set({ theme: value });
    return new Promise((resolve, reject) => api.storage.local.set({ theme: value }, () => {
      const error = api.runtime.lastError;
      error ? reject(new Error(error.message)) : resolve();
    }));
  }

  function render() {
    if (preference === "system") root.removeAttribute("data-theme");
    else root.setAttribute("data-theme", preference);
    const dark = preference === "dark" || (preference === "system" && system?.matches);
    const icon = document.querySelector(".brand img");
    if (icon) icon.src = dark ? "icons/dexo-32-dark.png" : "icons/dexo-32.png";
    syncToolbarIcon(dark);
    const next = modes[(modes.indexOf(preference) + 1) % modes.length];
    label.textContent = preference[0].toUpperCase() + preference.slice(1);
    button.setAttribute("aria-label", `Appearance: ${preference}. Activate to use ${next} appearance.`);
    button.title = `Appearance: ${preference}; follows your browser when set to system`;
    // Keep the system option responsive to OS changes without persisting an
    // inferred light/dark value as if it were a user choice.
    button.setAttribute("data-effective-theme", preference === "system" ? (system?.matches ? "dark" : "light") : preference);
  }

  button.addEventListener("click", async () => {
    preference = modes[(modes.indexOf(preference) + 1) % modes.length];
    render();
    try { await saveTheme(preference); }
    catch { button.title = "Appearance changed for this popup, but the choice could not be saved."; }
  });
  system?.addEventListener?.("change", () => { if (preference === "system") render(); });

  (async () => {
    try {
      const stored = await storedTheme();
      if (modes.includes(stored)) preference = stored;
    } catch { /* System appearance remains usable when extension storage fails. */ }
    render();
    button.disabled = false;
  })();
})();
