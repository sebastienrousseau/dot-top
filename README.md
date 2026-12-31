<!-- SPDX-License-Identifier: Apache-2.0 OR MIT -->

<h1 align="center">dot-top</h1>

<p align="center">
  What the machine and its AI coding agents are doing: a terminal system
  monitor that attributes processes to Claude Code and Codex sessions.
</p>

<p align="center">
  <a href="https://github.com/sebastienrousseau/dot-top/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/sebastienrousseau/dot-top/ci.yml?style=for-the-badge&logo=githubactions&logoColor=white" alt="CI" height="28" /></a>
  <a href="https://github.com/sebastienrousseau/dot-top/releases/latest"><img src="https://img.shields.io/github/v/release/sebastienrousseau/dot-top?style=for-the-badge" alt="Release" height="28" /></a>
  <a href="LICENSE-APACHE"><img src="https://img.shields.io/badge/license-Apache--2.0%20OR%20MIT-blue.svg?style=for-the-badge" alt="License: Apache-2.0 OR MIT" height="28" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.26-93450a.svg?style=for-the-badge&logo=go" alt="Go 1.26" height="28" /></a>
  <a href="https://www.bestpractices.dev/projects/15837"><img src="https://www.bestpractices.dev/projects/15837/badge" alt="OpenSSF Best Practices" height="28" /></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/sebastienrousseau/dot-top"><img src="https://api.scorecard.dev/projects/github.com/sebastienrousseau/dot-top/badge" alt="OpenSSF Scorecard" height="28" /></a>
</p>

> **First stage: the live view, on Linux and macOS.** `dot-top` shows processor,
> memory, disks, network, processes and the sessions of AI tools with their
> state. On Windows it measures nothing yet and says so. It ships
> signed releases in lockstep with the dot family.

---

## Contents

- [Install](#install) · [Verify a release](#verify-a-release) · [Requirements](#requirements) · [Quick Start](#quick-start)
- [The dot family](#the-dot-family) · [Capabilities at a glance](#capabilities-at-a-glance)
- [When not to use dot-top](#when-not-to-use-dot-top) · [Development](#development)
- [Security](#security) · [Documentation](#documentation)
- [Stability guarantees](#stability-guarantees) · [License](#license)

---

## Install

With [mise](https://mise.jdx.dev/):

```bash
mise use -g github:sebastienrousseau/dot-top@0.2.582
```

Pre-built archives for Linux, macOS and Windows (`amd64` and `arm64`) are
published on [GitHub Releases](https://github.com/sebastienrousseau/dot-top/releases);
verify them before installing ([Verify a release](#verify-a-release)).

Or build from source:

```bash
make build        # CGO_ENABLED=0; writes bin/dot-top
make install      # to /usr/local/bin; honours PREFIX and DESTDIR
make uninstall    # removes it again
```

`make build DEBUG=1` keeps debugging symbols; `make repro` builds twice and
checks the binaries are identical.

---

## Verify a release

Every release ships, next to its archives:

- `SHA256SUMS`, the SHA-256 of every archive and SBOM;
- `SHA256SUMS.sigstore.json`, a keyless [Sigstore](https://www.sigstore.dev/)
  signature of `SHA256SUMS`, made by this repository's release workflow;
- `<archive>.cyclonedx.json`, a CycloneDX SBOM for each archive;
- an SLSA build-provenance attestation for each archive, stored by GitHub.

Download the archive you want with `SHA256SUMS` and
`SHA256SUMS.sigstore.json`, then, with [cosign](https://github.com/sigstore/cosign)
v3 or later, check, in order, that the checksums were
signed by the release workflow of this repository for that tag, and that
your archive matches them (shown below for `v0.2.582`):

```bash
cosign verify-blob SHA256SUMS \
  --bundle SHA256SUMS.sigstore.json \
  --certificate-identity "https://github.com/sebastienrousseau/dot-top/.github/workflows/release.yml@refs/tags/v0.2.582" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --check --ignore-missing SHA256SUMS   # macOS: shasum -a 256 --check --ignore-missing
```

The certificate identity is who signed: only `release.yml` running on that
tag in `sebastienrousseau/dot-top` can produce it, so a signature made
anywhere else fails. To check where and how an archive was built:

```bash
gh attestation verify dot-top_0.2.582_linux_amd64.tar.gz --repo sebastienrousseau/dot-top
```

---

## Requirements

Go 1.26 (the toolchain is pinned in `go.mod`). Targets: Linux, macOS and
Windows on amd64 and arm64. The binary is pure Go (`CGO_ENABLED=0`).

---

## Quick Start

```bash
dot-top --once --json
# {"schema":"top/snapshot.v1","version":"0.2.582","collectors":[...]}
```

(A local `make build` without `VERSION=...` reports `"version":"dev"`.)
dot-top never fills in a number it did not measure; what it cannot measure
is `n/a`, with a reason.

### Alerts

The first line tells what needs you: an agent that waits for two minutes, a
budget of `dot agent budget show` that is spent or nearly, memory that is 95%
full, or a part that is too hot for a minute. `dot-top record start` writes each to
stderr when it begins. Your own limits go into `~/.config/dot/top/limits`:

```text
memory 90 5m          # more than 90% for five minutes
cpu 98 10m            # the processor has no limit unless you set one
disk-temperature off
agent-waits 10m
```

---

## The dot family

dot-top provides `dot top` and the binary `dot-top` in the dot command
family (ADR-020 in the [dotfiles](https://github.com/sebastienrousseau/dotfiles)
repository). Every family repository ships at the same family version.

---

## Capabilities at a glance

| Area | Capability | Status |
| :--- | :--- | :--- |
| Store | Fixed-capacity ring buffer of samples, zero-allocation push | built |
| Scheduling | One goroutine per collector; overruns skip ticks | built |
| Rendering | Braille graph (2x4 dots per cell) and block fallback, zero allocations per frame | built |
| CLI | `--help`, `--version`, `--verbose`, `--once --json`, family exit codes | built |
| Collectors | CPU, memory, disk, network, processes | built on Linux and macOS |
| Agents | The state of each session, from the hooks of `dot cli hook` | built |
| Agent attribution | Processor and memory of each session, with all that it started | built on Linux and macOS |
| History | `dot-top record start`, then `dot-top report --by agent`, `model` or `project`, `--days`, `--json` | built on Linux and macOS |
| Replay | `dot-top record show`: a recording on the same screen, moved with the arrows, without the processes | built on Linux and macOS |
| Hardware | Temperatures, graphics card (AMD, Intel, NVIDIA), power, waiting (PSI) | built on Linux; Intel and NVIDIA are tested on recorded values only, not on a card; macOS tells the load of the card and its memory, but not temperatures or power |
| Alerts | An agent that waits for you, a spent budget of the AI policy, memory or heat over its limit; yours in `~/.config/dot/top/limits` | built on Linux and macOS; heat on Linux |
| Prompt cache | Tokens, hit rate and the last miss with its reason (`--view agents`) | built for Claude Code, Codex and Gemini CLI, whose cache promises nothing, so its misses have no reason |
| Control | End, suspend, resume or slow a process; never one that reused its PID | built on Linux and macOS |
| Live view | A quarter to a whole screen; sort, find, pause; at most 1% of a core and 20 MiB (`make budget`); a day without growing (`make soak`) | built |

---

## When not to use dot-top

- On Windows: it measures nothing there yet.
- On macOS, to see what another user's processes take: macOS tells that only
  to root, so they show n/a.
- For fleet or remote monitoring: dot-top reads the local host only and
  makes no network connections.
- To be called at night: its alerts are on its screen, or on stderr of
  `dot-top record start`. It sends no message, and keeps recordings for 30 days.

---

## Development

```bash
make lint test build bench
```

See [`DEVELOPMENT.md`](DEVELOPMENT.md) for every gate and how CI runs it.

---

## Security

Report vulnerabilities privately according to [`SECURITY.md`](SECURITY.md).

dot-top is designed to read process tables and agent transcripts, signal
only processes owned by the same user, and never use the network. It sends
no telemetry. It is pure Go with cgo disabled.

---

## Documentation

- `man dot-top`, which `make install` and each archive of a release have ([source](man/dot-top.1)).
- API reference: [pkg.go.dev](https://pkg.go.dev/github.com/sebastienrousseau/dot-top) once the module is published.
- Developer docs: [`DEVELOPMENT.md`](DEVELOPMENT.md), [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and the security assurance case, [`docs/ASSURANCE.md`](docs/ASSURANCE.md).
- Project: [`ROADMAP.md`](ROADMAP.md), [`GOVERNANCE.md`](GOVERNANCE.md), [`CONTRIBUTING.md`](CONTRIBUTING.md). Report bugs and ideas in [GitHub issues](https://github.com/sebastienrousseau/dot-top/issues).
- Family map: [dotfiles](https://github.com/sebastienrousseau/dotfiles), ADR-020 (command names) and ADR-021 (lockstep version).

---

## Stability guarantees

The CLI follows the dot family contract: a removed or renamed command works
with a warning for one family release, and a change to a `--json` document's
shape bumps its schema version (currently `top/snapshot.v1`).

---

## License

Dual-licensed under [Apache-2.0](LICENSE-APACHE) or [MIT](LICENSE-MIT), at
your option. Contributions are accepted under the same terms.
