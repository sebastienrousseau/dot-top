// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/alert"
	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/host"
	"github.com/sebastienrousseau/dot-top/internal/record"
	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

const (
	keepDays     = 30
	reportSchema = "top/report.v1"
)

// every is how often the recorder looks.
var every = 10 * time.Second

// stateFolder is where programs of this user keep their state.
func stateFolder() string {
	if s := os.Getenv("XDG_STATE_HOME"); s != "" {
		return s
	}
	return filepath.Join(os.Getenv("HOME"), ".local", "state")
}

func recordings() string { return filepath.Join(stateFolder(), "dot", "top") }

// keepRecording records until a signal ends it.
func keepRecording(stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	watch, err := newAlerts()
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	r := &record.Recorder{Folder: recordings(), Keep: keepDays}
	if err := r.Open(); err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	logf(stderr, "dot-top: recording to %s until ctrl+c\n", r.Folder)
	err = recordUntil(ctx, r, &teller{alerts: watch, stderr: stderr})
	if closed := r.Close(); err == nil {
		err = closed
	}
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	return exitOK
}

// recordUntil feeds a model that nobody sees, and keeps what it knows.
func recordUntil(ctx context.Context, r *record.Recorder, t *teller) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan collect.Result, 8)
	reports := make(chan []screen.Agent, 1)
	s, err := collect.NewScheduler(results, host.Collectors()...)
	if err != nil {
		return err
	}
	go s.Run(ctx)
	go watchAgents(ctx, reports)
	spending := make(chan []alert.Alert, 1)
	go watchSpending(ctx, spending)
	m, tick := screen.New(false), time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case res := <-results:
			m.Take(res)
		case a := <-reports:
			m.SetAgents(a)
		case t.alerts.spending = <-spending:
		case now := <-tick.C:
			t.tell(m, now)
			if err := r.Add(taken(m, now)); err != nil {
				return err
			}
		}
	}
}

func taken(m *screen.Model, now time.Time) record.Record {
	out := record.Record{Time: now.Unix(), Seconds: max(int(every/time.Second), 1), Metrics: map[string]float64{}}
	maps.Copy(out.Metrics, m.Values())
	maps.DeleteFunc(out.Metrics, func(name string, _ float64) bool { return strings.HasPrefix(name, "cpu.core.") })
	for _, u := range m.Uses() {
		a := record.Agent{Tool: u.Agent.Tool, Folder: u.Agent.Path, State: u.Agent.State}
		if u.Agent.Cache != nil {
			a.Model = u.Agent.Cache.Model
		}
		if u.Known {
			a.CPU, a.Memory = &u.CPU, &u.Memory
		}
		out.Agents = append(out.Agents, a)
	}
	return out
}

// reportDocument is what report --json prints.
type reportDocument struct {
	Schema  string       `json:"schema"`
	Version string       `json:"version"`
	By      string       `json:"by"`
	Days    int          `json:"days"`
	Seconds int          `json:"recorded_seconds"`
	Lost    int          `json:"unreadable_bytes"`
	Rows    []record.Row `json:"rows"`
}

func report(o options, stdout, stderr io.Writer) int {
	doc := reportDocument{Schema: reportSchema, Version: version, By: o.by, Days: o.days}
	sums := record.NewReport(record.Groups[o.by])
	lost, err := record.Read(recordings(), time.Now(), o.days, func(r record.Record) {
		doc.Seconds += r.Seconds
		sums.Add(r)
	})
	if err != nil {
		logf(stderr, "dot-top: %v\n", err)
		return exitFailed
	}
	doc.Lost, doc.Rows = lost, sums.Rows()
	if o.json {
		if err := json.NewEncoder(stdout).Encode(doc); err != nil {
			logf(stderr, "dot-top: write report: %v\n", err)
			return exitFailed
		}
		return exitOK
	}
	return write(stdout, stderr, reportText(doc))
}

func reportText(d reportDocument) string {
	if d.Seconds == 0 {
		return "nothing recorded; 'dot-top record start' records while it runs\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%8s %8s %8s %8s  %s\n", "running", "waiting", "cpu", "memory", d.By)
	for _, r := range d.Rows {
		cpu, memory := "n/a", "n/a"
		if r.Measured > 0 {
			cpu, memory = span(int(r.CPU)), fmt.Sprintf("%dM", r.PeakMemory>>20)
		}
		fmt.Fprintf(&b, "%8s %8s %8s %8s  %s\n", span(r.Running), span(r.Blocked), cpu, memory, screen.Clean(r.Name))
	}
	fmt.Fprintf(&b, "from %s recorded in %d day(s), one look every 10 seconds\n", span(d.Seconds), d.Days)
	if d.Lost > 0 {
		fmt.Fprintf(&b, "%d bytes of the recordings cannot be read\n", d.Lost)
	}
	return b.String()
}

// span writes seconds as 45s, 12m or 3h05m.
func span(s int) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%dh%02dm", s/3600, s/60%60)
}
