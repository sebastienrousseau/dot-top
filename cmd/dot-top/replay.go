// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/record"
	painter "github.com/sebastienrousseau/dot-top/internal/term"
	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

// behind is how many records before the shown one its graphs need.
const behind = 256

// replay shows the recordings on the same screen, moved by keys.
func replay(o options, stdout, stderr io.Writer) int {
	if o.json {
		return recorded(stdout, stderr)
	}
	records, err := thinned(o.days)
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	if len(records) == 0 {
		logf(stderr, "dot-top: nothing recorded; 'dot-top record start' records while it runs\n")
		return exitFailed
	}
	return onTerminal(stdout, stderr, func(ctx context.Context, p *painter.Painter, size func() (int, int)) error {
		keys := make(chan string, 8)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go readKeys(ctx, os.Stdin, keys)
		r := &player{records: records, at: len(records) - 1, colour: os.Getenv("NO_COLOR") == "", theme: theme(os.Getenv)}
		return r.loop(ctx, p, size, keys)
	})
}

// recordedDocument is what record show --json prints.
type recordedDocument struct {
	Schema  string        `json:"schema"`
	Version string        `json:"version"`
	Folder  string        `json:"folder"`
	Days    []recordedDay `json:"days"`
}

type recordedDay struct {
	Day   string `json:"day"`
	Bytes int64  `json:"bytes"`
}

// recorded lists the days that have a recording, the oldest first.
func recorded(stdout, stderr io.Writer) int {
	doc := recordedDocument{Schema: "top/record.v1", Version: version, Folder: recordings(), Days: []recordedDay{}}
	sizes, err := record.Sizes(doc.Folder)
	for _, d := range sizes {
		doc.Days = append(doc.Days, recordedDay(d))
	}
	if err == nil {
		err = json.NewEncoder(stdout).Encode(doc)
	}
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// thinned reads the last days. Of two days it keeps every second record, and
// so on: a month needs no more memory than a day.
func thinned(days int) ([]record.Record, error) {
	var out []record.Record
	n := 0
	_, err := record.Read(recordings(), time.Now(), days, func(r record.Record) {
		if n%days == 0 {
			out = append(out, r)
		}
		n++
	})
	return out, err
}

// player is at one record of a recording.
type player struct {
	records []record.Record
	at      int
	colour  bool
	theme   screen.Theme
}

func (r *player) loop(ctx context.Context, p *painter.Painter, size func() (int, int), keys <-chan string) error {
	resized := make(chan os.Signal, 1)
	notifyResize(resized)
	defer signal.Stop(resized)
	for {
		if err := p.Draw(r.shown(size())); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-resized:
			p.Forget()
		case k, open := <-keys:
			if !open || k == "q" || k == "ctrl+c" {
				return nil
			}
			r.move(k)
		}
	}
}

// move goes to the record that is nearest to where a key leads.
func (r *player) move(k string) {
	switch k {
	case "home":
		r.at = 0
	case "end":
		r.at = len(r.records) - 1
	case "left", "h":
		r.seek(-time.Minute)
	case "right", "l":
		r.seek(time.Minute)
	case "down", "j", "pgdown":
		r.seek(time.Hour)
	case "up", "k", "pgup":
		r.seek(-time.Hour)
	}
}

// seek moves by a time, by one record at least: a gap is stepped over.
func (r *player) seek(by time.Duration) {
	want, step := r.records[r.at].Time+int64(by/time.Second), 1
	if by < 0 {
		step = -1
	}
	for i := r.at + step; i >= 0 && i < len(r.records); i += step {
		r.at = i
		if (r.records[i].Time-want)*int64(step) >= 0 {
			return
		}
	}
}

// shown is the screen of the record, with the graphs that led to it.
func (r *player) shown(width, height int) []string {
	m := screen.New(r.colour)
	m.Theme = r.theme
	m.Resize(width, height)
	for i := max(r.at-behind, 0); i <= r.at; i++ {
		for _, name := range []string{"cpu", "mem", "disk", "net", "sensors"} {
			m.Take(collect.Result{Collector: name, Sample: sampleOf(&r.records[i], name)})
		}
	}
	rec := &r.records[r.at]
	uses := make([]screen.Use, 0, len(rec.Agents))
	for _, a := range rec.Agents {
		u := screen.Use{Agent: screen.Agent{Tool: a.Tool, State: a.State, Path: a.Folder, Folder: short(a.Folder, os.Getenv("HOME"))}, Runs: true}
		if a.CPU != nil && a.Memory != nil {
			u.CPU, u.Memory, u.Known = *a.CPU, *a.Memory, true
		}
		uses = append(uses, u)
	}
	when := time.Unix(rec.Time, 0).Format("Mon 2 Jan 15:04:05")
	keys := fmt.Sprintf("%s  %d of %d  left right: a minute  up down: an hour  q quit", when, r.at+1, len(r.records))
	if width < len(keys) {
		keys = when + "  arrows  q"
	}
	m.Replay(uses, keys)
	return m.View()
}

// sampleOf gives a collector's part of a record back: what its metrics begin
// with; all others are of the sensors.
func sampleOf(rec *record.Record, collector string) collect.Sample {
	out := collect.Sample{Time: time.Unix(rec.Time, 0)}
	for name, v := range rec.Metrics {
		part, _, _ := strings.Cut(name, ".")
		switch part {
		case "cpu", "mem", "disk", "net":
		default:
			part = "sensors"
		}
		if part == collector {
			out.Add(name, "", v)
		}
	}
	return out
}
