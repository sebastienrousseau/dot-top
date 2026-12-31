// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/host"
)

// Exit codes from the dot family contract (ADR-020, N10).
const (
	exitOK      = 0
	exitFailed  = 1
	exitUsage   = 64
	exitUnknown = 127
)

// snapshotSchema identifies the --json document.
const snapshotSchema = "top/snapshot.v1"

const usage = `Usage: dot-top [options] [command]

What the machine and its agents are doing.
Without a command it shows a live view; ? there lists the keys.

Commands:
  measure          Sample once and print the result (same as --once)
  report show      Usage report (planned, not built)

Options:
  -h, --help       Show this help and exit
  -V, --version    Print the version and exit
  -v, --verbose    Log diagnostics to stderr
      --view NAME  Start with "agents" alone, or with "all" (the default)
      --once       Sample once, print, and exit
      --json       With --once or measure: print a top/snapshot.v1 document
`

type options struct {
	help, version, verbose, once, json bool
	view                               string
	command                            []string
}

var errUsage = errors.New("usage")

func parseArgs(args []string) (options, error) {
	var o options
	flags := map[string]*bool{
		"-h": &o.help, "--help": &o.help,
		"-V": &o.version, "--version": &o.version,
		"-v": &o.verbose, "--verbose": &o.verbose,
		"--once": &o.once, "--json": &o.json,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			o.command = append(o.command, args[i+1:]...)
			break
		}
		if a == "--view" {
			if i++; i == len(args) || args[i] != "agents" && args[i] != "all" {
				return o, fmt.Errorf("%w: --view needs agents or all", errUsage)
			}
			o.view = args[i]
			continue
		}
		if p, ok := flags[a]; ok {
			*p = true
			continue
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			return o, fmt.Errorf("%w: unknown option %q", errUsage, a)
		}
		o.command = append(o.command, a)
	}
	return o, nil
}

// snapshot is the --json document. Collectors is empty where the system has
// none yet; nothing unmeasured is ever filled in.
type snapshot struct {
	Schema     string              `json:"schema"`
	Version    string              `json:"version"`
	Collectors []collectorSnapshot `json:"collectors"`
}

type collectorSnapshot struct {
	Name    string               `json:"name"`
	Caps    collect.Capabilities `json:"capabilities"`
	Metrics []collect.Metric     `json:"metrics"`
}

func run(args []string, stdout, stderr io.Writer) int {
	o, err := parseArgs(args)
	if err != nil {
		logf(stderr, "dot-top: %v\nTry 'dot-top --help'.\n", err)
		return exitUsage
	}
	switch {
	case o.help:
		return write(stdout, stderr, usage)
	case o.version:
		return write(stdout, stderr, "dot-top "+version+"\n")
	}
	return dispatch(o, stdout, stderr)
}

func dispatch(o options, stdout, stderr io.Writer) int {
	switch cmd := strings.Join(o.command, " "); cmd {
	case "":
		if o.once {
			return measure(o, stdout, stderr)
		}
		if o.json {
			logf(stderr, "dot-top: --json needs --once or the measure command\n")
			return exitUsage
		}
		return live(o, stdout, stderr)
	case "measure":
		return measure(o, stdout, stderr)
	case "report", "report show":
		logf(stderr, "dot-top: %q is planned but not built yet\n", cmd)
		return exitUnknown
	default:
		logf(stderr, "dot-top: unknown command %q\nTry 'dot-top --help'.\n", cmd)
		return exitUnknown
	}
}

func measure(o options, stdout, stderr io.Writer) int {
	snap, err := sampled(context.Background(), host.Collectors(), host.Apart)
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	if o.verbose {
		logf(stderr, "dot-top: %d collectors registered\n", len(snap.Collectors))
	}
	if !o.json {
		return write(stdout, stderr, text(snap))
	}
	enc := json.NewEncoder(stdout)
	if err := enc.Encode(snap); err != nil {
		logf(stderr, "dot-top: write snapshot: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// sampled reads each collector twice. The processes are counted, not listed:
// top/snapshot.v1 has metrics only.
func sampled(ctx context.Context, cs []collect.Collector, wait time.Duration) (snapshot, error) {
	snap := snapshot{Schema: snapshotSchema, Version: version, Collectors: []collectorSnapshot{}}
	samples := make([]collect.Sample, len(cs))
	for round := range 2 {
		if round > 0 {
			time.Sleep(wait)
		}
		for i, c := range cs {
			samples[i].Reset()
			if err := c.Collect(ctx, &samples[i]); err != nil {
				return snap, fmt.Errorf("%s: %w", c.Name(), err)
			}
		}
	}
	for i, c := range cs {
		if n := len(samples[i].Processes); n > 0 {
			samples[i].Add("proc.count", "", float64(n))
		}
		snap.Collectors = append(snap.Collectors, collectorSnapshot{
			Name: c.Name(), Caps: c.Caps(), Metrics: append([]collect.Metric{}, samples[i].Metrics...),
		})
	}
	return snap, nil
}

// text is the snapshot for a person: a metric on each line.
func text(s snapshot) string {
	if len(s.Collectors) == 0 {
		return "nothing can be measured on this system yet\n"
	}
	var b strings.Builder
	for _, c := range s.Collectors {
		for _, m := range c.Metrics {
			fmt.Fprintf(&b, "%-14s %14.1f %s\n", m.Name, m.Value, m.Unit)
		}
	}
	return b.String()
}

// logf writes a diagnostic to stderr. A failed diagnostic write has nowhere
// left to be reported, so its error is deliberately dropped.
func logf(stderr io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(stderr, format, args...)
}

// write prints a result on stdout and turns a failed write into exit 1.
func write(stdout, stderr io.Writer, s string) int {
	if _, err := io.WriteString(stdout, s); err != nil {
		logf(stderr, "dot-top: write: %v\n", err)
		return exitFailed
	}
	return exitOK
}
