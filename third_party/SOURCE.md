# Source copies for selected compiled dependencies

The release archive includes these unmodified source ZIPs from the pinned Go modules used to build `dxo`. They are included so recipients of the executable can obtain the covered library source directly from the same archive. Each ZIP contains its module's source files and upstream `LICENSE` file. The license texts are also reproduced in `third_party/NOTICES.md`.

| Module | Source ZIP in this archive | SHA-256 of ZIP | Upstream version |
| --- | --- | --- | --- |
| `github.com/hashicorp/errwrap@v1.1.0` | `source/hashicorp-errwrap-v1.1.0.zip` | `209ae99bc039443e28e4d6bb66517d1756d9468b7578d31f1b63a28103d8e18c` | [v1.1.0](https://github.com/hashicorp/errwrap/tree/v1.1.0) |
| `github.com/hashicorp/go-multierror@v1.1.1` | `source/hashicorp-go-multierror-v1.1.1.zip` | `972cd841ee51fdeac69c5a301e57f8ea27aebf15fddd7f621d5c240f28c3000c` | [v1.1.1](https://github.com/hashicorp/go-multierror/tree/v1.1.1) |
| `github.com/juju/ratelimit@v1.0.2` | `source/juju-ratelimit-v1.0.2.zip` | `881dd22b8ec7dadbbb1e9d08ed7eb2c1f1ce8b6b4c48f739bb65f4c7d2ec12ed` | [v1.0.2](https://github.com/juju/ratelimit/tree/v1.0.2) |

The two HashiCorp modules are covered by MPL 2.0. The ratelimit module is covered by LGPLv3 with its upstream static-linking exception; its `LICENSE` file is in the ZIP and reproduced in `NOTICES.md`. A separate copy of the GNU GPLv3 text referred to by LGPLv3 is at `LICENSE.GPL-3.0` ([GNU original](https://www.gnu.org/licenses/gpl-3.0.txt)). None of these three module sources were changed for Dexo's binaries. If a later build modifies them, the source copies and notices must be updated for that build.

Dexo's own source, the local Apache-2.0 `github.com/nictuku/nettools` replacement, and the modified MIT Rain v2.2.1 fork (`third_party/rain`, including its original `LICENSE` and `DEXO_CHANGES.md`) are in the [Dexo repository](https://github.com/GetDexo/dexo). For a tagged release, use its matching tag; downloading the unmodified upstream Rain module will not reproduce this build. Other pinned module versions are listed in `NOTICES.md` and `go.mod`; their source archives can be retrieved with `go mod download module@version` from the Go module proxy. The ZIPs above are included to avoid depending on that external service for the three copyleft-covered modules.
