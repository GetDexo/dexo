# DHT compatibility module

This Dexo-authored module supplies the three APIs used by Rain's `github.com/nictuku/dht` dependency: `DottedPortToBinary`, `BinaryToDottedPort`, and `NewThrottler` / `ClientThrottle.CheckBlock` / `Stop`. It uses only the Go standard library. The module path matches the upstream import, and the root `go.mod` replaces that import with this directory. No upstream `nettools` source files are included.

Compact addresses are six bytes: four IPv4 bytes followed by a big-endian port. Malformed, IPv6, and zero-port addresses return an empty string. The throttler enforces a rolling one-minute request limit per host, retains at most `maxHosts` hosts in least-recently-used order, and has no background worker. An evicted host starts a fresh window if it sends another request.

The module is licensed under Apache-2.0; see `LICENSE` in this directory. Run `go test ./...` from here to test it independently.
