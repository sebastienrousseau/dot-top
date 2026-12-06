<!-- SPDX-License-Identifier: Apache-2.0 OR MIT -->

# Changelog

All notable changes are recorded here, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). dot-top ships at
the dot family version.

## Unreleased

### Added

- Signed releases: `.github/workflows/release.yml` builds a signed tag with
  goreleaser, writes a CycloneDX SBOM per archive, signs `SHA256SUMS` with a
  keyless Sigstore bundle, attests SLSA build provenance, and verifies the
  signature and checksums before publishing. The README's "Verify a release"
  says how to check them. Pull requests that change the release
  configuration run it as a snapshot.
- `make install` and `make uninstall` (honouring `PREFIX` and `DESTDIR`),
  `make build DEBUG=1` to keep symbols, and `make repro`, which CI runs to
  require bit-for-bit identical builds.
- `GOVERNANCE.md`, `ROADMAP.md`, `docs/ASSURANCE.md` (security assurance
  case), a code review section in `CONTRIBUTING.md`, and REUSE licence
  texts under `LICENSES/`.
- `internal/store`: fixed-capacity sample ring buffer with zero-allocation
  push.
- `internal/collect`: `Collector` interface, capabilities with reasons,
  and a scheduler that skips ticks on overrun.
- `internal/ui/graph`: braille graph renderer with a block fallback and
  zero-allocation incremental frames.
- `dot-top` CLI skeleton: `--help`, `--version`, `--verbose`,
  `--once --json` (`top/snapshot.v1`, empty collector list) and family
  exit codes.
- `dot-plugin.toml` manifest for the `top` domain.
