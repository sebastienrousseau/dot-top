<!-- SPDX-License-Identifier: Apache-2.0 OR MIT -->

# Development

## Toolchain

- Go: `go.mod` pins `go 1.26.0` and `toolchain go1.26.10`; with
  `GOTOOLCHAIN=auto` (the default) the right toolchain is fetched.
- golangci-lint v2 (CI pins v2.13.2), for example `mise use golangci-lint@2`.
- goreleaser v2, only to test release packaging.

## Gates

Run each of these before pushing; CI (`.github/workflows/ci.yml`) runs
the same ones on Ubuntu and macOS.

| Gate | Command |
| :--- | :--- |
| Formatting | `gofmt -l .` (must print nothing) |
| Vet | `go vet ./...` |
| Tests with the race detector | `go test -race ./...` |
| Pure-Go build | `CGO_ENABLED=0 go build ./...` |
| Lint and complexity ceilings | `golangci-lint run ./...` |

`make lint test build` runs them all. `make bench` runs the benchmarks.
`go test -short ./...` skips the test that builds the binary.

The race detector needs cgo, so `make test` enables it for tests only;
shipped binaries are always built with `CGO_ENABLED=0`.

## Test layout

- Unit tests sit beside the code (`*_test.go`).
- `internal/archtest` checks import rules across the module.
- `cmd/dot-top` tests drive `run()` with captured output and also build
  and run the binary once.

## Release model

Releases follow the dot family's lockstep version. The maintainer pushes a
signed `vX.Y.Z` tag; `.github/workflows/release.yml` then runs goreleaser
(`.goreleaser.yaml`), which builds the archives, a CycloneDX SBOM per
archive (syft) and `SHA256SUMS`, signs `SHA256SUMS` with a keyless Sigstore
bundle and creates the release as a draft. The workflow verifies the
signature and checksums the way a user would (README, "Verify a release"),
attests SLSA build provenance for each archive, and only then publishes the
release. None has been made yet.

A pull request that changes `.goreleaser.yaml` or `release.yml` runs the
same build, signing and verification as a snapshot, and publishes nothing.
To check packaging locally (needs syft; signing only works in CI):
`goreleaser release --snapshot --clean --skip=sign`.
