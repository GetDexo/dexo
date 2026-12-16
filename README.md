# Dexo

Dexo is an early cross-platform download manager built in Go. The `dxo` CLI and future desktop UI will control the same local job service. Browser extensions will submit jobs to that service.

## Build and run

Requires Go 1.23 or newer.

```sh
go build -o dxo ./cmd/dxo
./dxo add -o ./archive.zip -parts 4 https://example.com/archive.zip
./dxo ps
./dxo inspect JOB_ID
./dxo pause JOB_ID
./dxo resume JOB_ID
./dxo cancel JOB_ID
./dxo ps -a -json
```

The first job command starts the local service automatically. Run `./dxo serve` if you prefer to keep it in the foreground. Jobs are stored in your user config directory under `dexo/jobs.json`; set `DEXO_HOME` to use a different directory. It listens only on `127.0.0.1:39009` and requires a private bearer token saved in the same directory. Only one service instance can bind that address.

The queue runs one job at a time. Queued and running jobs survive a service restart. `pause` and `cancel` stop network work and keep the job record. **Transfer bytes are not yet retained on pause:** `resume` starts that download again from the beginning. Persistent byte-level resume and progress reporting are next.

For a one-shot download without the service:

```sh
./dxo get -o ./archive.zip -parts 4 https://example.com/archive.zip
```

The HTTP engine validates byte-range responses and joins parallel parts when the server provides a strong validator; otherwise it uses one connection. It never overwrites an existing destination.

Site downloads use an optional installed [yt-dlp](https://github.com/yt-dlp/yt-dlp) executable:

```sh
./dxo site -dir ./downloads 'https://example.com/watch?v=123'
```

Site downloads are not yet managed by the shared queue. Some formats require FFmpeg.

## Verify

```sh
go test ./...
go vet ./...
```

See the [product and engineering plan](docs/PLAN.md) for the UI, browser integrations, protocol roadmap, and pricing hypothesis.
