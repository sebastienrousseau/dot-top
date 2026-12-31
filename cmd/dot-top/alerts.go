// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/alert"
	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

// spendingEvery is how often dot is asked what was spent. One look takes a
// fifth of a second of the processor.
const spendingEvery = 5 * time.Minute

// alerts joins the limits with what they are held against.
type alerts struct {
	watch    alert.Watch
	spending []alert.Alert // what dot said last
}

// limitsFile is where the user's own limits are.
func limitsFile() string {
	folder := os.Getenv("XDG_CONFIG_HOME")
	if folder == "" {
		folder = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(folder, "dot", "top", "limits")
}

// newAlerts reads the user's limits. A file with a fault is an error: a limit
// that is not kept must not look as if it were.
func newAlerts() (*alerts, error) {
	limits := alert.Defaults()
	f, err := os.Open(limitsFile())
	if errors.Is(err, os.ErrNotExist) {
		return &alerts{watch: alert.Watch{Limits: limits}}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read only: nothing is lost
	if err := limits.Read(f); err != nil {
		return nil, fmt.Errorf("%s: %w", limitsFile(), err)
	}
	return &alerts{watch: alert.Watch{Limits: limits}}, nil
}

// look returns what needs a person now.
func (a *alerts) look(m *screen.Model, now time.Time) []alert.Alert {
	var agents []alert.Agent
	for _, u := range m.Uses() {
		if u.Runs {
			agents = append(agents, alert.Agent{Name: u.Agent.Tool + " " + filepath.Base(u.Agent.Path), State: u.Agent.State, Since: u.Agent.Since})
		}
	}
	return append(a.watch.Look(now, m.Values(), agents), a.spending...)
}

// texts is what the screen shows.
func texts(found []alert.Alert) []string {
	out := make([]string, len(found))
	for i, a := range found {
		out[i] = a.Text
	}
	return out
}

// teller writes each alert once, when it begins.
type teller struct {
	alerts *alerts
	stderr io.Writer
	known  map[string]bool
}

func (t *teller) tell(m *screen.Model, now time.Time) {
	known := map[string]bool{}
	for _, a := range t.alerts.look(m, now) {
		if known[a.About] = true; !t.known[a.About] {
			logf(t.stderr, "%s %s\n", now.Format(time.TimeOnly), screen.Clean(a.Text))
		}
	}
	t.known = known
}

// watchSpending asks dot which budgets of the AI policy are spent.
func watchSpending(ctx context.Context, out chan<- []alert.Alert) {
	tick := time.NewTicker(spendingEvery)
	defer tick.Stop()
	for {
		if spent, err := askSpending(ctx); err == nil {
			select {
			case out <- spent:
			case <-ctx.Done():
				return
			}
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// askSpending fails where there is no dot, or another program of that name
// (Graphviz has one). Then nobody knows what was spent, and nothing is said.
func askSpending(ctx context.Context) ([]alert.Alert, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	ask := exec.CommandContext(ctx, "dot", "agent", "budget", "show", "--json")
	ask.WaitDelay = time.Second
	b, err := ask.Output()
	if err != nil {
		return nil, err
	}
	return alert.Spending(bytes.NewReader(b))
}
