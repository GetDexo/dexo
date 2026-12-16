# Dexo website

This directory is the buildless static site for [getdexo.net](https://getdexo.net). It has no runtime package dependencies, analytics, cookies, or third-party scripts. The download page reads public release metadata from GitHub's API to show direct architecture-specific links, with the GitHub release page as a fallback. Fonts are self-hosted under `assets/fonts/` with their SIL Open Font License notices. The icon comes from `store/assets/dexo-300.png` in this repository. HTML, CSS, and JavaScript are maintained directly here.

## Preview locally

From the repository root:

```sh
cd site
python3 -m http.server 8000
```

Open `http://localhost:8000/`. Check the light and dark toggle, keyboard navigation, and mobile menu. The theme defaults to `prefers-color-scheme` and saves an explicit choice as `dexo-theme` in browser local storage.

## Cloudflare Pages Git integration

Connect **GetDexo/dexo** to Cloudflare Pages using the GitHub integration. Use:

| Setting | Value |
| --- | --- |
| Production branch | `main` |
| Root directory | Unset (repository root) |
| Framework preset | None |
| Build command | `exit 0` |
| Build output directory | `site` |

Cloudflare Pages deploys pushes to `main` and generates preview URLs for pull requests. No GitHub deployment Action, Cloudflare token, or build step is needed. Add `getdexo.net` and, if desired, `www.getdexo.net` as custom domains in the Pages dashboard after confirming DNS ownership. The repository does not configure or change DNS. `_headers` applies response security headers in Pages; it is not applied by `python3 -m http.server`.

## Publishing checklist

Before merging site changes, verify all local links and static assets, check `node --check` for each JavaScript file, run `node --test site/assets/*.test.cjs`, review desktop and narrow layouts in both themes, and compare product status claims with `docs/STATUS.md`, `docs/BROWSER.md`, and the latest public GitHub release. Direct release links are built from the latest release API response; the fallback links use `/releases/latest`, so the site does not hard-code a version. Browser store packages and signed installers must not be described as available until they are published.
