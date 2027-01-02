# lab

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

These test environments use packages from `internal/`. The test code belongs to the loft module because Go restricts imports from `github.com/a3app/loft/internal/…` to code within the parent tree.

The command-line tools (`loft`, `loft-front`, `loft-probe`, `loft-bench`) are in [`clients/go/cmd`](../clients/go/cmd/). The `make client`, `make front`, `make probe` and `make bench` targets write to `dist/clients/go/`. The repository’s `.gitignore` excludes binaries that `go build` creates in the project root.

| Test environment | Purpose |
|--|--|
| [`devstand`](devstand/) | Run the panel and administration service locally with `make panel-dev`. The test environment simulates `systemctl`. |
| [`innerbench`](innerbench/) | Run `go run ./lab/innerbench` to measure the combined throughput of `Seal` and `Open` for each inner AEAD in MB/s on the local CPU. |

Private benchmarks are stored locally in `../loft-research/stands`, outside this repository.
