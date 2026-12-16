# Build Dexo archives

From the repository root with Go 1.23 or newer:

```sh
go run ./scripts/release -version v0.1.0 -out dist
```

The output directory must be empty. This builds `dxo`, `dexo-native-host`, and `dexo-host-install` for macOS, Linux, and Windows on amd64 and arm64, with `CGO_ENABLED=0`. It creates `.tar.gz` archives for macOS and Linux, `.zip` archives for Windows, and a `SHA256SUMS` file. The archives also contain the current browser extension source and install guidance. The build uses `-trimpath` and fixed archive timestamps.

For one target during development:

```sh
go run ./scripts/release -version v0.1.0 -targets darwin/arm64 -out /tmp/dexo-release-check
```

Pushing a `v*` tag triggers `.github/workflows/release.yml`. It runs the tests, builds all six archives, and creates a **draft** GitHub release for human review. The workflow does not sign binaries or publish the release.
