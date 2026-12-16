const DexoAuth = (() => {
  function validateURL(raw) {
    let url;
    try { url = new URL(raw); } catch { throw new Error("Authenticated files require an HTTPS URL."); }
    if (url.protocol !== "https:" || !url.hostname || url.username || url.password || url.hash) {
      throw new Error("Authenticated files require an HTTPS URL without credentials or a fragment.");
    }
  }

  function validateFTPSURL(raw, expectedScheme) {
    let url;
    try { url = new URL(raw); } catch { throw new Error("Authenticated FTPS files require an ftps:// URL."); }
    if (!["ftps:", "ftpes:"].includes(url.protocol) || (expectedScheme && url.protocol !== `${expectedScheme}:`) || !url.hostname || url.username || url.password || url.hash || url.search) {
      throw new Error("Authenticated FTPS files require an ftps:// or ftpes:// URL without embedded credentials, query, or fragment.");
    }
  }

  async function capture(api, usernameInput, passwordInput) {
    const credentials = { username: usernameInput.value, password: passwordInput.value };
    usernameInput.value = "";
    passwordInput.value = "";
    try {
      if (!credentials.username || !credentials.password) throw new Error("Enter a username and password.");
      const result = await api("/v1/ui/credentials/basic", { method: "POST", body: credentials });
      if (!/^dexo-secret:v1:[A-Za-z0-9_-]{43}$/.test(result?.secret_ref || "")) {
        throw new Error("The vault returned an invalid credential reference.");
      }
      return result.secret_ref;
    } finally {
      credentials.username = "";
      credentials.password = "";
    }
  }

  return { validateURL, validateFTPSURL, capture };
})();

if (typeof module !== "undefined") module.exports = DexoAuth;
