// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

// Package alert tells what needs a person: a value that stayed over its
// limit, an agent that waits, and money that is spent.
package alert

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Limit is the most that a value may be, and for how long it may be more.
type Limit struct {
	Most float64
	For  time.Duration
}

// limited is what can have a limit: how it is read and how it is written.
type limited struct {
	value  func(map[string]float64) (float64, bool)
	format string
}

func metric(name string) func(map[string]float64) (float64, bool) {
	return func(v map[string]float64) (float64, bool) { x, ok := v[name]; return x, ok }
}

func memory(v map[string]float64) (float64, bool) {
	used, ok := v["mem.used"]
	return 100 * used / max(v["mem.total"], 1), ok && v["mem.total"] > 0
}

var things = map[string]limited{
	"cpu":              {metric("cpu.total"), "processor %.0f%%"},
	"memory":           {memory, "memory %.0f%% full"},
	"cpu-temperature":  {metric("temp.cpu"), "processor %.0f°"},
	"gpu-temperature":  {metric("temp.gpu"), "graphics card %.0f°"},
	"disk-temperature": {metric("temp.disk"), "disk %.0f°"},
	"memory-wait":      {metric("wait.memory"), "programs wait for memory %.0f%%"},
}

// Waiting is the limit of an agent that waits for a person, in time alone.
const Waiting = "agent-waits"

// Limits are by the name of a thing, or Waiting.
type Limits map[string]Limit

// Defaults are the limits without a file of the user. The processor has
// none: a build that uses all of it is no fault.
func Defaults() Limits {
	return Limits{
		"memory":           {95, time.Minute},
		"cpu-temperature":  {95, time.Minute},
		"gpu-temperature":  {95, time.Minute},
		"disk-temperature": {80, time.Minute},
		"memory-wait":      {20, time.Minute},
		Waiting:            {0, 2 * time.Minute},
	}
}

// Names lists what can have a limit.
func Names() []string { return append(slices.Sorted(maps.Keys(things)), Waiting) }

// Read changes the limits as a file says: on each line a name, the most, and
// for how long ("memory 90 5m"); a name and "off"; or "agent-waits 10m".
func (l Limits) Read(r io.Reader) error {
	lines := bufio.NewScanner(r)
	for n := 1; lines.Scan(); n++ {
		text, _, _ := strings.Cut(lines.Text(), "#")
		if words := strings.Fields(text); len(words) > 0 {
			if err := l.set(words[0], words[1:]); err != nil {
				return fmt.Errorf("line %d: %w", n, err)
			}
		}
	}
	return lines.Err()
}

func (l Limits) set(name string, words []string) error {
	if !slices.Contains(Names(), name) {
		return fmt.Errorf("%q has no limit; these have: %s", name, strings.Join(Names(), ", "))
	}
	if len(words) == 1 && words[0] == "off" {
		delete(l, name)
		return nil
	}
	var limit Limit
	var err error
	if name != Waiting && len(words) > 0 {
		if limit.Most, err = number(words[0]); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		words = words[1:]
	}
	if len(words) != 1 {
		return errors.New(name + ` needs its limit and a time, such as "memory 90 5m" or "agent-waits 10m", or "off"`)
	}
	if limit.For, err = duration(words[0]); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	l[name] = limit
	return nil
}

func number(word string) (float64, error) {
	v, err := strconv.ParseFloat(word, 64)
	if err != nil || !(v > 0 && v <= 1000) {
		return 0, fmt.Errorf("%q is no number from 1 to 1000", word)
	}
	return v, nil
}

func duration(word string) (time.Duration, error) {
	d, err := time.ParseDuration(word)
	if err != nil || d < 0 || d > 24*time.Hour {
		return 0, fmt.Errorf("%q is no time such as 30s, 5m or 1h", word)
	}
	return d, nil
}

// Alert is one thing that needs a person. What it is about stays the same
// for as long as it lasts; its text has numbers that change.
type Alert struct{ About, Text string }

// Agent is a session of an AI tool.
type Agent struct {
	Name, State string
	Since       time.Time
}

// Watch knows since when each thing is over its limit.
type Watch struct {
	Limits Limits
	over   map[string]time.Time
}

// Look returns what needs a person now: agents first, then the machine.
func (w *Watch) Look(now time.Time, values map[string]float64, agents []Agent) []Alert {
	return append(w.waiting(now, agents), w.machine(now, values)...)
}

func (w *Watch) waiting(now time.Time, agents []Agent) []Alert {
	limit, ok := w.Limits[Waiting]
	if !ok {
		return nil
	}
	var out []Alert
	for _, a := range agents {
		if d := now.Sub(a.Since); a.State == "blocked" && d >= limit.For {
			out = append(out, Alert{a.Name, fmt.Sprintf("%s waits for you, %s", a.Name, span(d))})
		}
	}
	return out
}

// machine compares each value with its limit. One that nobody measured is
// over none.
func (w *Watch) machine(now time.Time, values map[string]float64) []Alert {
	var out []Alert
	over := make(map[string]time.Time, len(w.over))
	for _, name := range Names() {
		limit, has := w.Limits[name]
		if !has || name == Waiting {
			continue
		}
		v, ok := things[name].value(values)
		if !ok || !(v > limit.Most) {
			continue
		}
		since, was := w.over[name]
		if !was {
			since = now
		}
		over[name] = since
		if d := now.Sub(since); d >= limit.For {
			out = append(out, Alert{name, fmt.Sprintf(things[name].format+", %s", v, span(d))})
		}
	}
	w.over = over
	return out
}

// span writes a time as now, 12m or 3h.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}
