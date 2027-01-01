<!-- SPDX-License-Identifier: Apache-2.0 OR MIT -->

# Changelog

All notable changes are recorded here, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). dot-top ships at
the dot family version.

## [Unreleased]

## [0.2.584]

What it does has not changed.

## [0.2.583] - 2027-01-01

## [0.2.583] - 2027-01-01

Shipped in lockstep with `dotfiles` `v0.2.583` (ADR-021).

### Added

- A manual page, `man dot-top`, in `make install` and in each archive.
- `dot-top` shows a live view on Linux and macOS: processor, memory, disks, network,
  the sessions of AI tools with their state, and the processes. It fits a
  quarter of a screen and fills a whole one. Keys: `?`.
- `t` shows the processes as a tree, `enter` tells more about one, and `x`
  ends, suspends, resumes or slows it. A process that got the PID of the one
  you chose is not touched.
- Each agent's line shows what it takes with all that it started, or n/a
  where two sessions of a tool share a folder.
- One line for the hardware. On Linux: temperatures, the graphics card (AMD,
  Intel and NVIDIA), power, and how long programs waited for the processor,
  the disk or memory. On macOS: the graphics card. What a computer does not tell is left out, and a card
  that sleeps is not woken. Intel and NVIDIA are tested on recorded values
  only, not on a card.
- Warnings and alarms take the colours of the dotfiles theme, where they reach
  a contrast of 7:1 on its background and the terminal shows all colours. Over
  ssh the terminal's own colours stay.
- `a`, or `--view agents`, shows the agents alone, each with the tokens of
  its last request, how much of its prompts the cache served, and why the
  cache was last missed: another model, a compaction, a pause that was too
  long, or a changed prompt. For Claude Code, Codex and Gemini CLI (no reason there: Google promises no cache). Only numbers, times and names
  of models are read from a transcript.
- `dot-top record start` keeps what it sees every ten seconds, for 30 days, in
  `~/.local/state/dot/top`; it runs only when you start it. `dot-top report`
  tells from it how long each agent, or each project or model (`--by`), ran,
  waited for you, and what it took. Damage to a recording costs one minute.
- `dot-top record show` goes through the recordings on the same screen: left and
  right a minute, up and down an hour. `--days` takes in earlier days. With `--json`
  it lists the days that are recorded.
- The first line of the live view tells what needs you: an agent that waits,
  a budget of your AI policy that is spent or nearly, full memory, heat. Your
  own limits go into `~/.config/dot/top/limits`; a fault in that file is named
  and nothing starts. `dot-top record start` writes each alert to stderr once.
- `dot-top --once` prints what it measured, and with `--json` the same as
  `top/snapshot.v1`.
- `make budget` proves on the real program that the live view stays within
  1% of a core and 20 MiB with 600 processes. CI runs it.
- `make mutate` plants faults in the code that ends processes and in the
  alerts, and fails when the tests notice fewer than 80%. CI runs it.

### Changed

- Without a terminal `dot-top` exits 64 and names `--once`.

## [0.2.582] - 2026-12-31

Shipped in lockstep with `dotfiles` `v0.2.582` (ADR-021). No code changes.

### Changed

- Synchronized `dot-plugin.toml` and the `README.md` install and
  verification commands to `0.2.582`.

## [0.2.581] - 2026-12-30

Shipped in lockstep with `dotfiles` `v0.2.581` (ADR-021). No code changes.

### Changed

- Synchronized `dot-plugin.toml` and the `README.md` install and
  verification commands to `0.2.581`.

## [0.2.580] - 2026-12-29

Shipped in lockstep with `dotfiles` `v0.2.580` (ADR-021). No code changes.

### Changed

- Synchronized `dot-plugin.toml` and the `README.md` install and
  verification commands to `0.2.580`.

## [0.2.579] - 2026-12-29

Shipped in lockstep with `dotfiles` `v0.2.579` (ADR-021). No code changes.
Versions 0.2.568 to 0.2.578 of the family had no release here.

### Changed

- Synchronized `dot-plugin.toml` and the `README.md` install and
  verification commands to `0.2.579`.
- Updated the pinned GitHub Actions: `step-security/harden-runner` 2.24.1
  and `github/codeql-action`.

## [0.2.567] - 2026-12-09

Shipped in lockstep with `dotfiles` `v0.2.567` (ADR-021). No code changes.

### Changed

- Synchronized `dot-plugin.toml` and the `README.md` install and
  verification commands to `0.2.567`.

## [0.2.566] - 2026-12-07

Shipped in lockstep with `dotfiles` `v0.2.566` (ADR-021).

### Changed

- Updated `README.md` and `ROADMAP.md` after the initial `v0.2.565` release:
  added `mise` and GitHub Releases install instructions, concrete `v0.2.566`
  Cosign and SLSA attestation verification commands, CI and release badges,
  and the active `top/snapshot.v1` stability policy while keeping the honest
  foundation-stage status notice.
- Synchronized `dot-plugin.toml` to `0.2.566`.

## [0.2.565] - 2026-12-07

First tagged release, shipped in lockstep with `dotfiles` `v0.2.565` (ADR-021).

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

### Changed

- Synchronized `dot-plugin.toml` to `0.2.565` (`intelligence` alias marked removed past `0.2.538`) and updated pinned GitHub Actions (`step-security/harden-runner` `2.24.0`, `github/codeql-action` `4.39.5`, `sigstore/cosign-installer` `4.1.4`).
