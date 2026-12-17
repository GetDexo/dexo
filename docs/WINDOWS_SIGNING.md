# Windows code signing and WinGet gate

Dexo v0.2.34 publishes an **unsigned** per-user NSIS installer. The direct
installer, Scoop, and Chocolatey install paths have passed hosted Windows
smokes. The WinGet community manifest is prepared and schema-valid, but it
must not be advertised as an available catalog install yet.

Three headless WinGet local-manifest runs downloaded the exact public setup,
verified its SHA-256, and then remained at `Starting package install`. The
[diagnostic run](https://github.com/GetDexo/dexo/actions/runs/50028952750)
shows WinGet 1.11.510 applied Mark of the Web zone 3, passed the explicit
NSIS `/S` switch, and started the installer process. The process did not
finish within ten minutes. No Dexo CLI was present after the step timed out.
The [WinGet team's report of a MotW security prompt hanging an unattended
install](https://github.com/microsoft/winget-cli/issues/4046) is consistent
with this trace, but it does not prove that the same prompt appeared here.
Keep the catalog submission pending until a signed installer passes an
interactive and a headless install, upgrade, and removal test.

## Preferred signing path

Apply to [SignPath Foundation](https://signpath.org/) for its free open-source
code-signing program. Its [eligibility and release
requirements](https://signpath.org/terms.html) require an actively maintained,
already released, entirely open-source project; Dexo's source and included
third-party notices must be audited against those conditions before applying.
The repository owner must complete SignPath's application and account setup.
The [GitHub integration](https://docs.signpath.io/trusted-build-systems/github)
can submit the GitHub-hosted release artifact with origin verification and
return a signed installer. Store its API token in a protected GitHub Actions
secret. Publish a code-signing policy on the website and require a human
release approval as SignPath specifies.

The Apple Developer account covers Apple signing and notarization; it is not a
Windows Authenticode identity. [Microsoft's Windows signing
guide](https://learn.microsoft.com/windows/apps/package-and-deploy/code-signing-options)
also lists Azure Artifact Signing, traditional certificates, and Microsoft
Store MSIX as distribution options. Dexo's free/open-source model makes
SignPath the first route to evaluate.

After signing is configured, build and sign the installer from the same
verified release archives, verify its Authenticode signature and publisher,
publish a new release with new checksums, update the WinGet and Chocolatey
manifests to that exact signed installer, and repeat the package-manager
smokes. Submit the WinGet community PR only after those tests pass. Do not
replace an existing release asset in place: package-manager hashes must refer
to immutable bytes.
