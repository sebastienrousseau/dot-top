// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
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
  record start     Record until ctrl+c, for reports; keeps 30 days
  record show      Go through the recordings on the same screen, with the arrows
  report show      What each agent did and took, from the recordings

Options:
  -h, --help       Show this help and exit
  -V, --version    Print the version and exit
  -v, --verbose    Log diagnostics to stderr
      --view NAME  Start with "agents" alone, or with "all" (the default)
      --by NAME    For a report: by "agent" (the default), "model" or "project"
      --days N     For record show and report: the last N days, 1 (today) to 30
      --once       Sample once, print, and exit
      --json       With --once, measure, report, or record show (which
                   days are recorded): print JSON
`

type options struct {
	help, version, verbose, once, json bool
	view, by                           string
	days                               int
	command                            []string
}

var errUsage = errors.New("usage")

func parseArgs(args []string) (options, error) {
	o := options{view: "all", by: "agent", days: 1}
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
		if set := o.valued(a); set != nil {
			i++
			if err := set(strings.Join(args[min(i, len(args)):min(i+1, len(args))], "")); err != nil {
				return o, fmt.Errorf("%w: %s needs %w", errUsage, a, err)
			}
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

// valued returns what stores the value of an option that has one, or nil.
func (o *options) valued(option string) func(string) error {
	one := func(to *string, names ...string) func(string) error {
		return func(v string) error {
			if !slices.Contains(names, v) {
				return errors.New(strings.Join(names, " or "))
			}
			*to = v
			return nil
		}
	}
	switch option {
	case "--view":
		return one(&o.view, "agents", "all")
	case "--by":
		return one(&o.by, "agent", "model", "project")
	case "--days":
		return func(v string) (err error) {
			if o.days, err = strconv.Atoi(v); err != nil || o.days < 1 || o.days > keepDays {
				return errors.New("a number from 1 to 30")
			}
			return nil
		}
	}
	return nil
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
		return report(o, stdout, stderr)
	case "record", "record show":
		return replay(o, stdout, stderr)
	case "record start":
		return keepRecording(stderr)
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

// tellsAny reports whether the computer has something for the collector to
// read. One without sensors, a virtual one, is not at fault: its snapshot
// says what is missing and why.
func tellsAny(c collect.Collector) bool { return anySupported(c.Caps()) }

func anySupported(caps collect.Capabilities) bool {
	for _, m := range caps {
		if m.Supported {
			return true
		}
	}
	return false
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
			if err := c.Collect(ctx, &samples[i]); err != nil && tellsAny(c) {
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
