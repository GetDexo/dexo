"use strict";

window.DexoBootstrap = {
  launchCode() {
    const code = new URLSearchParams(location.hash.slice(1)).get("code");
    if (location.hash) history.replaceState(null, "", location.pathname + location.search);
    return code;
  },
  async exchangeLaunchCode(code) {
    const response = await fetch("/v1/ui/exchange", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code }),
      credentials: "omit",
      mode: "same-origin",
      cache: "no-store",
    });
    if (!response.ok) throw new Error("This UI launch link expired or was already used. Run dxo ui again.");
    const result = await response.json();
    if (!/^[a-f0-9]{64}$/.test(result.token || "")) throw new Error("The service returned an invalid UI token.");
    sessionStorage.setItem("dexoToken", result.token);
    return result.token;
  },
};
