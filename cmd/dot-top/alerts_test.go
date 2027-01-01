// SPDX-License-Identifier: Apache-2.0 OR MIT
// Copyright (c) 2026 Sebastien Rousseau

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sebastienrousseau/dot-top/internal/alert"
	"github.com/sebastienrousseau/dot-top/internal/collect"
	"github.com/sebastienrousseau/dot-top/internal/ui/screen"
)

// put writes a file and the folders above it.
func put(t *testing.T, mode os.FileMode, text string, path ...string) {
	t.Helper()
	name := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func TestAFaultInTheLimitsStopsIt(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	put(t, 0o600, "memory lots 5m\n", config, "dot", "top", "limits")
	code, _, stderr := runCapture("record", "start")
	if code != exitFailed || !strings.Contains(stderr, `limits: line 1: memory: "lots" is no number`) {
		t.Errorf("%d %q", code, stderr)
	}
}

func TestSpendingComesFromDot(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if got, err := askSpending(context.Background()); err == nil {
		t.Errorf("without dot: %v", got)
	}
	put(t, 0o700, "#!/bin/sh\necho 'dot - graphviz version 16' >&2; exit 1\n", bin, "dot")
	if got, err := askSpending(context.Background()); err == nil {
		t.Errorf("with the dot of Graphviz: %v", got)
	}
	put(t, 0o700, `#!/bin/sh
[ "$*" = "agent budget show --json" ] || exit 64
echo '{"schema":"agent/budget.v1","daily":{"limit_usd":5,"spent_usd":6,"state":"spent"}}'
`, bin, "dot")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := make(chan []alert.Alert, 1)
	go watchSpending(ctx, out)
	select {
	case got := <-out:
		if len(got) != 1 || got[0].Text != "spent today: $6.00 of $5.00" {
			t.Errorf("got %q", got)
		}
	case <-ctx.Done():
		t.Error("nothing was said")
	}
}

func TestAnAlertIsToldOnceWhileItLasts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	watch, err := newAlerts()
	if err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	now := time.Now()
	m, tell := screen.New(false), &teller{alerts: watch, stderr: &said}
	m.SetAgents([]screen.Agent{
		{Tool: "codex", State: "blocked", Path: "/work/till", Since: now},
		{Tool: "claude", State: "blocked", Path: "/work/killed", Since: now},
	})
	m.Take(collect.Result{Collector: "proc", Sample: collect.Sample{Time: now, Processes: []collect.Process{{PID: 7, Name: "codex", Folder: "/work/till"}}}})
	for minute := range 5 {
		tell.tell(m, now.Add(time.Duration(minute)*time.Minute))
	}
	if got := said.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, " codex till waits for you, 2m") {
		t.Errorf("told: %q", got)
	}
	m.SetAgents(nil)
	tell.tell(m, now.Add(5*time.Minute))
	m.SetAgents([]screen.Agent{{Tool: "codex", State: "blocked", Path: "/work/till", Since: now}})
	tell.tell(m, now.Add(6*time.Minute))
	if n := strings.Count(said.String(), "\n"); n != 2 {
		t.Errorf("when it begins again it is told again: %d", n)
	}
}
